package api

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/rune-oai/t3code-proxy/internal/config"
)

func TestHandlerRuntimeReloadConcurrentWithModelLists(t *testing.T) {
	server := newTestServer(t)
	host := &mockModelListInterceptorHost{}
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 500; i++ {
			server.handlers.SetPluginHost(host)
			server.handlers.UpdateClients(&config.SDKConfig{RequestLog: i%2 == 0})
			server.handlers.SetPluginHost(nil)
		}
	}()
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 500; i++ {
			req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
			req.Header.Set("Authorization", "Bearer test-key")
			req.Header.Set("User-Agent", "codex_cli_rs/0.100.0")
			rr := httptest.NewRecorder()
			server.engine.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Errorf("model list status = %d, want 200", rr.Code)
				return
			}
		}
	}()
	close(start)
	wg.Wait()
}

func TestManagementReloadWhileServing(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "")
	cfg := &config.Config{}
	s := newTestServerWithConfig(t, cfg)
	defer func() { _ = s.Stop(t.Context()) }()
	read := func() int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v8/management/quota-history", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		s.engine.ServeHTTP(w, req)
		return w.Code
	}
	if got := read(); got != http.StatusNotFound {
		t.Fatalf("disabled status = %d", got)
	}
	before := len(s.engine.Routes())
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		<-start
		for range 100 {
			got := read()
			if got != http.StatusNotFound && got != http.StatusUnauthorized && got != http.StatusForbidden {
				t.Errorf("unexpected unauthenticated status %d", got)
				return
			}
		}
	})
	close(start)
	cfg.RemoteManagement.SecretKey = "synthetic-test-secret"
	s.UpdateClients(cfg)
	wg.Wait()
	if got := read(); got != http.StatusUnauthorized && got != http.StatusForbidden {
		t.Fatalf("enabled status = %d", got)
	}
	cfg.RemoteManagement.SecretKey = ""
	s.UpdateClients(cfg)
	if got := read(); got != http.StatusNotFound {
		t.Fatalf("disabled again status = %d", got)
	}
	if after := len(s.engine.Routes()); before != after {
		t.Fatalf("route count changed during reload: %d -> %d", before, after)
	}
}
