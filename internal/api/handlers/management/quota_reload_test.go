package management

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/rune-oai/t3code-proxy/internal/config"
	"github.com/rune-oai/t3code-proxy/internal/quotahistory"
	coreauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
)

func TestQuotaReadsDuringConfigAndCredentialReload(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{AuthDir: filepath.Join(dir, "auths")}
	cfg.QuotaHistory = config.QuotaHistoryConfig{Enabled: true, Interval: "15m"}
	managers := []*coreauth.Manager{coreauth.NewManager(nil, nil, nil), coreauth.NewManager(nil, nil, nil)}
	for _, m := range managers {
		a := &coreauth.Auth{ID: "reload", FileName: "reload.json", Provider: "codex", Status: coreauth.StatusActive, Metadata: map[string]any{"email": "test@example.invalid"}}
		if _, err := m.Register(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	h := NewHandler(cfg, filepath.Join(dir, "config.yaml"), managers[0])
	h.quotaHistory.once.Do(func() {
		h.quotaHistory.rec = quotahistory.NewRecorder(quotahistory.Deps{
			ListAuths: h.quotaHistoryAuths, GetAuth: h.quotaHistoryAuth,
			Do: func(context.Context, *coreauth.Auth, string, string, map[string]string) (int, []byte, error) {
				return 200, []byte(`{"rate_limit":{"primary_window":{"used_percent":0,"limit_window_seconds":18000}}}`), nil
			},
		})
	})
	h.ApplyQuotaHistoryConfig(cfg)
	defer h.CloseQuotaHistory()
	r := quotaHistoryRouter(h)
	r.GET("/credentials", h.ListAuthFiles)
	r.GET("/models", h.GetAuthFileModels)
	r.GET("/config", h.GetConfig)
	r.GET("/project", h.GetSwitchProject)
	r.GET("/preview", h.GetSwitchPreviewModel)
	r.GET("/order", h.GetRoutingAccountOrder)
	r.GET("/weights", h.GetRoutingPlanWeights)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		<-start
		for i := range 40 {
			next := cfg.CloneForRuntime()
			next.QuotaExceeded.SwitchProject = i%2 == 0
			if i%2 == 0 {
				next.QuotaHistory.Interval = "10m"
			}
			h.SetConfig(next)
			h.SetAuthManager(managers[i%2])
			h.ApplyQuotaHistoryConfig(next)
		}
	})
	wg.Go(func() {
		<-start
		for i := range 80 {
			m := managers[i%2]
			a, _ := m.GetByID("reload")
			a.Metadata["generation"] = i
			if _, err := m.Update(t.Context(), a); err != nil {
				t.Error(err)
				return
			}
		}
	})
	wg.Go(func() {
		<-start
		for range 12 {
			if _, done, err := h.quotaHistoryRecorder().Refresh(t.Context(), 5*time.Second); err != nil || !done {
				t.Errorf("refresh: done=%v err=%v", done, err)
				return
			}
		}
	})
	for range 2 {
		wg.Go(func() {
			<-start
			for range 20 {
				for _, path := range []string{"/quota-history", "/credentials", "/models?name=reload.json", "/config", "/project", "/preview", "/order", "/weights"} {
					w := httptest.NewRecorder()
					r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
					if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
						t.Errorf("%s: invalid response, status %d", path, w.Code)
						return
					}
				}
			}
		})
	}
	close(start)
	wg.Wait()
	if history, err := h.quotaHistoryRecorder().History(0, 0); err != nil || !history.Enabled || len(history.Accounts) != 1 || history.IntervalSeconds != 900 {
		t.Fatalf("final history accounts=%d interval=%d enabled=%v err=%v", len(history.Accounts), history.IntervalSeconds, history.Enabled, err)
	}
}

func TestManagementAttemptCleanupOnRequest(t *testing.T) {
	h := NewHandlerWithoutConfigFilePath(&config.Config{}, nil)
	now := time.Now()
	old := now.Add(-2 * attemptMaxIdleTime)
	h.failedAttempts["expired"] = &attemptInfo{lastActivity: old}
	h.failedAttempts["blocked"] = &attemptInfo{lastActivity: old, blockedUntil: now.Add(time.Hour)}
	h.failedAttempts["recent"] = &attemptInfo{lastActivity: now}
	h.AuthenticateManagementKey("blocked", true, "")
	if h.failedAttempts["expired"] != nil || h.failedAttempts["recent"] == nil || h.failedAttempts["blocked"] == nil {
		t.Error("expected only stale, unblocked entries to be purged")
	}
}
