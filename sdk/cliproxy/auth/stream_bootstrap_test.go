package auth

import (
	"context"
	"errors"
	"testing"

	cliproxyexecutor "github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
)

func TestBootstrapOnlyBuffersFirstPayload(t *testing.T) {
	chunks := make(chan cliproxyexecutor.StreamChunk, 1025)
	for i := range 1024 {
		chunks <- cliproxyexecutor.StreamChunk{Incomplete: i == 0}
	}
	chunks <- cliproxyexecutor.StreamChunk{Payload: []byte("hello")}
	close(chunks)
	buffered, closed, err := readStreamBootstrap(t.Context(), chunks)
	if err != nil || closed || len(buffered) != 1 || !buffered[0].Incomplete || string(buffered[0].Payload) != "hello" {
		t.Fatalf("bootstrap returned %d chunks, closed=%v err=%v, want one incomplete payload", len(buffered), closed, err)
	}
}

func TestBootstrapEmptyChunksFailOver(t *testing.T) {
	m := NewManager(nil, nil, nil)
	m.SetRetryConfig(1, 0, 2)
	ids := registerOverloadAuths(t, m, 2)
	m.RegisterExecutor(&customStreamMockExecutor{
		identifier: "codex",
		streamFn: func(_ context.Context, auth *Auth, _ cliproxyexecutor.Request, _ cliproxyexecutor.Options) (*cliproxyexecutor.StreamResult, error) {
			if auth.ID == ids[1] {
				return successStreamResult(), nil
			}
			chunks := make(chan cliproxyexecutor.StreamChunk, 1)
			chunks <- cliproxyexecutor.StreamChunk{}
			close(chunks)
			return &cliproxyexecutor.StreamResult{Chunks: chunks}, nil
		},
	})
	result, err := m.ExecuteStream(t.Context(), []string{"codex"}, cliproxyexecutor.Request{Model: "gpt-5.6-terra"}, cliproxyexecutor.Options{Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	payloads := 0
	for chunk := range result.Chunks {
		if chunk.Err != nil {
			t.Fatal(chunk.Err)
		}
		if len(chunk.Payload) > 0 {
			payloads++
		}
	}
	if payloads != 2 {
		t.Fatalf("received %d payloads, want both from second account", payloads)
	}
}

func TestBootstrapCanceledBeforeEOFDoesNotPenalizeAccount(t *testing.T) {
	m := NewManager(nil, nil, nil)
	ids := registerOverloadAuths(t, m, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m.RegisterExecutor(&customStreamMockExecutor{
		identifier: "codex",
		streamFn: func(context.Context, *Auth, cliproxyexecutor.Request, cliproxyexecutor.Options) (*cliproxyexecutor.StreamResult, error) {
			chunks := make(chan cliproxyexecutor.StreamChunk)
			cancel()
			close(chunks)
			return &cliproxyexecutor.StreamResult{Chunks: chunks}, nil
		},
	})
	_, err := m.ExecuteStream(ctx, []string{"codex"}, cliproxyexecutor.Request{Model: "gpt-5.6-terra"}, cliproxyexecutor.Options{Stream: true})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error=%v, want cancellation", err)
	}
	account, _ := m.GetByID(ids[0])
	if account.Failed != 0 || account.Unavailable || account.LastError != nil {
		t.Errorf("canceled request penalized account: failures=%d unavailable=%v err=%v", account.Failed, account.Unavailable, account.LastError)
	}
}
