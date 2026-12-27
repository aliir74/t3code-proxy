package management

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rune-oai/t3code-proxy/internal/registry"
	coreauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
	"github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
)

func TestGetInFlightRequestsReturnsSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	manager := coreauth.NewManager(nil, nil, nil)
	h := &Handler{authManager: manager}

	rec := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(rec)
	ginCtx.Request = httptest.NewRequest(http.MethodGet, "/v8/management/observability/requests/in-flight", nil)

	h.GetInFlightRequests(ginCtx)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var payload struct {
		InFlight        int64            `json:"in_flight"`
		OldestStartedAt string           `json:"oldest_started_at"`
		ByProvider      map[string]int64 `json:"by_provider"`
	}
	if errUnmarshal := json.Unmarshal(rec.Body.Bytes(), &payload); errUnmarshal != nil {
		t.Fatalf("unmarshal response: %v", errUnmarshal)
	}
	if payload.InFlight != 0 {
		t.Fatalf("in_flight = %d, want 0", payload.InFlight)
	}
}

func TestGetInFlightRequestsNilManager(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{}

	rec := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(rec)
	ginCtx.Request = httptest.NewRequest(http.MethodGet, "/v8/management/observability/requests/in-flight", nil)

	h.GetInFlightRequests(ginCtx)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var payload struct {
		InFlight int64 `json:"in_flight"`
	}
	if errUnmarshal := json.Unmarshal(rec.Body.Bytes(), &payload); errUnmarshal != nil {
		t.Fatalf("unmarshal response: %v", errUnmarshal)
	}
	if payload.InFlight != 0 {
		t.Fatalf("in_flight = %d, want 0", payload.InFlight)
	}
}

func TestGetInFlightRequestsDuringManagerReplacement(t *testing.T) {
	h := &Handler{}
	manager := coreauth.NewManager(nil, nil, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			h.SetAuthManager(manager)
			h.SetAuthManager(nil)
		}
	}()
	start := time.Now()
	for range 100 {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		h.GetInFlightRequests(c)
		var snapshot inFlightResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot.ObservedAt.Before(start) || snapshot.ObservedAt.After(time.Now()) || snapshot.ObservedAt.Location() != time.UTC ||
			snapshot.InFlight != 0 || snapshot.ByProvider == nil || len(snapshot.ByProvider) != 0 || snapshot.OldestStartedAt != nil || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("invalid empty snapshot: %s", rec.Body)
		}
	}
	<-done
}

type inFlightFailoverExecutor struct {
	refreshRecordExecutor
	started, release chan struct{}
	primaryCalls     atomic.Int32
}

func (e *inFlightFailoverExecutor) Execute(ctx context.Context, a *coreauth.Auth, _ executor.Request, _ executor.Options) (executor.Response, error) {
	executor.MarkUpstreamAttempt(ctx)
	if a.ID == "private-primary" {
		if e.primaryCalls.Add(1) > 1 {
			return executor.Response{}, &coreauth.Error{HTTPStatus: http.StatusTooManyRequests, Message: "quota exhausted", Retryable: true}
		}
		close(e.started)
		select {
		case <-e.release:
		case <-ctx.Done():
			return executor.Response{}, ctx.Err()
		}
	}
	return executor.Response{Payload: []byte(a.ID)}, nil
}

func TestGetInFlightRequestsDuringFailover(t *testing.T) {
	const provider, model = "metrics-provider", "metrics-test-model"
	m := coreauth.NewManager(nil, &coreauth.FillFirstSelector{}, nil)
	m.SetRetryConfig(0, 0, 2)
	e := &inFlightFailoverExecutor{
		refreshRecordExecutor: refreshRecordExecutor{provider: provider},
		started:               make(chan struct{}),
		release:               make(chan struct{}),
	}
	m.RegisterExecutor(e)
	for id, priority := range map[string]string{"private-primary": "10", "private-reserve": "0"} {
		registry.GetGlobalRegistry().RegisterClient(id, provider, []*registry.ModelInfo{{ID: model}})
		t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(id) })
		if _, err := m.Register(t.Context(), &coreauth.Auth{ID: id, Provider: provider, Attributes: map[string]string{"priority": priority}}); err != nil {
			t.Fatal(err)
		}
	}
	h := &Handler{authManager: m}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	execute := func() (executor.Response, error) {
		return m.Execute(ctx, []string{provider}, executor.Request{Model: model, Payload: []byte("private-body")}, executor.Options{})
	}
	done := make(chan error, 1)
	go func() {
		_, err := execute()
		done <- err
	}()
	select {
	case <-e.started:
	case err := <-done:
		t.Fatalf("primary returned before test barrier: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	checkReserve := func() {
		t.Helper()
		resp, err := execute()
		if err != nil || string(resp.Payload) != "private-reserve" || e.primaryCalls.Load() != 2 {
			t.Fatalf("expected failover with one quota failure, calls=%d err=%v", e.primaryCalls.Load(), err)
		}
	}
	checkReserve()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	h.GetInFlightRequests(c)
	var s inFlightResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Body.String(), "private-") {
		t.Fatal("in-flight response included request or account data")
	}
	if s.InFlight != 1 || len(s.ByProvider) != 1 || s.ByProvider[provider] != 1 {
		t.Fatalf("expected only the older request in flight, got %+v", s)
	}
	if s.OldestStartedAt == nil || s.OldestStartedAt.Location() != time.UTC || s.OldestStartedAt.After(s.ObservedAt) {
		t.Fatalf("invalid in-flight timestamps: %+v", s)
	}
	close(e.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// Success from the earlier dispatch must leave the newer quota hold intact.
	checkReserve()
	if m.InFlightSnapshot().InFlight != 0 {
		t.Fatal("completed requests still counted")
	}
}
