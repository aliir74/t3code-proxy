package auth

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
)

func TestConcurrentStreamsFailOverAndRecover(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			const count = 12
			m := NewManager(nil, nil, nil)
			m.SetRetryConfig(1, 0, 2)
			ids := registerOverloadAuths(t, m, 2)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			// Hold every first attempt until all requests have selected the same
			// account. Then let their failures and fallback streams interleave.
			var first, second atomic.Int32
			allStarted := make(chan struct{})
			var recovered atomic.Bool
			m.RegisterExecutor(&customStreamMockExecutor{
				identifier: "codex",
				streamFn: func(ctx context.Context, auth *Auth, req executor.Request, _ executor.Options) (*executor.StreamResult, error) {
					if auth.ID == ids[0] && !recovered.Load() {
						if first.Add(1) == count {
							close(allStarted)
						}
						select {
						case <-allStarted:
						case <-ctx.Done():
							return nil, ctx.Err()
						}
						return nil, &Error{HTTPStatus: status, Message: http.StatusText(status)}
					}
					if auth.ID == ids[1] {
						second.Add(1)
					}
					chunks := make(chan executor.StreamChunk, 2)
					chunks <- executor.StreamChunk{Payload: []byte(auth.ID + ":" + string(req.Payload))}
					chunks <- executor.StreamChunk{Payload: []byte(`data: {"type":"response.completed"}`)}
					close(chunks)
					return &executor.StreamResult{Chunks: chunks}, nil
				},
			})
			stream := func(i int, want string) {
				payload := fmt.Sprintf("request-%d", i)
				result, err := m.ExecuteStream(ctx, []string{"codex"}, executor.Request{Model: "gpt-5.6-terra", Payload: []byte(payload)}, executor.Options{})
				if err != nil {
					t.Errorf("stream %d: %v", i, err)
					return
				}
				var got []string
				for chunk := range result.Chunks {
					if chunk.Err != nil {
						t.Errorf("stream %d: %v", i, chunk.Err)
					}
					got = append(got, string(chunk.Payload))
				}
				if len(got) != 2 || got[0] != want+":"+payload || got[1] != `data: {"type":"response.completed"}` {
					t.Errorf("stream %d delivered wrong chunks: %v", i, got)
				}
			}
			var wg sync.WaitGroup
			for i := range count {
				wg.Go(func() { stream(i, ids[1]) })
			}
			wg.Wait()
			if first.Load() != count || second.Load() != count {
				t.Fatalf("attempts = %d primary, %d backup", first.Load(), second.Load())
			}
			recovered.Store(true)
			stream(count, ids[1])
			if _, _, err := m.ResetQuota(ctx, ids[0]); err != nil {
				t.Fatal(err)
			}
			stream(count+1, ids[0])
		})
	}
}
