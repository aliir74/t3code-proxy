package auth

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
)

func TestStaleUnauthorizedCannotUseReplacementLogin(t *testing.T) {
	for _, token := range []string{"stale-access-token", "replacement"} {
		t.Run(token, func(t *testing.T) {
			m, executor, primary, _, _ := newUnauthorizedRefreshFixture(t, false)
			observed, _ := m.GetByID(primary.ID)
			replacement := observed.Clone()
			replacement.Metadata["access_token"] = token
			replacement.Metadata["refresh_token"] = "new-grant"
			if _, err := m.Register(t.Context(), replacement); err != nil {
				t.Fatal(err)
			}
			for _, tried := range []bool{false, true} {
				if _, retry := m.RefreshAfterUnauthorized(t.Context(), observed, &Error{HTTPStatus: 401}, tried); retry {
					t.Error("retried an old request with the replacement login")
				}
			}
			current, _ := m.GetByID(primary.ID)
			if executor.RefreshCalls() != 0 || current.RejectedAccessToken != "" {
				t.Error("stale rejection affected the replacement login")
			}
		})
	}
}

func TestCanceledRefreshCannotDelayReplacementGrant(t *testing.T) {
	m, executor, primary, _, _ := newUnauthorizedRefreshFixture(t, false)
	executor.refreshErr = context.Canceled
	executor.onRefresh = func() {
		replacement, _ := m.GetByID(primary.ID)
		replacement.Metadata["refresh_token"] = "new-grant"
		if _, err := m.Update(t.Context(), replacement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.ForceRefreshAuth(t.Context(), primary.ID); err == nil {
		t.Fatal("expected cancellation")
	}
	current, _ := m.GetByID(primary.ID)
	if !current.NextRefreshAfter.IsZero() {
		t.Error("canceled request delayed a different grant")
	}
}

func TestReloadPreservesOnlyMatchingRejectedGrants(t *testing.T) {
	m, executor, primary, backup, _ := newUnauthorizedRefreshFixture(t, true)
	unchanged, _ := m.GetByID(primary.ID)
	rotated, _ := m.GetByID(backup.ID)
	for _, observed := range []*Auth{unchanged, rotated} {
		if _, retry := m.RefreshAfterUnauthorized(t.Context(), observed, &Error{HTTPStatus: 401}, false); retry {
			t.Fatal("unexpected retry after grant rejection")
		}
	}
	rotated.Metadata["access_token"] = "rotated"
	rotated.Metadata["refresh_token"] = "rotated-grant"
	m.SetStore(&schedulerLoadStore{auths: []*Auth{unchanged, nil, rotated}})
	if err := m.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	blocked, _ := m.GetByID(primary.ID)
	if blocked.RenewalStateAt(time.Now()) != RenewalStateExpiredSignInRequired || blocked.RejectedAccessToken == "" {
		t.Error("reload revived a revoked login")
	}
	m.RefreshAfterUnauthorized(t.Context(), blocked, &Error{HTTPStatus: 401}, false)
	if executor.RefreshCalls() != 2 {
		t.Error("reload resubmitted a revoked grant")
	}
	healthy, _ := m.GetByID(backup.ID)
	if healthy.RequiresSignIn || healthy.RejectedAccessToken != "" || healthy.Unavailable {
		t.Error("sign-in requirement followed a rotated grant")
	}
}

func TestConcurrentUnauthorizedSharesTransientBackoff(t *testing.T) {
	m, executor, primary, _, _ := newUnauthorizedRefreshFixture(t, false)
	observed, _ := m.GetByID(primary.ID)
	executor.refreshErr = &Error{HTTPStatus: http.StatusServiceUnavailable, Message: "refresh_token=fixture-private"}
	hook := setupTestLoggerHook(t)
	log.SetLevel(log.DebugLevel)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if _, retry := m.RefreshAfterUnauthorized(t.Context(), observed, &Error{HTTPStatus: 401}, false); retry {
				t.Error("retried with rejected access")
			}
		})
	}
	wg.Wait()
	if n := executor.RefreshCalls(); n != 1 {
		t.Errorf("refresh calls = %d, want one failed attempt during backoff", n)
	}
	for _, entry := range hook.AllEntries() {
		if strings.Contains(entry.Message, "fixture-private") {
			t.Fatal("logged upstream credentials")
		}
	}
}

func TestUnauthorizedCannotRetryAfterDisable(t *testing.T) {
	for _, timing := range []string{"before", "during"} {
		t.Run(timing, func(t *testing.T) {
			m, executor, primary, _, _ := newUnauthorizedRefreshFixture(t, false)
			observed, _ := m.GetByID(primary.ID)
			disable := func() {
				current, _ := m.GetByID(primary.ID)
				current.Disabled = true
				current.Status = StatusDisabled
				if _, err := m.Update(t.Context(), current); err != nil {
					t.Fatal(err)
				}
			}
			if timing == "before" {
				disable()
			} else {
				executor.onRefresh = disable
			}
			if _, retry := m.RefreshAfterUnauthorized(t.Context(), observed, &Error{HTTPStatus: 401}, false); retry {
				t.Fatal("retried with a disabled credential")
			}
			current, _ := m.GetByID(primary.ID)
			if !current.Disabled || (timing == "before" && executor.RefreshCalls() != 0) {
				t.Fatal("ignored operator disable")
			}
			if timing == "during" && authAccessToken(current) != "fresh-access-token" {
				t.Fatal("lost the rotated token while disabling the login")
			}
		})
	}
}

func TestExpiredLoginKeepsBackoffAcrossReload(t *testing.T) {
	m, executor, primary, _, _ := newUnauthorizedRefreshFixture(t, false)
	expired, _ := m.GetByID(primary.ID)
	expired.Metadata["expired"] = time.Now().Add(-time.Hour).Format(time.RFC3339)
	m.SetStore(&schedulerLoadStore{auths: []*Auth{expired}})
	executor.refreshErr = &Error{HTTPStatus: 429, Message: "rate limited"}
	for range 2 {
		if err := m.Load(t.Context()); err != nil {
			t.Fatal(err)
		}
		observed, _ := m.GetByID(primary.ID)
		if _, err := m.RefreshExpiredAuth(t.Context(), observed); err == nil {
			t.Fatal("expected a failed or deferred refresh")
		}
	}
	if executor.RefreshCalls() != 1 {
		t.Fatalf("got %d attempts, want one during backoff", executor.RefreshCalls())
	}
}
