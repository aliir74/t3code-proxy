package executor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rune-oai/t3code-proxy/internal/config"
	cliproxyauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
	sdktranslator "github.com/rune-oai/t3code-proxy/sdk/translator"
)

// antigravityTOSBody reproduces the verbatim 403 PERMISSION_DENIED signature from
// issue #7296/#7515: a service-scoped Terms-of-Service suspension carrying an
// ErrorInfo reason=TOS_VIOLATION plus appeal metadata.
const antigravityTOSBody = `{
	"error": {
		"code": 403,
		"message": "This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product.",
		"status": "PERMISSION_DENIED",
		"details": [
			{
				"@type": "type.googleapis.com/google.rpc.ErrorInfo",
				"reason": "TOS_VIOLATION",
				"domain": "cloudcode-pa.googleapis.com",
				"metadata": {
					"uiMessage": "true",
					"appeal_url": "https://forms.gle/hGzM9MEUv2azZsrb9",
					"appeal_url_link_text": "Submit Appeal"
				}
			}
		]
	}
}`

func TestAntigravityTOSViolationParsing(t *testing.T) {
	t.Run("matches verbatim tos signature and extracts appeal url", func(t *testing.T) {
		violation := parseAntigravityTOSViolation([]byte(antigravityTOSBody))
		if violation == nil {
			t.Fatal("parseAntigravityTOSViolation() = nil, want TOS violation match")
		}
		if violation.AppealURL != "https://forms.gle/hGzM9MEUv2azZsrb9" {
			t.Fatalf("AppealURL = %q, want %q", violation.AppealURL, "https://forms.gle/hGzM9MEUv2azZsrb9")
		}
		if violation.AppealURLText != "Submit Appeal" {
			t.Fatalf("AppealURLText = %q, want %q", violation.AppealURLText, "Submit Appeal")
		}
	})

	t.Run("does not match plain 403 permission denied without tos reason", func(t *testing.T) {
		body := `{"error":{"code":403,"status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"SOME_OTHER_REASON"}]}}`
		if violation := parseAntigravityTOSViolation([]byte(body)); violation != nil {
			t.Fatalf("parseAntigravityTOSViolation() = %+v, want nil for non-TOS 403", violation)
		}
	})

	t.Run("does not match 429 resource exhausted", func(t *testing.T) {
		body := `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"RATE_LIMIT_EXCEEDED"}]}}`
		if violation := parseAntigravityTOSViolation([]byte(body)); violation != nil {
			t.Fatalf("parseAntigravityTOSViolation() = %+v, want nil for 429", violation)
		}
	})

	t.Run("does not match empty or invalid body", func(t *testing.T) {
		if violation := parseAntigravityTOSViolation(nil); violation != nil {
			t.Fatalf("parseAntigravityTOSViolation(nil) = %+v, want nil", violation)
		}
		if violation := parseAntigravityTOSViolation([]byte("not json")); violation != nil {
			t.Fatalf("parseAntigravityTOSViolation(invalid) = %+v, want nil", violation)
		}
	})
}

func TestAntigravityTOSStatusErrTerminal(t *testing.T) {
	err := newAntigravityStatusErr(403, []byte(antigravityTOSBody))
	if !err.credentialScoped {
		t.Fatal("newAntigravityStatusErr(TOS).credentialScoped = false, want true (terminal credential state)")
	}
}

func TestAntigravityTOSPoolPause(t *testing.T) {
	resetAntigravityCreditsRetryState()
	t.Cleanup(resetAntigravityCreditsRetryState)

	auth := &cliproxyauth.Auth{ID: "tos-auth", Provider: "antigravity"}
	other := &cliproxyauth.Auth{ID: "sibling-auth", Provider: "antigravity"}

	// By default (empty TOSPauseWindow or nil config), TOS_VIOLATION must not pause the pool.
	defaultCfg := &config.Config{}
	markAntigravityTOSPause(defaultCfg, auth)
	if antigravityInTOSPause(defaultCfg, auth) || antigravityInTOSPause(defaultCfg, other) {
		t.Fatal("antigravityInTOSPause() = true by default, want no pool-wide pause unless explicitly configured")
	}
	markAntigravityTOSPause(nil, auth)
	if antigravityInTOSPause(nil, auth) || antigravityInTOSPause(nil, other) {
		t.Fatal("antigravityInTOSPause(nil) = true, want no pool-wide pause")
	}

	// When explicitly configured, TOS_VIOLATION pauses the entire pool.
	cfg := &config.Config{}
	cfg.Antigravity.TOSPauseWindow = "6h"
	if antigravityInTOSPause(cfg, auth) {
		t.Fatal("antigravityInTOSPause() = true before any TOS violation")
	}
	markAntigravityTOSPause(cfg, auth)
	if !antigravityInTOSPause(cfg, auth) {
		t.Fatal("antigravityInTOSPause() = false after TOS violation, want pool-wide pause")
	}
	// A different auth in the same pool must also be paused.
	if !antigravityInTOSPause(cfg, other) {
		t.Fatal("antigravityInTOSPause() = false for sibling credential, want pool-wide pause")
	}

	// A 429 quota result must never create or extend the pause.
	antigravityTOSPauseUntil.Clear()
	decision := decideAntigravity429([]byte(`{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"RATE_LIMIT_EXCEEDED"},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"0.5s"}]}}`))
	if decision.kind == antigravity429DecisionFullQuotaExhausted {
		t.Fatalf("decideAntigravity429() = %q, want transient rate-limit decision", decision.kind)
	}
	if antigravityInTOSPause(cfg, auth) {
		t.Fatal("antigravityInTOSPause() = true after 429-only handling, want no pause")
	}
}

func TestAntigravityTOSPauseWindowConfigurable(t *testing.T) {
	resetAntigravityCreditsRetryState()
	t.Cleanup(resetAntigravityCreditsRetryState)

	auth := &cliproxyauth.Auth{ID: "tos-auth", Provider: "antigravity"}

	// Unset, disabled, zero, negative, and invalid windows must not pause the pool.
	for _, raw := range []string{"", "0", "off", "false", "none", "disabled", "0s", "-1m", "invalid"} {
		resetAntigravityCreditsRetryState()
		cfg := &config.Config{}
		cfg.Antigravity.TOSPauseWindow = raw
		markAntigravityTOSPause(cfg, auth)
		if antigravityInTOSPause(cfg, auth) {
			t.Fatalf("antigravityInTOSPause() = true for TOSPauseWindow=%q, want no pause", raw)
		}
	}

	// A custom positive window must be honored.
	custom := &config.Config{}
	custom.Antigravity.TOSPauseWindow = "2h"
	markAntigravityTOSPause(custom, auth)
	if !antigravityInTOSPause(custom, auth) {
		t.Fatal("antigravityInTOSPause() = false with custom 2h window, want pause")
	}
}

func TestAntigravityTOSErrorCarriesTerminalMarker(t *testing.T) {
	err := newAntigravityStatusErr(403, []byte(antigravityTOSBody))
	if !err.IsTerminalTOSViolation() {
		t.Fatal("newAntigravityStatusErr(TOS).IsTerminalTOSViolation() = false, want true")
	}
	// Non-TOS 403 must not be marked terminal.
	plain := newAntigravityStatusErr(403, []byte(`{"error":{"code":403,"status":"PERMISSION_DENIED"}}`))
	if plain.IsTerminalTOSViolation() {
		t.Fatal("newAntigravityStatusErr(plain 403).IsTerminalTOSViolation() = true, want false")
	}
}

// TestAntigravityClaudeNonStream_SSEErrorFrameIsTerminal verifies that a TOS
// error frame arriving inside an HTTP 200 SSE stream is surfaced as the
// terminal tos_violation error (so the credential is deactivated), not
// swallowed by the aggregation loop into a generic empty-output failure.
func TestAntigravityClaudeNonStream_SSEErrorFrameIsTerminal(t *testing.T) {
	resetAntigravityCreditsRetryState()
	t.Cleanup(resetAntigravityCreditsRetryState)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// One normal data frame followed by the TOS error frame.
		_, _ = w.Write([]byte("data: " + `{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"partial"}]}}]}}` + "\n\n"))
		tosLine := strings.Join(strings.Fields(antigravityTOSBody), " ")
		_, _ = w.Write([]byte("data: " + tosLine + "\n\n"))
	}))
	defer server.Close()

	exec := NewAntigravityExecutor(&config.Config{})
	auth := &cliproxyauth.Auth{
		ID:         "tos-sse",
		Attributes: map[string]string{"base_url": server.URL},
		Metadata: map[string]any{
			"access_token": "token",
			"project_id":   "project-1",
			"expired":      time.Now().Add(time.Hour).Format(time.RFC3339),
		},
	}

	_, err := exec.executeClaudeNonStream(context.Background(), auth, cliproxyexecutor.Request{
		Model:   "claude-sonnet-4-6",
		Payload: []byte(`{"request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}}`),
	}, cliproxyexecutor.Options{SourceFormat: sdktranslator.FormatAntigravity})
	if err == nil {
		t.Fatal("executeClaudeNonStream() = nil, want terminal TOS error")
	}
	sErr, ok := err.(statusErr)
	if !ok {
		t.Fatalf("error type = %T, want statusErr", err)
	}
	if !sErr.IsTerminalTOSViolation() {
		t.Fatalf("IsTerminalTOSViolation() = false; error was swallowed by aggregation: %v", err)
	}
	if sErr.ErrorCode() != "tos_violation" {
		t.Fatalf("ErrorCode() = %q, want tos_violation", sErr.ErrorCode())
	}
}

// TestAntigravityClaudeNonStream_MultiLineSSEErrorIsTerminal verifies that a
// TOS error event split across multiple SSE data: lines is reassembled and
// surfaced as a terminal error rather than being dropped by line-by-line
// classification.
func TestAntigravityClaudeNonStream_MultiLineSSEErrorIsTerminal(t *testing.T) {
	resetAntigravityCreditsRetryState()
	t.Cleanup(resetAntigravityCreditsRetryState)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: " + `{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"partial"}]}}]}}` + "\n\n"))
		// Split the TOS error object across two data: lines at a field boundary
		// (real SSE framers break between JSON tokens, not inside a string).
		tosLine := strings.Join(strings.Fields(antigravityTOSBody), " ")
		mid := strings.Index(tosLine, `"details"`) - 1
		_, _ = w.Write([]byte("data: " + tosLine[:mid] + "\n"))
		_, _ = w.Write([]byte("data: " + tosLine[mid:] + "\n\n"))
	}))
	defer server.Close()

	exec := NewAntigravityExecutor(&config.Config{})
	auth := &cliproxyauth.Auth{
		ID:         "tos-sse-multiline",
		Attributes: map[string]string{"base_url": server.URL},
		Metadata: map[string]any{
			"access_token": "token",
			"project_id":   "project-1",
			"expired":      time.Now().Add(time.Hour).Format(time.RFC3339),
		},
	}
	_, err := exec.executeClaudeNonStream(context.Background(), auth, cliproxyexecutor.Request{
		Model:   "claude-sonnet-4-6",
		Payload: []byte(`{"request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}}`),
	}, cliproxyexecutor.Options{SourceFormat: sdktranslator.FormatAntigravity})
	if err == nil {
		t.Fatal("executeClaudeNonStream() = nil, want terminal TOS error for multi-line event")
	}
	sErr, ok := err.(statusErr)
	if !ok || !sErr.IsTerminalTOSViolation() {
		t.Fatalf("err = %v (%T), want terminal tos_violation statusErr", err, err)
	}
}

func TestAntigravityTOSContactSupport(t *testing.T) {
	for _, reason := range []string{"TOS_VIOLATION_CONTACT_SUPPORT", "WORKSPACE_TOS_VIOLATION_CONTACT_SUPPORT"} {
		t.Run(reason, func(t *testing.T) {
			details := `[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"` + reason + `"},
				{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"TOS_VIOLATION","metadata":{"appeal_url":"https://example.com/appeal"}}]`
			for _, body := range []string{
				strings.Replace(antigravityTOSBody, "TOS_VIOLATION", reason, 1),
				`{"error":{"details":` + details + `}}`,
				`{"details":` + details + `}`,
			} {
				err := newAntigravityStatusErr(http.StatusForbidden, []byte(body))
				if !err.IsTerminalTOSViolation() || !err.IsCredentialScoped() || err.TOSAppealMetadata()["tos_appeal_url"] == "" {
					t.Fatalf("expected terminal credential error with appeal for %s", body)
				}
				if newAntigravityStatusErr(http.StatusTooManyRequests, []byte(body)).IsTerminalTOSViolation() {
					t.Fatal("deactivated a credential on HTTP 429")
				}
			}
		})
	}
	for _, body := range []string{
		`{"details":[{"reason":"TOS_VIOLATION"}]}`,
		`{"details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"NOT_TOS_VIOLATION"}]}`,
		`{"error":{"code":429,"details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"TOS_VIOLATION"}]}}`,
	} {
		if newAntigravityStatusErr(http.StatusForbidden, []byte(body)).IsTerminalTOSViolation() {
			t.Fatalf("unexpected terminal refusal for %s", body)
		}
	}
}

func TestAntigravityTOSPauseCoversCreditsAndDirectRequests(t *testing.T) {
	resetAntigravityCreditsRetryState()
	t.Cleanup(resetAntigravityCreditsRetryState)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(antigravityTOSBody))
	}))
	defer server.Close()
	cfg := &config.Config{}
	cfg.Antigravity.TOSPauseWindow = "1h"
	exec := NewAntigravityExecutor(cfg)
	auth := &cliproxyauth.Auth{
		ID: t.Name(), Provider: "antigravity",
		Attributes: map[string]string{"base_url": server.URL},
		Metadata:   map[string]any{"access_token": "token", "expired": time.Now().Add(time.Hour).Format(time.RFC3339)},
	}
	exec.updateAntigravityCreditsBalance(t.Context(), auth, "token")
	if !antigravityInTOSPause(cfg, auth) {
		t.Fatal("credits refusal did not arm the configured pause")
	}
	exec.updateAntigravityCreditsBalance(t.Context(), auth, "token")
	req := httptest.NewRequest(http.MethodGet, server.URL, nil)
	_, err := exec.HttpRequest(t.Context(), auth, req)
	if status, ok := err.(*cliproxyauth.Error); !ok || !status.IsRequestScoped() || status.StatusCode() != http.StatusServiceUnavailable || calls.Load() != 1 {
		t.Fatalf("attempts = %d, error = %v, want only the initial credits request", calls.Load(), err)
	}
}

func TestAntigravityTOSInBandRefusal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(antigravityTOSBody))
	}))
	defer server.Close()
	exec := NewAntigravityExecutor(&config.Config{})
	auth := &cliproxyauth.Auth{
		ID: t.Name(), Provider: "antigravity",
		Attributes: map[string]string{"base_url": server.URL},
		Metadata:   map[string]any{"access_token": "token", "project_id": "test", "expired": time.Now().Add(time.Hour).Format(time.RFC3339)},
	}
	req := cliproxyexecutor.Request{Model: "gemini-3-flash", Payload: []byte(`{"request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}}`)}
	opts := cliproxyexecutor.Options{SourceFormat: sdktranslator.FormatAntigravity}
	for name, call := range map[string]func(context.Context, *cliproxyauth.Auth, cliproxyexecutor.Request, cliproxyexecutor.Options) (cliproxyexecutor.Response, error){
		"execute": exec.Execute, "count": exec.CountTokens,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := call(t.Context(), auth, req, opts)
			if status, ok := err.(statusErr); !ok || !status.IsTerminalTOSViolation() || status.StatusCode() != http.StatusForbidden {
				t.Fatalf("expected terminal HTTP 403, got %v", err)
			}
		})
	}
}

func TestAntigravityTOSProjectDiscovery(t *testing.T) {
	resetAntigravityCreditsRetryState()
	t.Cleanup(resetAntigravityCreditsRetryState)
	cfg := &config.Config{}
	cfg.Antigravity.TOSPauseWindow = "1h"
	auth := &cliproxyauth.Auth{
		ID: t.Name(), Provider: "antigravity",
		Metadata: map[string]any{"access_token": "token", "expired": time.Now().Add(time.Hour).Format(time.RFC3339)},
	}
	var calls atomic.Int32
	ctx := context.WithValue(t.Context(), "cliproxy.roundtripper", roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(antigravityTOSBody))}, nil
	}))
	exec := NewAntigravityExecutor(cfg)
	_, err := exec.PrepareRequestAuth(ctx, auth)
	if status, ok := err.(statusErr); !ok || !status.IsTerminalTOSViolation() || status.TOSAppealMetadata()["tos_appeal_url"] == "" {
		t.Fatalf("expected project refusal and appeal, got %v", err)
	}
	_, err = exec.PrepareRequestAuth(ctx, auth)
	if status, ok := err.(*cliproxyauth.Error); !ok || !status.IsRequestScoped() || calls.Load() != 1 {
		t.Fatalf("expected a pause without another attempt, got %v after %d calls", err, calls.Load())
	}
}
