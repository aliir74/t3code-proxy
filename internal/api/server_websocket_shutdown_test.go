package api

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rune-oai/t3code-proxy/internal/config"
	"github.com/rune-oai/t3code-proxy/internal/registry"
	sdkaccess "github.com/rune-oai/t3code-proxy/sdk/access"
	"github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
	"github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
)

type shutdownTurnExecutor struct {
	serverResponsesWebsocketCaptureExecutor
	started  chan struct{}
	release  chan struct{}
	canceled chan struct{}
}

func (e *shutdownTurnExecutor) ExecuteStream(ctx context.Context, a *auth.Auth, req executor.Request, opts executor.Options) (*executor.StreamResult, error) {
	select {
	case e.started <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-e.release:
		return e.serverResponsesWebsocketCaptureExecutor.ExecuteStream(ctx, a, req, opts)
	case <-ctx.Done():
		close(e.canceled)
		return nil, ctx.Err()
	}
}

func TestStopResponsesWebsocket(t *testing.T) {
	for _, mode := range []string{"finish", "cancel", "immediate", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			cfg := &config.Config{ShutdownTimeoutSeconds: 10}
			if mode == "immediate" {
				cfg.ShutdownTimeoutSeconds = 0
			}
			s := newTestServerWithConfig(t, cfg)
			s.accessManager.SetProviders([]sdkaccess.Provider{&revocableServerAccessProvider{}})
			e := &shutdownTurnExecutor{started: make(chan struct{}), release: make(chan struct{}), canceled: make(chan struct{})}
			s.handlers.AuthManager.RegisterExecutor(e)
			a := &auth.Auth{ID: "ws-shutdown", Provider: "codex", Status: auth.StatusActive}
			if _, err := s.handlers.AuthManager.Register(t.Context(), a); err != nil {
				t.Fatal(err)
			}
			registry.GetGlobalRegistry().RegisterClient(a.ID, a.Provider, []*registry.ModelInfo{{ID: "ws-shutdown-model"}})
			defer registry.GetGlobalRegistry().UnregisterClient(a.ID)
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			stopping := make(chan struct{})
			s.server.RegisterOnShutdown(func() { close(stopping) })
			go func() { _ = s.server.Serve(ln) }()
			defer func() { _ = s.server.Close() }()
			conn, _, err := websocket.DefaultDialer.Dial("ws://"+ln.Addr().String()+"/v1/responses", http.Header{"Authorization": {"Bearer key-1"}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
			turn := []byte(`{"type":"response.create","model":"ws-shutdown-model","input":[{"type":"message","role":"user","content":"test"}]}`)
			if errWrite := conn.WriteMessage(websocket.TextMessage, turn); errWrite != nil {
				t.Fatal(errWrite)
			}
			select {
			case <-e.started:
			case <-ctx.Done():
				t.Fatal("execution did not start")
			}
			if mode == "disconnect" {
				_ = conn.Close()
				select {
				case <-e.canceled:
				case <-ctx.Done():
					t.Fatal("disconnect did not cancel stalled execution")
				}
			}
			drainCtx, stopDrain := context.WithCancel(ctx)
			defer stopDrain()
			done := make(chan error, 1)
			go func() { done <- s.Stop(drainCtx) }()
			if mode == "finish" || mode == "cancel" {
				select {
				case <-stopping:
				case <-ctx.Done():
					t.Fatal("HTTP drain did not start")
				}
				if mode == "finish" {
					if errWrite := conn.WriteMessage(websocket.TextMessage, turn); errWrite != nil {
						t.Fatal(errWrite)
					}
					close(e.release)
				} else {
					stopDrain()
				}
			}
			select {
			case errStop := <-done:
				if errStop != nil {
					t.Fatal(errStop)
				}
			case <-ctx.Done():
				t.Fatal("shutdown did not finish")
			}
			if mode == "finish" {
				_, msg, errRead := conn.ReadMessage()
				if errRead != nil || !strings.Contains(string(msg), `"response.completed"`) {
					t.Fatalf("final frame %q, %v", msg, errRead)
				}
				if _, _, errClose := conn.ReadMessage(); !websocket.IsCloseError(errClose, websocket.CloseGoingAway) {
					t.Fatalf("expected going away, got %v", errClose)
				}
			} else {
				select {
				case <-e.canceled:
				case <-ctx.Done():
					t.Fatal("stalled execution was not canceled")
				}
			}
			select {
			case <-s.responsesHandler.DrainWebsockets():
			case <-ctx.Done():
				t.Fatal("WebSocket handler did not exit")
			}
		})
	}
}
