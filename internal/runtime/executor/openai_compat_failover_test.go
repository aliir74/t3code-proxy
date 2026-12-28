package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rune-oai/t3code-proxy/internal/config"
	"github.com/rune-oai/t3code-proxy/internal/registry"
	auth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
	exec "github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
	"github.com/rune-oai/t3code-proxy/sdk/translator"
)

const failoverProvider = "openai-compatible-failover"
const failoverModel = "compat-fixture-model"

func compatPool(t *testing.T, base string, count int) *auth.Manager {
	t.Helper()
	cfg := &config.Config{}
	m := auth.NewManager(nil, &auth.FillFirstSelector{}, nil)
	m.SetConfig(cfg)
	m.SetRetryConfig(0, 0, 0)
	m.RegisterExecutor(NewOpenAICompatExecutor(failoverProvider, cfg))
	for i := range count {
		id := fmt.Sprintf("fixture-%d", i)
		registry.GetGlobalRegistry().RegisterClient(id, failoverProvider, []*registry.ModelInfo{{ID: failoverModel}})
		t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(id) })
		_, err := m.Register(t.Context(), &auth.Auth{
			ID: id, Provider: failoverProvider, Status: auth.StatusActive,
			Attributes: map[string]string{"api_key": id, "base_url": base, "provider_key": failoverProvider, "compat_name": "failover"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func compatFixtureRequest(stream bool) (exec.Request, exec.Options) {
	payload := []byte(fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hello"}],"stream":%t}`, failoverModel, stream))
	return exec.Request{Model: failoverModel, Payload: payload}, exec.Options{SourceFormat: translator.FormatOpenAI, Stream: stream, OriginalRequest: payload}
}

func runCompatRequest(ctx context.Context, m *auth.Manager, stream bool) (string, error) {
	req, opts := compatFixtureRequest(stream)
	providers := []string{failoverProvider}
	if !stream {
		result, err := m.Execute(ctx, providers, req, opts)
		return string(result.Payload), err
	}
	result, err := m.ExecuteStream(ctx, providers, req, opts)
	if err != nil {
		return "", err
	}
	var buf strings.Builder
	for chunk := range result.Chunks {
		if chunk.Err != nil {
			err = chunk.Err
		}
		buf.Write(chunk.Payload)
	}
	return buf.String(), err
}

type compatTestTransport struct {
	attempts     atomic.Int32
	timeoutFirst bool
}

func (tr *compatTestTransport) RoundTripperFor(_ *auth.Auth) http.RoundTripper { return tr }

func (tr *compatTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if tr.attempts.Add(1) == 1 && tr.timeoutFirst {
		_ = req.Body.Close()
		return nil, context.DeadlineExceeded
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestOpenAICompatAccountFailover(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, first := range []string{"429", "503", "timeout", "embedded429", "invalid-request"} {
			t.Run(fmt.Sprintf("%s/stream=%t", first, stream), func(t *testing.T) {
				var hits atomic.Int32
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					hits.Add(1)
					switch r.Header.Get("Authorization") {
					case "Bearer fixture-0":
						w.Header().Set("Retry-After", "60")
						switch first {
						case "429":
							w.WriteHeader(429)
							_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"rate limited"}}`)
						case "503":
							http.Error(w, "unavailable", 503)
						case "embedded429":
							data := `{"error":{"status":429,"message":"rate limited"}}`
							if stream {
								data = "data: " + data + "\n\n"
							}
							_, _ = io.WriteString(w, data)
						case "invalid-request":
							http.Error(w, `{"error":{"type":"invalid_request_error","message":"invalid model input"}}`, 400)
						default:
							t.Error("timed-out account was retried")
							w.WriteHeader(500)
						}
					case "Bearer fixture-1":
						if stream {
							w.Header().Set("Content-Type", "text/event-stream")
							_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"content":"recovered"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
						} else {
							_, _ = io.WriteString(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"recovered"},"finish_reason":"stop"}]}`)
						}
					default:
						t.Error("unexpected account")
						w.WriteHeader(500)
					}
				}))
				defer upstream.Close()
				m := compatPool(t, upstream.URL, 2)
				tr := &compatTestTransport{timeoutFirst: first == "timeout"}
				m.SetRoundTripperProvider(tr)
				out, err := runCompatRequest(t.Context(), m, stream)
				if first == "invalid-request" {
					if err == nil || tr.attempts.Load() != 1 || out != "" {
						t.Fatalf("invalid input: attempts=%d error=%v", tr.attempts.Load(), err)
					}
					return
				}
				wantHits := int32(2)
				if tr.timeoutFirst {
					wantHits = 1
				}
				if err != nil || !strings.Contains(out, "recovered") || tr.attempts.Load() != 2 || hits.Load() != wantHits {
					t.Fatalf("attempts=%d hits=%d response=%q error=%v", tr.attempts.Load(), hits.Load(), out, err)
				}
				if first == "429" || first == "embedded429" {
					failed, _ := m.GetByID("fixture-0")
					state := failed.ModelStates[failoverModel]
					if state == nil || state.NextRetryAfter.Before(time.Now().Add(45*time.Second)) {
						t.Fatalf("missing first account's retry deadline: %+v", state)
					}
				}
			})
		}
	}
}

func TestOpenAICompatAcceptedStreamDisconnect(t *testing.T) {
	disconnected := make(chan struct{})
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) != 1 {
			t.Error("replayed stream")
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"content":"first"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(disconnected)
	}))
	defer upstream.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := compatPool(t, upstream.URL, 2)
	req, opts := compatFixtureRequest(true)
	result, err := m.ExecuteStream(ctx, []string{failoverProvider}, req, opts)
	if err != nil {
		t.Fatal(err)
	}
	if chunk := <-result.Chunks; !strings.Contains(string(chunk.Payload), "first") {
		t.Fatal("missing first chunk")
	}
	cancel()
	select {
	case <-disconnected:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream request was not canceled")
	}
	select {
	case chunk, open := <-result.Chunks:
		if open {
			t.Fatalf("unexpected chunk after cancellation: %v", chunk.Err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stream channel remained open")
	}
}

func TestOpenAICompatMalformedReplies(t *testing.T) {
	for _, test := range []struct {
		name, body    string
		stream, short bool
	}{
		{"bad JSON", `{"fixture-private":`, false, false},
		{"non-object", "null", false, false},
		{"short response", "fixture-private", false, true},
		{"broken SSE", "data: {\"fixture-private\":\n\n", true, false},
		{"non-object SSE", "data: []\n\n", true, false},
		{"incomplete error", "event: error", true, false},
		{"empty stream", ": heartbeat\n\n", true, false},
		{"broken transport", "data: fixture-private", true, true},
		{"malformed plain JSON", `{"fixture-private":`, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if test.short {
					w.Header().Set("Content-Length", "1000")
				}
				_, _ = io.WriteString(w, test.body)
			}))
			defer upstream.Close()
			m := compatPool(t, upstream.URL, 1)
			out, err := runCompatRequest(t.Context(), m, test.stream)
			status, ok := errors.AsType[interface {
				error
				StatusCode() int
			}](err)
			if !ok || status.StatusCode() != 502 || out != "" || strings.Contains(err.Error(), "fixture-private") {
				t.Fatalf("expected sanitized 502 without output, got %q %v", out, err)
			}
		})
	}
}

func TestOpenAICompatPartialRefusalKeepsRetryAfter(t *testing.T) {
	for _, kind := range []string{"short", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "17")
				if kind == "short" {
					w.Header().Set("Content-Length", "4096")
				}
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = io.WriteString(w, "fixture-private")
				if kind == "oversized" {
					_, _ = w.Write(make([]byte, openAICompatMaxErrorBytes))
				}
			}))
			defer upstream.Close()
			e := NewOpenAICompatExecutor(failoverProvider, &config.Config{})
			account := &auth.Auth{Attributes: map[string]string{"base_url": upstream.URL, "api_key": "fixture"}}
			for _, stream := range []bool{false, true} {
				req, opts := compatFixtureRequest(stream)
				var err error
				if stream {
					_, err = e.ExecuteStream(t.Context(), account, req, opts)
				} else {
					_, err = e.Execute(t.Context(), account, req, opts)
				}
				failure, ok := errors.AsType[statusErr](err)
				if !ok || failure.StatusCode() != 429 || failure.RetryAfter() == nil || *failure.RetryAfter() != 17*time.Second || strings.Contains(err.Error(), "fixture-private") {
					t.Fatalf("stream=%t: expected a content-free 429 with a 17s retry delay", stream)
				}
			}
		})
	}
}
