package auth

import (
	"context"
	"net/http"
	"testing"
	"time"

	cliproxyexecutor "github.com/rune-oai/t3code-proxy/sdk/cliproxy/executor"
)

type lateFailureError struct {
	status     int
	accountCap bool
}

func (e lateFailureError) Error() string            { return "late failure" }
func (e lateFailureError) StatusCode() int          { return e.status }
func (e lateFailureError) IsCredentialScoped() bool { return e.accountCap }

// A client often hangs up on an error event, before the executor reports the failure behind it.
func TestCanceledStreamRecordsLateFailure(t *testing.T) {
	const model = "late-model"
	for name, tc := range map[string]struct {
		undelivered bool // a chunk is waiting for the client when it leaves
		err         error
		want        bool
	}{
		"between chunks, provider failure":    {err: lateFailureError{status: http.StatusBadGateway}, want: true},
		"between chunks, account limit":       {err: lateFailureError{status: http.StatusTooManyRequests, accountCap: true}, want: true},
		"undelivered chunk, account limit":    {undelivered: true, err: lateFailureError{status: http.StatusTooManyRequests, accountCap: true}, want: true},
		"undelivered chunk, provider failure": {undelivered: true, err: lateFailureError{status: http.StatusBadGateway}},
		"between chunks, own cancellation":    {err: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			manager := NewManager(nil, nil, nil)
			auth, errRegister := manager.Register(context.Background(), &Auth{ID: "late-auth", Provider: "late", Status: StatusActive})
			if errRegister != nil {
				t.Fatal(errRegister)
			}
			remaining := make(chan cliproxyexecutor.StreamChunk)
			result := manager.wrapStreamResult(ctx, auth, "late", model, model, nil, nil, remaining, OAuthModelAliasResult{}, false, cliproxyexecutor.Options{}, 1)

			remaining <- cliproxyexecutor.StreamChunk{Payload: []byte("data: {}\n\n")}
			<-result.Chunks
			if tc.undelivered {
				remaining <- cliproxyexecutor.StreamChunk{Payload: []byte("data: {}\n\n")}
			}
			cancel()
			streamCloses := func() {
				select {
				case _, open := <-result.Chunks:
					if open {
						t.Fatal("the stream delivered a chunk after the cancellation")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("the client's stream did not close")
				}
			}
			if !tc.undelivered {
				// It must not wait for the failure. Reading here would deliver a waiting chunk.
				streamCloses()
			}

			remaining <- cliproxyexecutor.StreamChunk{Err: tc.err}
			// The reader takes this chunk only once it is done with the failure.
			remaining <- cliproxyexecutor.StreamChunk{}
			close(remaining)
			streamCloses()

			current, _ := manager.GetByID(auth.ID)
			got := current.LastError != nil || (current.ModelStates[model] != nil && current.ModelStates[model].LastError != nil)
			if got != tc.want {
				t.Fatalf("failure recorded = %v, want %v", got, tc.want)
			}
		})
	}
}
