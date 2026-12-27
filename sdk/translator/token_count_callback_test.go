package translator

import (
	"context"
	"testing"
	"time"
)

func TestTranslateTokenCount_CallbackCanMutateRegistry(t *testing.T) {
	const (
		client   Format = "client"
		upstream Format = "upstream"
	)

	t.Run("unregister self", func(t *testing.T) {
		r := NewRegistry()
		r.Register(client, upstream, nil, ResponseTransform{
			TokenCount: func(context.Context, int64) []byte {
				r.Unregister(client, upstream)
				return []byte("converted")
			},
		})

		done := make(chan []byte, 1)
		go func() {
			done <- r.TranslateTokenCount(context.Background(), upstream, client, 42, []byte("original"))
		}()

		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()

		select {
		case got := <-done:
			if string(got) != "converted" {
				t.Fatalf("in-flight TranslateTokenCount = %q, want %q", got, "converted")
			}
		case <-timer.C:
			t.Fatal("TranslateTokenCount blocked when callback called Unregister")
		}

		if r.HasTokenCountTransformer(upstream, client) {
			t.Fatal("token count transformer remained registered after Unregister")
		}
		if got := r.TranslateTokenCount(context.Background(), upstream, client, 42, []byte("original")); string(got) != "original" {
			t.Fatalf("subsequent TranslateTokenCount = %q, want %q", got, "original")
		}
	})

	t.Run("register replacement", func(t *testing.T) {
		r := NewRegistry()
		r.Register(client, upstream, nil, ResponseTransform{
			TokenCount: func(context.Context, int64) []byte {
				r.Register(client, upstream, nil, ResponseTransform{
					TokenCount: func(context.Context, int64) []byte {
						return []byte("replacement")
					},
				})
				return []byte("converted")
			},
		})

		done := make(chan []byte, 1)
		go func() {
			done <- r.TranslateTokenCount(context.Background(), upstream, client, 42, []byte("original"))
		}()

		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()

		select {
		case got := <-done:
			if string(got) != "converted" {
				t.Fatalf("in-flight TranslateTokenCount = %q, want %q", got, "converted")
			}
		case <-timer.C:
			t.Fatal("TranslateTokenCount blocked when callback called Register")
		}

		if got := r.TranslateTokenCount(context.Background(), upstream, client, 42, []byte("original")); string(got) != "replacement" {
			t.Fatalf("subsequent TranslateTokenCount = %q, want %q", got, "replacement")
		}
	})

	t.Run("does not hold lock while callback runs", func(t *testing.T) {
		r := NewRegistry()
		entered := make(chan struct{})
		unregistered := make(chan struct{})
		r.Register(client, upstream, nil, ResponseTransform{
			TokenCount: func(context.Context, int64) []byte {
				close(entered)
				<-unregistered
				return []byte("converted")
			},
		})

		done := make(chan []byte, 1)
		go func() {
			done <- r.TranslateTokenCount(context.Background(), upstream, client, 42, []byte("original"))
		}()

		<-entered

		mutateDone := make(chan struct{})
		go func() {
			r.Unregister(client, upstream)
			close(mutateDone)
		}()

		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()

		select {
		case <-mutateDone:
			close(unregistered)
		case <-timer.C:
			close(unregistered)
			t.Fatal("concurrent Unregister blocked while TokenCount callback was running")
		}

		if got := <-done; string(got) != "converted" {
			t.Fatalf("in-flight TranslateTokenCount = %q, want %q", got, "converted")
		}
		if got := r.TranslateTokenCount(context.Background(), upstream, client, 42, []byte("original")); string(got) != "original" {
			t.Fatalf("subsequent TranslateTokenCount = %q, want %q", got, "original")
		}
	})
}
