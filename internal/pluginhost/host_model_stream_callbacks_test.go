package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/rune-oai/t3code-proxy/internal/interfaces"
	"github.com/rune-oai/t3code-proxy/sdk/api/handlers"
	"github.com/rune-oai/t3code-proxy/sdk/pluginabi"
	"github.com/rune-oai/t3code-proxy/sdk/pluginapi"
)

func TestHostModelExecuteStreamDetachesFromCallbackParentCancel(t *testing.T) {
	host := New()
	ctxSeen := make(chan context.Context, 1)
	host.SetModelExecutor(&fakeHostModelExecutor{
		executeModelStream: func(ctx context.Context, req handlers.ModelExecutionRequest) (handlers.ModelExecutionStream, *interfaces.ErrorMessage) {
			ctxSeen <- ctx
			return handlers.ModelExecutionStream{
				StatusCode: http.StatusOK,
				Chunks:     make(chan handlers.ModelExecutionChunk),
			}, nil
		},
	})
	parentCtx, cancelParent := context.WithCancel(context.Background())
	callbackID, closeCallback := host.openCallbackContext(parentCtx)
	defer closeCallback()

	rawReq, errMarshal := json.Marshal(rpcHostModelExecutionRequest{
		HostModelExecutionRequest: pluginapi.HostModelExecutionRequest{
			EntryProtocol: "openai",
			ExitProtocol:  "openai",
			Model:         "model-1",
			Stream:        true,
			Body:          []byte(`{"stream":true}`),
		},
		HostCallbackID: callbackID,
	})
	if errMarshal != nil {
		t.Fatalf("marshal request: %v", errMarshal)
	}
	rawResp, errCall := host.callFromPlugin(context.Background(), pluginabi.MethodHostModelExecuteStream, rawReq)
	if errCall != nil {
		t.Fatalf("callFromPlugin() error = %v", errCall)
	}
	resp, errDecode := decodeRPCEnvelope[pluginapi.HostModelStreamResponse](rawResp)
	if errDecode != nil {
		t.Fatalf("decode response: %v", errDecode)
	}
	if resp.StreamID == "" {
		t.Fatalf("stream id is empty: %#v", resp)
	}

	var streamCtx context.Context
	select {
	case streamCtx = <-ctxSeen:
	case <-time.After(time.Second):
		t.Fatal("model executor was not called")
	}
	cancelParent()
	select {
	case <-streamCtx.Done():
		t.Fatal("stream context was canceled by callback parent context")
	default:
	}

	closeCallback()
	select {
	case <-streamCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("stream context was not canceled after callback scope closed")
	}
}

func bootstrapRequest(t *testing.T, callbackID, model string) []byte {
	t.Helper()
	doc := ojson.NewDocString(`{"entry_protocol":"openai","exit_protocol":"openai","stream":true}`)
	if err := doc.Set("host_callback_id", callbackID); err != nil {
		t.Fatal(err)
	}
	if err := doc.Set("model", model); err != nil {
		t.Fatal(err)
	}
	return doc.Bytes()
}

func hostModelInflightCountForTest(t *testing.T, host *Host) int {
	t.Helper()
	host.modelStreams.mu.Lock()
	defer host.modelStreams.mu.Unlock()
	return len(host.modelStreams.inflight)
}

func TestHostModelExecuteStreamCancelsBootstrapOnCallbackParentCancel(t *testing.T) {
	host := New()
	started := make(chan struct{})
	canceled := make(chan error, 1)
	release := make(chan struct{})
	host.SetModelExecutor(&fakeHostModelExecutor{
		executeModelStream: func(ctx context.Context, req handlers.ModelExecutionRequest) (handlers.ModelExecutionStream, *interfaces.ErrorMessage) {
			close(started)
			select {
			case <-ctx.Done():
				canceled <- ctx.Err()
				return handlers.ModelExecutionStream{}, &interfaces.ErrorMessage{
					StatusCode: http.StatusRequestTimeout,
					Error:      ctx.Err(),
				}
			case <-release:
				return handlers.ModelExecutionStream{
					StatusCode: http.StatusOK,
					Chunks:     make(chan handlers.ModelExecutionChunk),
				}, nil
			}
		},
	})
	parentCtx, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()
	callbackID, closeCallback := host.openCallbackContext(parentCtx)
	defer closeCallback()

	rawReq := bootstrapRequest(t, callbackID, "model-1")

	callDone := make(chan error, 1)
	go func() {
		_, errCall := host.callFromPlugin(context.Background(), pluginabi.MethodHostModelExecuteStream, rawReq)
		callDone <- errCall
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("model executor was not called")
	}

	cancelParent()

	select {
	case errCtx := <-canceled:
		if !errors.Is(errCtx, context.Canceled) {
			t.Fatalf("bootstrap context err = %v, want context.Canceled", errCtx)
		}
	case <-time.After(250 * time.Millisecond):
		close(release)
		<-callDone
		t.Fatal("stream context was not canceled during bootstrap after callback parent cancel")
	}

	select {
	case errCall := <-callDone:
		if errCall == nil {
			t.Fatal("expected callFromPlugin to fail after bootstrap cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("callFromPlugin did not return after bootstrap cancellation")
	}

	if got := hostModelInflightCountForTest(t, host); got != 0 {
		t.Fatalf("remaining inflight model streams = %d, want 0", got)
	}
	if got := hostModelStreamCountForTest(t, host); got != 0 {
		t.Fatalf("remaining model streams = %d, want 0", got)
	}
}

func TestHostModelExecuteStreamRejectsStreamReturnedAfterBootstrapParentCancel(t *testing.T) {
	host := New()
	parentCtx, cancelParent := context.WithCancel(context.Background())
	callbackID, closeCallback := host.openCallbackContext(parentCtx)
	defer closeCallback()

	var streamCtx context.Context
	host.SetModelExecutor(&fakeHostModelExecutor{
		executeModelStream: func(ctx context.Context, req handlers.ModelExecutionRequest) (handlers.ModelExecutionStream, *interfaces.ErrorMessage) {
			streamCtx = ctx
			cancelParent()
			return handlers.ModelExecutionStream{
				StatusCode: http.StatusOK,
				Chunks:     make(chan handlers.ModelExecutionChunk, 1),
			}, nil
		},
	})

	rawReq := bootstrapRequest(t, callbackID, "model-1")

	rawResp, errCall := host.callFromPlugin(context.Background(), pluginabi.MethodHostModelExecuteStream, rawReq)
	if !errors.Is(errCall, context.Canceled) {
		t.Fatalf("callFromPlugin() error = %v, want context.Canceled (resp=%s)", errCall, string(rawResp))
	}
	if len(rawResp) != 0 {
		t.Fatalf("expected empty response on bootstrap cancel, got %s", string(rawResp))
	}
	if streamCtx == nil || !errors.Is(streamCtx.Err(), context.Canceled) {
		t.Fatalf("streamCtx = %v, want canceled context", streamCtx)
	}
	if got := hostModelInflightCountForTest(t, host); got != 0 {
		t.Fatalf("remaining inflight model streams = %d, want 0", got)
	}
	if got := hostModelStreamCountForTest(t, host); got != 0 {
		t.Fatalf("remaining model streams = %d, want 0", got)
	}

}

func TestHostModelExecuteStreamCancelsBootstrapOnCallbackScopeClose(t *testing.T) {
	host := New()
	started := make(chan struct{})
	canceled := make(chan error, 1)
	release := make(chan struct{})
	host.SetModelExecutor(&fakeHostModelExecutor{
		executeModelStream: func(ctx context.Context, req handlers.ModelExecutionRequest) (handlers.ModelExecutionStream, *interfaces.ErrorMessage) {
			close(started)
			select {
			case <-ctx.Done():
				canceled <- ctx.Err()
				return handlers.ModelExecutionStream{}, &interfaces.ErrorMessage{
					StatusCode: http.StatusRequestTimeout,
					Error:      ctx.Err(),
				}
			case <-release:
				return handlers.ModelExecutionStream{
					StatusCode: http.StatusOK,
					Chunks:     make(chan handlers.ModelExecutionChunk),
				}, nil
			}
		},
	})
	callbackID, closeCallback := host.openCallbackContext(context.Background())

	rawReq := bootstrapRequest(t, callbackID, "model-1")

	callDone := make(chan error, 1)
	go func() {
		_, errCall := host.callFromPlugin(context.Background(), pluginabi.MethodHostModelExecuteStream, rawReq)
		callDone <- errCall
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("model executor was not called")
	}

	closeCallback()

	select {
	case errCtx := <-canceled:
		if !errors.Is(errCtx, context.Canceled) {
			t.Fatalf("bootstrap context err = %v, want context.Canceled", errCtx)
		}
	case <-time.After(250 * time.Millisecond):
		close(release)
		<-callDone
		t.Fatal("stream context was not canceled during bootstrap after callback scope close")
	}

	select {
	case errCall := <-callDone:
		if errCall == nil {
			t.Fatal("expected callFromPlugin to fail after callback scope close during bootstrap")
		}
	case <-time.After(time.Second):
		t.Fatal("callFromPlugin did not return after callback scope close during bootstrap")
	}

	if got := hostModelInflightCountForTest(t, host); got != 0 {
		t.Fatalf("remaining inflight model streams = %d, want 0", got)
	}
	if got := hostModelStreamCountForTest(t, host); got != 0 {
		t.Fatalf("remaining model streams = %d, want 0", got)
	}
}

func TestHostModelExecuteStreamFailsFastOnExpiredCallbackDeadline(t *testing.T) {
	host := New()
	called := false
	host.SetModelExecutor(&fakeHostModelExecutor{
		executeModelStream: func(ctx context.Context, req handlers.ModelExecutionRequest) (handlers.ModelExecutionStream, *interfaces.ErrorMessage) {
			called = true
			return handlers.ModelExecutionStream{
				StatusCode: http.StatusOK,
				Chunks:     make(chan handlers.ModelExecutionChunk),
			}, nil
		},
	})
	parentCtx, cancelParent := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelParent()
	callbackID, closeCallback := host.openCallbackContext(parentCtx)
	defer closeCallback()

	rawReq := bootstrapRequest(t, callbackID, "model-1")

	_, errCall := host.callFromPlugin(context.Background(), pluginabi.MethodHostModelExecuteStream, rawReq)
	if !errors.Is(errCall, context.DeadlineExceeded) {
		t.Fatalf("callFromPlugin() error = %v, want context.DeadlineExceeded", errCall)
	}
	if called {
		t.Fatal("ExecuteModelStream should not be invoked for an already-expired callback context")
	}
	if got := hostModelInflightCountForTest(t, host); got != 0 {
		t.Fatalf("remaining inflight model streams = %d, want 0", got)
	}
	if got := hostModelStreamCountForTest(t, host); got != 0 {
		t.Fatalf("remaining model streams = %d, want 0", got)
	}
}

func TestHostModelExecuteStreamBootstrapCancelIsolatesOtherStreams(t *testing.T) {
	host := New()
	streamAChunks := make(chan handlers.ModelExecutionChunk, 1)
	streamACtxSeen := make(chan context.Context, 1)
	streamBStarted := make(chan struct{})
	streamBCanceled := make(chan struct{})
	streamBRelease := make(chan struct{})

	host.SetModelExecutor(&fakeHostModelExecutor{
		executeModelStream: func(ctx context.Context, req handlers.ModelExecutionRequest) (handlers.ModelExecutionStream, *interfaces.ErrorMessage) {
			if req.Model == "model-a" {
				streamACtxSeen <- ctx
				return handlers.ModelExecutionStream{
					StatusCode: http.StatusOK,
					Chunks:     streamAChunks,
				}, nil
			}
			close(streamBStarted)
			select {
			case <-ctx.Done():
				close(streamBCanceled)
				return handlers.ModelExecutionStream{}, &interfaces.ErrorMessage{
					StatusCode: http.StatusRequestTimeout,
					Error:      ctx.Err(),
				}
			case <-streamBRelease:
				return handlers.ModelExecutionStream{
					StatusCode: http.StatusOK,
					Chunks:     make(chan handlers.ModelExecutionChunk),
				}, nil
			}
		},
	})

	parentA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	callbackA, closeCallbackA := host.openCallbackContext(parentA)
	defer closeCallbackA()

	rawReqA := bootstrapRequest(t, callbackA, "model-a")
	rawRespA, errCallA := host.callFromPlugin(context.Background(), pluginabi.MethodHostModelExecuteStream, rawReqA)
	if errCallA != nil {
		t.Fatalf("callFromPlugin(A) error = %v", errCallA)
	}
	respA, errDecodeA := decodeRPCEnvelope[pluginapi.HostModelStreamResponse](rawRespA)
	if errDecodeA != nil || respA.StreamID == "" {
		t.Fatalf("decode response A = %#v, err = %v", respA, errDecodeA)
	}
	streamACtx := <-streamACtxSeen

	parentB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	callbackB, closeCallbackB := host.openCallbackContext(parentB)
	defer closeCallbackB()

	rawReqB := bootstrapRequest(t, callbackB, "model-b")

	callBDone := make(chan error, 1)
	go func() {
		_, errCallB := host.callFromPlugin(context.Background(), pluginabi.MethodHostModelExecuteStream, rawReqB)
		callBDone <- errCallB
	}()

	select {
	case <-streamBStarted:
	case <-time.After(time.Second):
		t.Fatal("model executor for stream B was not called")
	}

	cancelB()
	select {
	case <-streamBCanceled:
	case <-time.After(250 * time.Millisecond):
		close(streamBRelease)
		<-callBDone
		t.Fatal("stream B was not canceled during bootstrap")
	}
	if errCallB := <-callBDone; errCallB == nil {
		t.Fatal("expected stream B callFromPlugin to fail")
	}

	select {
	case <-streamACtx.Done():
		t.Fatal("unrelated stream A context was canceled when stream B bootstrap was canceled")
	default:
	}

	streamAChunks <- handlers.ModelExecutionChunk{Payload: []byte("data: ok\n\n")}
	readDoc := ojson.NewDocString(`{}`)
	if err := readDoc.Set("stream_id", respA.StreamID); err != nil {
		t.Fatal(err)
	}
	rawReadReq := readDoc.Bytes()
	rawReadResp, errRead := host.callFromPlugin(context.Background(), pluginabi.MethodHostModelStreamRead, rawReadReq)
	if errRead != nil {
		t.Fatalf("read stream A error = %v", errRead)
	}
	readResp, errDecodeRead := decodeRPCEnvelope[pluginapi.HostModelStreamReadResponse](rawReadResp)
	if errDecodeRead != nil {
		t.Fatalf("decode stream A read response: %v", errDecodeRead)
	}
	if string(readResp.Payload) != "data: ok\n\n" || readResp.Done {
		t.Fatalf("stream A read = %#v, want payload and done=false", readResp)
	}

	closeCallbackA()
	select {
	case <-streamACtx.Done():
	case <-time.After(time.Second):
		t.Fatal("stream A context was not canceled after closing callback scope A")
	}
	if got := hostModelInflightCountForTest(t, host); got != 0 {
		t.Fatalf("remaining inflight model streams = %d, want 0", got)
	}
	if got := hostModelStreamCountForTest(t, host); got != 0 {
		t.Fatalf("remaining model streams = %d, want 0", got)
	}
}
