package executor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	cliproxyexecutor "github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
)

// The disconnect notice cancels the request, so an error that ends a buffered start must arrive first.
func TestCodexWebsocketDeliversBufferedErrorBeforeDisconnectNotice(t *testing.T) {
	const quotaErrorFrame = `{"type":"error","error":{"message":"You exceeded your current quota.","type":"insufficient_quota","code":"insufficient_quota"},"sequence_number":3}`

	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock := withMockClock(t, t0)

	// Advance the clock right after the first buffered frame (response.created)
	// is processed so the subsequent quotaErrorFrame arrives after timeout.
	frameChecks := make(chan struct{}, 4)
	cleanup := setCodexBootstrapNowForTest(func() time.Time {
		select {
		case frameChecks <- struct{}{}:
		default:
		}
		return clock.now()
	})
	t.Cleanup(cleanup)

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, errUpgrade := upgrader.Upgrade(w, r, nil)
		if errUpgrade != nil {
			return
		}
		defer func() {
			if errClose := conn.Close(); errClose != nil {
				t.Errorf("close websocket: %v", errClose)
			}
		}()
		if _, _, errRead := conn.ReadMessage(); errRead != nil {
			return
		}
		// Wait for bootstrapStart, send response.created, wait for its frame check, then expire timeout.
		<-frameChecks
		_ = conn.WriteMessage(websocket.TextMessage, []byte(codexCreatedEvent))
		<-frameChecks
		clock.advance(11 * time.Second)
		_ = conn.WriteMessage(websocket.TextMessage, []byte(quotaErrorFrame))
		// Hold the connection open until the client closes it so the test
		// observes executor disconnect notification rather than server-induced EOF.
		_, _, _ = conn.ReadMessage()
	}))
	defer srv.Close()

	cfg := codexBufferingConfigWithTimeout(true, "10s")
	cfg.Codex.ModelLevelCooling = true
	exec := NewCodexWebsocketsExecutor(cfg)
	exec.store = &codexWebsocketSessionStore{sessions: make(map[string]*codexWebsocketSession)}

	const sessionID = "buffered-error-session"
	disconnectCh := exec.UpstreamDisconnectChan(sessionID)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	canceled := make(chan struct{})
	go func() {
		<-disconnectCh
		cancel()
		close(canceled)
	}()

	req, opts := codexWebsocketRequest()
	opts.Metadata = map[string]any{cliproxyexecutor.ExecutionSessionMetadataKey: sessionID}
	result, err := exec.ExecuteStream(ctx, codexTestAuth(srv.URL), req, opts)
	if err != nil {
		t.Fatalf("expected timed-out bootstrap error to be delivered in-stream, got direct err=%v", err)
	}

	select {
	case <-canceled:
		t.Fatal("disconnect notification fired and canceled ctx before buffered error was delivered")
	default:
	}

	payloads, streamErr := drainChunks(result)
	if !strings.Contains(string(payloads), "response.created") {
		t.Fatalf("expected buffered response.created payload before error, got %q", payloads)
	}
	if streamErr == nil {
		t.Fatal("expected in-stream quota error after timeout")
	}
	if got := statusCodeFromTestError(t, streamErr); got != http.StatusTooManyRequests {
		t.Fatalf("status code = %d, want 429", got)
	}
	var scoped interface{ IsCredentialScoped() bool }
	if !errors.As(streamErr, &scoped) || !scoped.IsCredentialScoped() {
		t.Fatalf("expected credential-scoped error, got %T %v", streamErr, streamErr)
	}
	var retry interface{ RetryAfter() *time.Duration }
	if errors.As(streamErr, &retry) && retry.RetryAfter() != nil {
		t.Fatalf("expected nil RetryAfter for error without reset hint, got %v", *retry.RetryAfter())
	}
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("downstream disconnect was never signalled after the error was delivered")
	}
}
