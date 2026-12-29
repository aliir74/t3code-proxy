package management

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rune-oai/t3code-proxy/internal/clientusage"
	"github.com/rune-oai/t3code-proxy/internal/config"
)

func TestGetClientUsageEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "t3code.yaml")
	rawCfg := `config-version: 8
management:
  allow-remote: false
  secret-key: "test-password"
access:
  api-keys:
    - "key-home-alpha" # Home
    - "key-maryam-beta" # Maryam
`
	if errWrite := os.WriteFile(cfgPath, []byte(rawCfg), 0o600); errWrite != nil {
		t.Fatal(errWrite)
	}
	cfg, errLoad := config.LoadConfig(cfgPath)
	if errLoad != nil {
		t.Fatal(errLoad)
	}
	cfg.AuthDir = filepath.Join(dir, "auth")

	h := NewHandler(cfg, cfgPath, nil)
	h.ApplyClientUsageConfig(cfg)
	t.Cleanup(h.CloseClientUsage)

	nowMs := time.Now().UnixMilli()
	if errPut := h.clientUsageRecorder().PutSync(clientusage.Event{
		ExecutionID:  "req-1",
		TimestampMs:  nowMs - 60_000,
		KeyHash:      clientusage.KeyHash("key-maryam-beta"),
		Provider:     "codex",
		Model:        "gpt-6.3-astra",
		Endpoint:     "/v1/responses",
		StatusCode:   200,
		LatencyMs:    1100,
		InputTokens:  400,
		CachedTokens: 100,
		OutputTokens: 80,
		TotalTokens:  480,
	}); errPut != nil {
		t.Fatal(errPut)
	}

	router := gin.New()
	router.GET("/v8/management/observability/usage/clients", h.GetClientUsage)

	req := httptest.NewRequest(http.MethodGet, "/v8/management/observability/usage/clients?days=7", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var report clientusage.Report
	if errDecode := json.Unmarshal(rec.Body.Bytes(), &report); errDecode != nil {
		t.Fatal(errDecode)
	}
	if report.Summary.TotalRequests != 1 || report.Summary.ActiveClients != 1 || report.Summary.ConfiguredClients != 2 {
		t.Fatalf("unexpected summary: %+v", report.Summary)
	}
	if len(report.Clients) != 2 || report.Clients[0].Label != "Maryam" || report.Clients[1].Label != "Home" {
		t.Fatalf("unexpected clients: %+v", report.Clients)
	}

	// Bad query parameter returns 400.
	badReq := httptest.NewRequest(http.MethodGet, "/v8/management/observability/usage/clients?days=bogus", nil)
	badRec := httptest.NewRecorder()
	router.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("bad days status=%d, want 400", badRec.Code)
	}
}
