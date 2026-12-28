package quotahistory

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	coreauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
)

func TestHistorySinceConcurrentPollAndWrites(t *testing.T) {
	up := &fakeUpstream{}
	r := newTestRecorder(t, up)
	const start = int64(1731600000000)
	var round atomic.Int64
	r.now = func() time.Time { return time.UnixMilli(start + round.Load()) }
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	r.deps.Do = func(ctx context.Context, a *coreauth.Auth, method, url string, headers map[string]string) (int, []byte, error) {
		once.Do(func() {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
		})
		return up.do(ctx, a, method, url, headers)
	}
	if err := r.Apply(enabledSettings(t)); err != nil {
		t.Fatal(err)
	}
	const rounds = 12
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range rounds {
			round.Store(int64(i))
			if n, done, err := r.Refresh(ctx, time.Second*5); err != nil || !done || n != 3 {
				t.Errorf("poll %d: %d samples, done=%v, err=%v", i, n, done, err)
				return
			}
		}
	})
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("poll never started")
	}
	// A second caller joins the blocked poll without starting a new round.
	if n, done, err := r.Refresh(ctx, 0); n != 0 || done || err != nil {
		t.Errorf("joined poll = %d, %v, %v", n, done, err)
	}
	wg.Go(func() {
		<-release
		for i := range rounds {
			if err := r.store.put(record{Sample: Sample{T: start + int64(i), AuthIndex: "manual"}}); err != nil {
				t.Error(err)
				return
			}
		}
	})
	for range 4 {
		wg.Go(func() {
			<-release
			for range rounds {
				h, err := r.HistorySince(start, start, start+rounds)
				if err != nil || h.Window == nil || h.Window.Samples != len(h.Samples) {
					t.Errorf("inconsistent snapshot: %d samples, digest=%+v, err=%v", len(h.Samples), h.Window, err)
					return
				}
			}
		})
	}
	close(release)
	wg.Wait()
	h, err := r.History(start, start+rounds)
	if err != nil || len(h.Samples) != 4*rounds {
		t.Fatalf("final sample count = %d, err=%v", len(h.Samples), err)
	}
	for _, sample := range h.Samples {
		if (sample.AuthIndex == "claude-broken") != (sample.Error == "HTTP 401") {
			t.Fatal("poll failure attributed to the wrong login")
		}
	}
}
