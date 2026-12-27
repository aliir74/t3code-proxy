package executor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rune-oai/t3code-proxy/internal/clienterror"
	"github.com/rune-oai/t3code-proxy/internal/config"
	cliproxyauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
	"github.com/rune-oai/t3code-proxy/sdk/cliproxy/usage"
	sdktranslator "github.com/rune-oai/t3code-proxy/sdk/translator"
)

type metaTerminalDisconnectUsageCapture struct {
	authID  string
	records chan usage.Record
}

func (c *metaTerminalDisconnectUsageCapture) HandleUsage(_ context.Context, record usage.Record) {
	if c == nil || record.Provider != "meta" || record.AuthID != c.authID {
		return
	}
	select {
	case c.records <- record:
	default:
	}
}

type metaTerminalDisconnectUsageNoop struct{}

func (metaTerminalDisconnectUsageNoop) HandleUsage(context.Context, usage.Record) {}

const (
	metaTerminalDisconnectDelta     = "data: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg_1\",\"output_index\":0,\"content_index\":0,\"delta\":\"hello\"}\n\n"
	metaTerminalDisconnectCompleted = "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"object\":\"response\",\"status\":\"completed\",\"model\":\"muse-wonder-1.0\",\"output\":[{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"hello\"}]}],\"usage\":{\"input_tokens\":10,\"output_tokens\":5,\"total_tokens\":15}}}\n\n"
)

// The upstream keeps the body open after the written events, as Meta does
// while it still has to send response.subscription_usage. A Claude client
// cancels once it sees cancelAfter.
func runMetaClaudeDisconnect(t *testing.T, upstreamSSE, cancelAfter string) usage.Record {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, upstreamSSE)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	auth := &cliproxyauth.Auth{
		ID:       t.Name(),
		Provider: "meta",
		Attributes: map[string]string{
			"api_key":  "meta-token",
			"base_url": server.URL,
		},
	}
	capture := &metaTerminalDisconnectUsageCapture{authID: auth.ID, records: make(chan usage.Record, 1)}
	usage.RegisterNamedPlugin(t.Name(), capture)
	t.Cleanup(func() {
		usage.RegisterNamedPlugin(t.Name(), metaTerminalDisconnectUsageNoop{})
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, errExecute := NewMetaExecutor(&config.Config{}).ExecuteStream(ctx, auth, cliproxyexecutor.Request{
		Model:   "muse-wonder-1.0",
		Payload: []byte(`{"model":"muse-wonder-1.0","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hello"}]}`),
	}, cliproxyexecutor.Options{
		SourceFormat: sdktranslator.FormatClaude,
		Stream:       true,
	})
	if errExecute != nil {
		t.Fatalf("ExecuteStream() error = %v", errExecute)
	}

	canceled := false
	for chunk := range result.Chunks {
		if chunk.Err != nil {
			t.Fatalf("unexpected stream error before cancellation: %v", chunk.Err)
		}
		if strings.Contains(string(chunk.Payload), cancelAfter) {
			canceled = true
			cancel()
			break
		}
	}
	if !canceled {
		t.Fatalf("stream ended before %q", cancelAfter)
	}

	select {
	case record := <-capture.records:
		return record
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for usage record")
		return usage.Record{}
	}
}

func TestMetaStream_ClientDisconnectAfterTerminalEventIsNotFailed(t *testing.T) {
	record := runMetaClaudeDisconnect(t, metaTerminalDisconnectDelta+metaTerminalDisconnectCompleted, "message_stop")
	if record.Failed {
		t.Fatalf("usage record marked failed: status=%d", record.Fail.StatusCode)
	}
	if record.Detail.InputTokens != 10 || record.Detail.OutputTokens != 5 {
		t.Fatalf("reported usage = %+v, want input 10 output 5", record.Detail)
	}
}

func TestMetaStream_ClientDisconnectBeforeTerminalEventIsFailed(t *testing.T) {
	record := runMetaClaudeDisconnect(t, metaTerminalDisconnectDelta, "content_block_delta")
	if !record.Failed {
		t.Fatal("usage record not marked failed")
	}
	if record.Fail.StatusCode != clienterror.StatusClientClosedRequest {
		t.Fatalf("Fail.StatusCode = %d, want %d", record.Fail.StatusCode, clienterror.StatusClientClosedRequest)
	}
}

func TestMetaTerminalEvents(t *testing.T) {
	done := strings.Replace(metaTerminalDisconnectCompleted, "response.completed", "response.done", 1)
	sse := metaTerminalDisconnectDelta + "event: response.done\n" + done
	for _, tc := range []struct {
		name, body, want          string
		stream, native, truncated bool
	}{
		{"cut off", metaTerminalDisconnectDelta, "hello", true, false, true},
		{"Claude stream", sse, "event: message_stop", true, false, false},
		{"Responses stream", sse, "event: response.done", true, true, false},
		{"buffered SSE", sse, "hello", false, false, false},
		{"direct response", strings.TrimPrefix(done, "data: "), "hello", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if strings.HasPrefix(tc.body, "data:") {
					w.Header().Set("Content-Type", "text/event-stream")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()

			auth := &cliproxyauth.Auth{
				ID: t.Name(), Provider: "meta",
				Attributes: map[string]string{"api_key": "meta-token", "base_url": server.URL},
			}
			capture := &metaTerminalDisconnectUsageCapture{authID: auth.ID, records: make(chan usage.Record, 1)}
			usage.RegisterNamedPlugin(t.Name(), capture)
			t.Cleanup(func() { usage.RegisterNamedPlugin(t.Name(), metaTerminalDisconnectUsageNoop{}) })

			exec := NewMetaExecutor(&config.Config{})
			opts := cliproxyexecutor.Options{SourceFormat: sdktranslator.FormatClaude, Stream: tc.stream}
			req := cliproxyexecutor.Request{Model: "muse-wonder-1.0", Payload: []byte(`{"model":"muse-wonder-1.0","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`)}
			if tc.native {
				opts.SourceFormat = sdktranslator.FormatOpenAIResponse
				req.Payload = []byte(`{"model":"muse-wonder-1.0","input":"hi"}`)
			}
			var output strings.Builder
			if tc.stream {
				result, err := exec.ExecuteStream(t.Context(), auth, req, opts)
				if err != nil {
					t.Fatal(err)
				}
				var streamErr error
				for chunk := range result.Chunks {
					output.Write(chunk.Payload)
					if chunk.Err != nil {
						streamErr = chunk.Err
					}
				}
				if tc.truncated {
					truncated, ok := streamErr.(cliproxyexecutor.StreamTruncatedError)
					if !ok || !truncated.IsStreamTruncated() {
						t.Fatalf("want stream truncation, got %v", streamErr)
					}
				} else if streamErr != nil {
					t.Fatal(streamErr)
				}
			} else {
				resp, err := exec.Execute(t.Context(), auth, req, opts)
				if err != nil {
					t.Fatal(err)
				}
				output.Write(resp.Payload)
			}
			if strings.Count(output.String(), tc.want) != 1 {
				t.Fatalf("expected %q once in %q", tc.want, output.String())
			}
			select {
			case record := <-capture.records:
				if tc.truncated {
					if !record.Failed || record.Fail.StatusCode != http.StatusBadGateway || record.Fail.Code != usage.FailureStreamTruncatedCode {
						t.Fatalf("expected truncation failure, got %+v", record.Fail)
					}
				} else if record.Failed || record.Detail.InputTokens != 10 || record.Detail.OutputTokens != 5 {
					t.Fatalf("failed = %t, usage = %+v", record.Failed, record.Detail)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for usage record")
			}
		})
	}
}

func TestMetaFailedDoneIsNotCompleted(t *testing.T) {
	for _, status := range []string{"failed", "cancelled", "canceled"} {
		event := []byte(`{"type":"response.done","response":{"status":"` + status + `","error":{"code":503}}}`)
		err := metaStreamEventError(event)
		if refusal, ok := err.(statusErr); !ok || refusal.StatusCode() != http.StatusServiceUnavailable {
			t.Fatalf("expected HTTP 503 on %s, got %v", status, err)
		}
	}
}
