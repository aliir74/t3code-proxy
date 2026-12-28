package management

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/rune-oai/t3code-proxy/internal/config"
	"github.com/rune-oai/t3code-proxy/internal/pluginhost"
	"github.com/rune-oai/t3code-proxy/internal/runtime/executor"
	coreauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
	"github.com/rune-oai/t3code-proxy/sdk/pluginapi"
)

func TestQuotaHistoryPostTransport(t *testing.T) {
	// net.Pipe exercises the HTTP transport without opening a network socket.
	type captured struct {
		authorization, body string
		err                 error
	}
	received := make(chan captured, 1)
	transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer func() {
				if err := server.Close(); err != nil {
					t.Errorf("close pipe: %v", err)
				}
			}()
			req, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				received <- captured{err: err}
				return
			}
			body, errRead := io.ReadAll(req.Body)
			if errClose := req.Body.Close(); errClose != nil {
				t.Errorf("close request: %v", errClose)
			}
			received <- captured{authorization: req.Header.Get("Authorization"), body: string(body), err: errRead}
			if _, errWrite := fmt.Fprint(server, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}"); errWrite != nil {
				t.Errorf("write response: %v", errWrite)
			}
		}()
		return client, nil
	}}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous; transport.CloseIdleConnections() })
	handler := NewHandler(&config.Config{}, "", nil)
	for _, tc := range []struct{ provider, token, authorization, body string }{
		{"devin", "fixture-\"-\\-token", "", `{"metadata":{"apiKey":"$TOKEN$"}}`},
		{"meta", "", "Bearer dca:fixture", `{}`},
		{"qoder", "fixture-\"-\\-pat", "", `{"personal_token":"$TOKEN$"}`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			auth := &coreauth.Auth{ID: tc.provider, Provider: tc.provider, Metadata: map[string]any{"session_token": tc.token}}
			if tc.provider == "qoder" {
				// The personal access token wins over any other token field.
				auth.Metadata = map[string]any{"personal_access_token": tc.token, "access_token": "fixture-other"}
			}
			headers := map[string]string{"Content-Type": "application/json"}
			if tc.authorization != "" {
				headers["Authorization"] = tc.authorization
			}
			status, _, err := handler.quotaHistoryRequest(context.Background(), auth, http.MethodPost, "http://quota.invalid/usage", headers, []byte(tc.body))
			if err != nil || status != 200 {
				t.Fatalf("request = %d %v", status, err)
			}
			got := <-received
			if got.err != nil {
				t.Fatal(got.err)
			}
			if got.authorization != tc.authorization {
				t.Fatalf("authorization = %q", got.authorization)
			}
			if tc.provider == "devin" && ojson.Get(got.body, "metadata.apiKey").String() != tc.token {
				t.Fatalf("invalid JSON token substitution %q", got.body)
			}
			if tc.provider == "qoder" && ojson.Get(got.body, "personal_token").String() != tc.token {
				t.Fatalf("invalid JSON token substitution %q", got.body)
			}
			if strings.Contains(got.body, "$TOKEN$") {
				t.Fatal("unresolved token placeholder")
			}
		})
	}
}

func TestQuotaHistoryPluginUsesHostCapability(t *testing.T) {
	host := pluginhost.New()
	host.RegisterPluginForTest("fixture-plugin", pluginapi.Plugin{Capabilities: pluginapi.Capabilities{QuotaProvider: &mockQuotaProvider{
		identifier: "fixture-provider",
		fetchFn: func(_ context.Context, req pluginapi.QuotaFetchRequest) (pluginapi.QuotaFetchResponse, error) {
			if req.AuthID != "fixture-auth" || req.AuthIndex != "fixture-index" || req.Metadata["token"] != "fixture-token" || req.HTTPClient == nil {
				t.Fatalf("missing account context or host HTTP client")
			}
			return pluginapi.QuotaFetchResponse{Subscription: &pluginapi.QuotaSubscription{Plan: "fixture-plan"}, Groups: []pluginapi.QuotaGroup{{DisplayName: "Account", Buckets: []pluginapi.QuotaBucket{{Window: "weekly", RemainingFraction: 0.25, ResetTime: "2026-11-20T00:00:00Z"}}}}}, nil
		},
	}}})
	handler := NewHandler(&config.Config{}, "", nil)
	handler.SetPluginHost(host)
	if got := handler.quotaHistoryPluginProviders(context.Background())["fixture-provider"]; got != "fixture-plugin" {
		t.Fatalf("quota plugin = %q", got)
	}
	body, err := handler.quotaHistoryPlugin(context.Background(), &coreauth.Auth{ID: "fixture-auth", Index: "fixture-index", Provider: "fixture-provider", Metadata: map[string]any{"token": "fixture-token"}})
	if err != nil {
		t.Fatal(err)
	}
	root := ojson.ParseBytes(body)
	if root.Get("subscription.plan").String() != "fixture-plan" || root.Get("groups.0.buckets.0.remainingFraction").Float() != 0.25 {
		t.Fatalf("quota = %s", body)
	}
}

// Antigravity renewal remains the responsibility of the hub's refresh loop.
func TestQuotaHistoryRequestLeavesTokenRefreshToTheHub(t *testing.T) {
	expired := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	fresh := time.Now().Add(6 * time.Hour).UTC().Format(time.RFC3339)
	due := &coreauth.Auth{ID: "agy-due", Provider: "antigravity", Metadata: map[string]any{"access_token": "old", "refresh_token": "r", "expired": expired}}
	if !quotaHistoryTokenRefreshDue(due) {
		t.Fatal("an expired Antigravity token must be reported as due")
	}
	ok := &coreauth.Auth{ID: "agy-ok", Provider: "antigravity", Metadata: map[string]any{"access_token": "new", "refresh_token": "r", "expired": fresh}}
	if quotaHistoryTokenRefreshDue(ok) {
		t.Fatal("a fresh Antigravity token must not be reported as due")
	}
	if quotaHistoryTokenRefreshDue(&coreauth.Auth{ID: "claude", Provider: "claude", Metadata: map[string]any{"access_token": "x"}}) {
		t.Fatal("providers that do not refresh on this path are never due")
	}
	handler := &Handler{}
	if _, _, err := handler.quotaHistoryRequest(context.Background(), due, "GET", "http://127.0.0.1:1/unreachable", map[string]string{"Authorization": "Bearer $TOKEN$"}, nil); err == nil || err.Error() != "token refresh due" {
		t.Fatalf("err = %v, want token refresh due without any request", err)
	}
}

func TestXAIQuotaSharesRenewalWithPanel(t *testing.T) {
	var renewals atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/token" {
			renewals.Add(1)
			if req.PostFormValue("refresh_token") != "quota-test-grant" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"refreshed-token","refresh_token":"rotated","expires_in":3600}`)
			return
		}
		if req.Header.Get("Authorization") != "Bearer refreshed-token" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	store := &memoryAuthStore{}
	manager := coreauth.NewManager(store, nil, nil)
	cfg := &config.Config{}
	manager.RegisterExecutor(executor.NewXAIAutoExecutor(cfg))
	auth, err := manager.Register(t.Context(), &coreauth.Auth{
		ID: "xai.json", Provider: "xai", Status: coreauth.StatusActive,
		Metadata: map[string]any{
			"access_token": "old", "refresh_token": "quota-test-grant",
			"token_endpoint": server.URL + "/token",
			"expired":        time.Now().Add(-time.Hour).Format(time.RFC3339),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(cfg, "", manager)

	// Billing, plan reads and the panel can all start with the same snapshot.
	read := func() error {
		status, _, errRead := h.quotaHistoryDo(t.Context(), auth, http.MethodGet, server.URL, map[string]string{"Authorization": "Bearer $TOKEN$"})
		if errRead != nil || status != http.StatusOK {
			return fmt.Errorf("quota read: status=%d err=%v", status, errRead)
		}
		return nil
	}
	results := make(chan error, 3)
	for range 2 {
		go func() { results <- read() }()
	}
	go func() {
		token, errToken := h.resolveTokenForAuth(t.Context(), auth.Clone(), "")
		if errToken == nil && token != "refreshed-token" {
			errToken = fmt.Errorf("panel did not receive the renewed token")
		}
		results <- errToken
	}()
	for range 3 {
		if errRead := <-results; errRead != nil {
			t.Error(errRead)
		}
	}
	if errRead := read(); errRead != nil {
		t.Error(errRead)
	}
	if renewals.Load() != 1 {
		t.Errorf("got %d renewals, want one", renewals.Load())
	}
	saved, errList := store.List(t.Context())
	if errList != nil || len(saved) != 1 || xaiRefreshToken(saved[0]) != "rotated" {
		t.Fatal("rotated grant was not persisted")
	}
}

func TestXAIQuotaRespectsRefreshState(t *testing.T) {
	for _, tc := range []struct {
		name       string
		lifetime   time.Duration
		signIn     bool
		wantStatus int
	}{
		{"valid within lead", time.Minute, false, http.StatusOK},
		{"scheduled retry", -time.Hour, false, 0},
		{"sign in required", -time.Hour, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := coreauth.NewManager(nil, nil, nil)
			exec := &refreshRecordExecutor{provider: "xai"}
			manager.RegisterExecutor(exec)
			auth, err := manager.Register(t.Context(), &coreauth.Auth{
				ID: "xai.json", Provider: "xai", Status: coreauth.StatusActive, RequiresSignIn: tc.signIn,
				Metadata: map[string]any{"access_token": "original", "refresh_token": "grant", "expired": time.Now().Add(tc.lifetime).Format(time.RFC3339)},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !tc.signIn {
				auth.NextRefreshAfter = time.Now().Add(time.Minute)
				if _, errUpdate := manager.Update(t.Context(), auth); errUpdate != nil {
					t.Fatal(errUpdate)
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "Bearer original" {
					w.WriteHeader(http.StatusUnauthorized)
				}
			}))
			defer server.Close()
			h := NewHandler(&config.Config{}, "", manager)
			status, _, errRead := h.quotaHistoryDo(t.Context(), auth, http.MethodGet, server.URL, map[string]string{"Authorization": "Bearer $TOKEN$"})
			if status != tc.wantStatus || (errRead != nil) != (tc.wantStatus == 0) || exec.refreshCnt.Load() != 0 {
				t.Fatalf("status=%d err=%v renewals=%d", status, errRead, exec.refreshCnt.Load())
			}
		})
	}
}

func TestXAIQuotaSkipsReplacedCredential(t *testing.T) {
	manager := coreauth.NewManager(nil, nil, nil)
	exec := &refreshRecordExecutor{provider: "xai"}
	manager.RegisterExecutor(exec)
	original, err := manager.Register(t.Context(), &coreauth.Auth{
		ID: "xai.json", Provider: "xai", Status: coreauth.StatusActive,
		Metadata: map[string]any{"access_token": "expired", "refresh_token": "grant", "expired": time.Now().Add(-time.Hour).Format(time.RFC3339)},
	})
	if err != nil {
		t.Fatal(err)
	}
	replacement := original.Clone()
	replacement.Metadata["access_token"] = "replacement"
	replacement.Metadata["expired"] = time.Now().Add(time.Hour).Format(time.RFC3339)
	if _, errRegister := manager.Register(t.Context(), replacement); errRegister != nil {
		t.Fatal(errRegister)
	}
	h := NewHandler(&config.Config{}, "", manager)
	token, errToken := h.resolveTokenForAuth(t.Context(), original, "")
	if token != "" || errToken == nil || exec.refreshCnt.Load() != 0 {
		t.Fatal("a stale quota read must not renew or use a replacement credential")
	}
}

func TestQuotaHistoryResponseLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		size := quotaHistoryMaxBodyBytes
		if req.URL.Path == "/over" {
			size++
		}
		_, _ = io.WriteString(w, "{}"+strings.Repeat(" ", size-2))
	}))
	defer server.Close()
	h := NewHandler(&config.Config{}, "", nil)
	auth := &coreauth.Auth{ID: "fixture", Provider: "meta"}
	for _, path := range []string{"/exact", "/over"} {
		status, body, err := h.quotaHistoryDo(t.Context(), auth, http.MethodGet, server.URL+path, nil)
		if status != http.StatusOK {
			t.Fatalf("%s status = %d", path, status)
		}
		if path == "/exact" {
			if err != nil || len(body) != quotaHistoryMaxBodyBytes {
				t.Errorf("at limit: %d bytes, %v", len(body), err)
			}
		} else if err == nil || err.Error() != "quota response too large" || body != nil {
			t.Errorf("over limit: %d bytes, %v", len(body), err)
		}
	}
}
