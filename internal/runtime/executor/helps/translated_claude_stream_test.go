package helps

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	cliproxyexecutor "github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
)

// The conductor may still be handing the error event to the client when the client hangs up.
func TestStopTranslatedClaudeStreamDeliversFailureAfterClientLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		want := errors.New("upstream failure")
		retained := want
		out := make(chan cliproxyexecutor.StreamChunk)
		go func() {
			defer close(out)
			StopTranslatedClaudeStream(ctx, &retained, nil, nil, out)
		}()
		synctest.Wait() // The failure is waiting for the conductor.
		cancel()
		synctest.Wait() // The client has left, and the conductor has not come back yet.
		if chunk := <-out; !errors.Is(chunk.Err, want) {
			t.Fatalf("failure = %v, want %v", chunk.Err, want)
		}
	})
}
