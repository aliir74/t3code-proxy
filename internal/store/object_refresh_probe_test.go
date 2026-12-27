package store

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rune-oai/t3code-proxy/internal/auth/codex"
)

func TestRefreshProbeRecoversFromTransientOutage(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 || strings.Contains(r.URL.Path, strings.Repeat("b", 64)) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if n == 3 {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	store, errNew := NewObjectTokenStore(ObjectStoreConfig{Endpoint: strings.TrimPrefix(server.URL, "http://"), Bucket: "test-bucket", AccessKey: "synthetic", SecretKey: "synthetic", Region: "us-east-1", PathStyle: true, LocalRoot: t.TempDir()})
	if errNew != nil {
		t.Fatal(errNew)
	}
	ctx := context.Background()
	if claimed, errClaim := store.RefreshClaim(ctx, strings.Repeat("a", 64)); !codex.IsRefreshPreSendError(errClaim) || claimed {
		t.Fatalf("failed capability probe should allow a retry, got claimed=%v error=%v", claimed, errClaim)
	}
	claimed, errClaim := store.RefreshClaim(ctx, strings.Repeat("a", 64))
	if errClaim != nil || !claimed {
		t.Fatalf("healthy backend cannot recover on the same authorization: claimed=%v error=%v HTTP calls=%d", claimed, errClaim, calls.Load())
	}
	// After a successful probe, an error on a real claim is ambiguous.
	if claimed, errClaim = store.RefreshClaim(ctx, strings.Repeat("b", 64)); errClaim == nil || codex.IsRefreshPreSendError(errClaim) || claimed {
		t.Fatalf("ambiguous claim must not allow a retry, got claimed=%v error=%v", claimed, errClaim)
	}
}

func TestRefreshClaimUnavailableBeforeSend(t *testing.T) {
	for _, store := range []*ObjectTokenStore{nil, {}} {
		if claimed, errClaim := store.RefreshClaim(t.Context(), "unused"); claimed || !codex.IsRefreshPreSendError(errClaim) {
			t.Fatalf("unavailable journal should allow a retry, got claimed=%v error=%v", claimed, errClaim)
		}
	}
}
