package quotahistory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rune-oai/t3code-proxy/internal/config"
	coreauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
)

type fakeUpstream struct {
	mu       sync.Mutex
	requests []string
	headers  []map[string]string
}

func (f *fakeUpstream) do(_ context.Context, auth *coreauth.Auth, method, url string, header map[string]string) (int, []byte, error) {
	f.mu.Lock()
	f.requests = append(f.requests, auth.Index+" "+method+" "+url)
	f.headers = append(f.headers, header)
	f.mu.Unlock()
	switch {
	case auth.Index == "claude-broken":
		return 401, []byte(`{"error":{"message":"token expired"}}`), nil
	case url == ClaudeUsageURL:
		return 200, []byte(claudeUsageFixture), nil
	case url == ClaudeProfileURL:
		return 200, []byte(`{"organization":{"rate_limit_tier":"default_claude_max_20x"}}`), nil
	case url == CodexUsageURL:
		return 200, []byte(`{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":10,"limit_window_seconds":18000,"reset_at":1731610000},"secondary_window":{"used_percent":50,"limit_window_seconds":604800,"reset_at":1731900000}}}`), nil
	}
	return 0, nil, errors.New("unexpected url")
}

func testAuths() []*coreauth.Auth {
	return []*coreauth.Auth{
		{ID: "c1", Index: "claude-ok", Provider: "claude", Metadata: map[string]any{"email": "a@example.com", "access_token": "secret-a"}},
		{ID: "c2", Index: "claude-broken", Provider: "Claude", Metadata: map[string]any{"email": "b@example.com", "access_token": "secret-b"}},
		{ID: "x1", Index: "codex-ok", Provider: "codex", Label: "codex label", Metadata: map[string]any{"access_token": "secret-c", "account_id": "acct-1"}},
		{ID: "x2", Index: "codex-off", Provider: "codex", Disabled: true, Metadata: map[string]any{"email": "off@example.com", "access_token": "secret-d"}},
		{ID: "k1", Index: "claude-key", Provider: "claude", Attributes: map[string]string{"api_key": "sk-ant"}},
		{ID: "g1", Index: "gemini", Provider: "gemini", Metadata: map[string]any{"access_token": "g"}},
	}
}

func newTestRecorder(t *testing.T, up *fakeUpstream) *Recorder {
	t.Helper()
	r := NewRecorder(Deps{ListAuths: testAuths, Do: up.do})
	r.manualGap = 0
	r.scheduledGap = 0
	r.startupDelay = time.Hour
	t.Cleanup(r.Close)
	return r
}

func enabledSettings(t *testing.T) Settings {
	return Settings{Enabled: true, Interval: DefaultInterval, Retention: DefaultRetention, Path: filepath.Join(t.TempDir(), "qh.db")}
}

func TestRecorderDisabled(t *testing.T) {
	up := &fakeUpstream{}
	r := newTestRecorder(t, up)
	if errApply := r.Apply(Settings{Interval: DefaultInterval, Retention: DefaultRetention}); errApply != nil {
		t.Fatal(errApply)
	}
	if _, _, errRefresh := r.Refresh(context.Background(), time.Second); !errors.Is(errRefresh, ErrDisabled) {
		t.Fatalf("Refresh error = %v, want ErrDisabled", errRefresh)
	}
	history, errHistory := r.History(0, 0)
	if errHistory != nil {
		t.Fatal(errHistory)
	}
	raw, _ := json.Marshal(history)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	if decoded["enabled"] != false || fmt.Sprint(decoded["accounts"]) != "[]" || fmt.Sprint(decoded["samples"]) != "[]" {
		t.Fatalf("disabled history = %s", raw)
	}
	if len(up.requests) != 0 {
		t.Fatalf("disabled recorder made requests: %v", up.requests)
	}
}

func TestRecorderRefreshAndHistory(t *testing.T) {
	up := &fakeUpstream{}
	r := newTestRecorder(t, up)
	now := time.UnixMilli(1731600000000)
	r.now = func() time.Time { return now }
	if errApply := r.Apply(enabledSettings(t)); errApply != nil {
		t.Fatal(errApply)
	}

	n, done, errRefresh := r.Refresh(context.Background(), 10*time.Second)
	if errRefresh != nil || !done || n != 3 {
		t.Fatalf("Refresh = %d, %v, %v; want 3 samples done", n, done, errRefresh)
	}
	for _, header := range up.headers {
		if header["Authorization"] != "Bearer $TOKEN$" {
			t.Fatalf("token placeholder not passed to Doer: %v", header)
		}
	}
	joined := strings.Join(up.requests, "\n")
	if strings.Contains(joined, "codex-off") || strings.Contains(joined, "claude-key") || strings.Contains(joined, "gemini") {
		t.Fatalf("polled ineligible auths:\n%s", joined)
	}

	history, errHistory := r.History(0, 0)
	if errHistory != nil {
		t.Fatal(errHistory)
	}
	raw, errMarshal := json.Marshal(history)
	if errMarshal != nil {
		t.Fatal(errMarshal)
	}
	var decoded struct {
		Enabled         bool             `json:"enabled"`
		IntervalSeconds int64            `json:"interval_seconds"`
		Now             int64            `json:"now"`
		Accounts        []map[string]any `json:"accounts"`
		Samples         []map[string]any `json:"samples"`
	}
	if errUnmarshal := json.Unmarshal(raw, &decoded); errUnmarshal != nil {
		t.Fatal(errUnmarshal)
	}
	if !decoded.Enabled || decoded.IntervalSeconds != 600 || decoded.Now != now.UnixMilli() {
		t.Fatalf("header fields wrong: %s", raw)
	}
	if len(decoded.Accounts) != 4 {
		t.Fatalf("accounts = %v", decoded.Accounts)
	}
	byIndex := map[string]map[string]any{}
	for _, account := range decoded.Accounts {
		for _, key := range []string{"auth_index", "provider", "label", "plan", "disabled"} {
			if _, ok := account[key]; !ok {
				t.Fatalf("account missing %q: %v", key, account)
			}
		}
		byIndex[account["auth_index"].(string)] = account
	}
	if a := byIndex["claude-ok"]; a["label"] != "a@example.com" || a["plan"] != "max_20x" || a["provider"] != "claude" {
		t.Fatalf("claude account = %v", a)
	}
	if a := byIndex["codex-ok"]; a["label"] != "codex label" || a["plan"] != "pro" {
		t.Fatalf("codex account = %v", a)
	}
	if a := byIndex["codex-off"]; a["disabled"] != true {
		t.Fatalf("disabled account = %v", a)
	}

	if len(decoded.Samples) != 3 {
		t.Fatalf("samples = %s", raw)
	}
	samples := map[string]map[string]any{}
	for _, s := range decoded.Samples {
		for _, key := range []string{"t", "auth_index", "windows", "error"} {
			if _, ok := s[key]; !ok {
				t.Fatalf("sample missing %q: %v", key, s)
			}
		}
		if _, leaked := s["plan"]; leaked {
			t.Fatalf("internal plan field leaked: %v", s)
		}
		samples[s["auth_index"].(string)] = s
	}
	broken := samples["claude-broken"]
	if broken["error"] != "HTTP 401" || fmt.Sprint(broken["windows"]) != "map[]" {
		t.Fatalf("error sample = %v", broken)
	}
	windows := samples["claude-ok"]["windows"].(map[string]any)
	fable := windows[WindowSevenDayFable].(map[string]any)
	if fable["used_percent"] != 55.0 || fable["period_hours"] != 168.0 {
		t.Fatalf("fable window = %v", fable)
	}
	if opus := windows[WindowSevenDayOpus].(map[string]any); opus["resets_at"] != nil {
		t.Fatalf("opus resets_at should be null: %v", opus)
	}
	codex := samples["codex-ok"]["windows"].(map[string]any)
	if five := codex[WindowFiveHour].(map[string]any); five["resets_at"] != 1731610000000.0 || five["period_hours"] != 5.0 {
		t.Fatalf("codex five_hour = %v", five)
	}

	// The Claude profile is fetched once per TTL, not on every poll.
	if _, _, errRefresh = r.Refresh(context.Background(), 10*time.Second); errRefresh != nil {
		t.Fatal(errRefresh)
	}
	profiles := strings.Count(strings.Join(up.requests, "\n"), ClaudeProfileURL)
	if profiles != 1 {
		t.Fatalf("profile fetched %d times", profiles)
	}

	// Time range filters samples.
	future, errFuture := r.History(now.UnixMilli()+1, now.UnixMilli()+2)
	if errFuture != nil || len(future.Samples) != 0 || len(future.Accounts) != 4 {
		t.Fatalf("future range = %+v, %v", future, errFuture)
	}

	// Disabling via Apply stops the recorder.
	if errApply := r.Apply(Settings{Interval: DefaultInterval, Retention: DefaultRetention}); errApply != nil {
		t.Fatal(errApply)
	}
	if r.Enabled() {
		t.Fatal("recorder still enabled")
	}
	if _, _, errRefresh = r.Refresh(context.Background(), time.Second); !errors.Is(errRefresh, ErrDisabled) {
		t.Fatalf("Refresh after disable = %v", errRefresh)
	}
}

func TestRecorderReloadReusesDatabase(t *testing.T) {
	up := &fakeUpstream{}
	r := newTestRecorder(t, up)
	s := enabledSettings(t)
	if errApply := r.Apply(s); errApply != nil {
		t.Fatal(errApply)
	}
	if _, _, errRefresh := r.Refresh(context.Background(), 10*time.Second); errRefresh != nil {
		t.Fatal(errRefresh)
	}
	// Same settings: no-op. Changed interval: restart on the same file.
	if errApply := r.Apply(s); errApply != nil {
		t.Fatal(errApply)
	}
	s.Interval = 2 * DefaultInterval
	if errApply := r.Apply(s); errApply != nil {
		t.Fatal(errApply)
	}
	history, errHistory := r.History(0, 0)
	if errHistory != nil {
		t.Fatal(errHistory)
	}
	if len(history.Samples) != 3 || history.IntervalSeconds != 1200 {
		t.Fatalf("after reload: %d samples, interval %d", len(history.Samples), history.IntervalSeconds)
	}
}

func TestDownsample(t *testing.T) {
	var samples []Sample
	for i := 0; i < 5000; i++ {
		samples = append(samples, Sample{T: int64(i), AuthIndex: "busy"})
		if i%100 == 0 {
			samples = append(samples, Sample{T: int64(i), AuthIndex: "quiet"})
		}
	}
	out := downsample(samples, 2000)
	counts := map[string]int{}
	var lastBusy int64 = -1
	for i, s := range out {
		counts[s.AuthIndex]++
		if i > 0 && s.T < out[i-1].T {
			t.Fatal("order not preserved")
		}
		if s.AuthIndex == "busy" {
			lastBusy = s.T
		}
	}
	if counts["busy"] > 2000 || counts["busy"] < 1000 || counts["quiet"] != 50 || lastBusy != 4999 {
		t.Fatalf("counts = %v, last busy = %d", counts, lastBusy)
	}
}

func TestSettingsFromConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	cfg := &config.Config{AuthDir: filepath.Join(dir, "auths")}
	cfg.QuotaHistory = config.QuotaHistoryConfig{Enabled: true}

	s, errSettings := SettingsFromConfig(cfg, cfgPath)
	if errSettings != nil {
		t.Fatal(errSettings)
	}
	if !s.Enabled || s.Interval != DefaultInterval || s.Retention != DefaultRetention || s.Path != filepath.Join(dir, DefaultFileName) {
		t.Fatalf("defaults = %+v", s)
	}

	cfg.QuotaHistory = config.QuotaHistoryConfig{Enabled: true, Interval: "1m", Retention: "7d", Path: "data/qh.db"}
	s, errSettings = SettingsFromConfig(cfg, cfgPath)
	if errSettings != nil {
		t.Fatal(errSettings)
	}
	if s.Interval != MinInterval || s.Retention != 7*24*time.Hour || s.Path != filepath.Join(dir, "data", "qh.db") {
		t.Fatalf("custom = %+v", s)
	}

	cfg.QuotaHistory = config.QuotaHistoryConfig{Enabled: true, Interval: "bogus", Retention: "2h"}
	s, _ = SettingsFromConfig(cfg, cfgPath)
	if s.Interval != DefaultInterval || s.Retention != MinRetention {
		t.Fatalf("fallbacks = %+v", s)
	}

	cfg.QuotaHistory = config.QuotaHistoryConfig{Enabled: true, Path: filepath.Join(dir, "auths", "qh.db")}
	if _, errSettings = SettingsFromConfig(cfg, cfgPath); errSettings == nil {
		t.Fatal("path inside auth-dir must be rejected")
	}
	cfg.QuotaHistory = config.QuotaHistoryConfig{Enabled: true, Path: filepath.Join(dir, "auths-sibling", "qh.db")}
	if _, errSettings = SettingsFromConfig(cfg, cfgPath); errSettings != nil {
		t.Fatalf("sibling dir rejected: %v", errSettings)
	}
}
func TestClaudeQuotaStopsOnlyAfterAccessExpires(t *testing.T) {
	up := &fakeUpstream{}
	r := newTestRecorder(t, up)
	auth := testAuths()[0]
	auth.RequiresSignIn = true
	auth.Metadata["expired"] = r.now().Add(time.Hour).Format(time.RFC3339)
	if got := r.sample(t.Context(), auth); got.Error != "" || len(got.Windows) == 0 {
		t.Fatalf("working access token should remain usable: %q", got.Error)
	}
	n := len(up.requests)
	auth.Metadata["expired"] = r.now().Add(-time.Hour).Format(time.RFC3339)
	if got := r.sample(t.Context(), auth); got.Error != "sign in required" || len(up.requests) != n {
		t.Fatalf("terminal grant: error=%q, upstream requests=%d", got.Error, len(up.requests)-n)
	}
}

func TestDownsamplePreservesRefillReadings(t *testing.T) {
	// The default two weeks of ten-minute readings already exceed the cap.
	const count = 14 * 24 * 6
	var samples []Sample
	for i := 0; i < count; i++ {
		used := 82.0
		deadline := int64(1005)
		switch {
		case i >= 1005:
			// A scheduled rollover with no visible increase in remaining quota.
			used, deadline = 12, 2013
		case i >= 101:
			used = 3
		}
		s := Sample{T: int64(i), AuthIndex: "a", Windows: map[string]Window{
			WindowSevenDay: {UsedPercent: used, ResetsAt: ptr(deadline), PeriodHours: 168},
		}}
		if i == 100 {
			s.Error, s.Windows = "request failed", nil
		}
		samples = append(samples, s)
	}
	out := downsample(samples, MaxSamplesPerAccount)
	if len(out) > MaxSamplesPerAccount {
		t.Fatalf("returned %d samples", len(out))
	}
	kept := map[int64]bool{}
	for _, s := range out {
		kept[s.T] = true
	}
	for _, want := range []int64{0, 99, 101, 1004, 1005, count - 1} {
		if !kept[want] {
			t.Errorf("dropped reading %d", want)
		}
	}
}

func TestDownsampleFrequentRefillsStayBounded(t *testing.T) {
	var samples []Sample
	for i := 0; i < 100; i++ {
		samples = append(samples, Sample{T: int64(i), AuthIndex: "a", Windows: map[string]Window{
			WindowFiveHour: {UsedPercent: float64(i % 2 * 90)},
		}})
	}
	for limit := 2; limit <= 100; limit++ {
		out := downsample(samples, limit)
		if len(out) > limit || out[0].T != 0 || out[len(out)-1].T != 99 {
			t.Errorf("limit %d: kept %d samples from %d to %d", limit, len(out), out[0].T, out[len(out)-1].T)
		}
	}
}

func TestRecorderUnusableCounters(t *testing.T) {
	for _, tc := range []struct {
		provider, body string
		partial        bool
	}{
		{"codex", `{"rate_limit":{"primary_window":{"limit_window_seconds":"bad","used_percent":0}}}`, false},
		{"codex", `{"rate_limit":{"primary_window":{"used_percent":-1}}}`, false},
		{"codex", `{"rate_limit":{"primary_window":{"used_percent":"invalid"},"secondary_window":{"used_percent":42}}}`, true},
		{"claude", `{"five_hour":{"utilization":-2},"seven_day":{"utilization":42}}`, true},
		{"claude", `{"error":{"message":"provider detail"}}`, false},
	} {
		auth := &coreauth.Auth{ID: "test-counter", Index: "test-counter", Provider: tc.provider}
		t.Cleanup(func() { coreauth.ForgetQuotaWindows(auth.ID) })
		r := NewRecorder(Deps{Do: func(_ context.Context, _ *coreauth.Auth, _, url string, _ map[string]string) (int, []byte, error) {
			if url == ClaudeProfileURL {
				return 404, nil, nil
			}
			return 200, []byte(tc.body), nil
		}})
		got := r.sample(context.Background(), auth)
		if tc.partial {
			if got.Error != "" || len(got.Windows) != 1 || got.Windows[WindowSevenDay].UsedPercent != 42 {
				t.Errorf("%s: partial reading = %+v", tc.provider, got)
			}
		} else if got.Error != errEmptyPayload.Error() || len(got.Windows) != 0 {
			t.Errorf("%s: invalid reading = %+v", tc.provider, got)
		}
	}
}

func TestDownsampleSimultaneousResetsAcrossPartialPolls(t *testing.T) {
	samples := make([]Sample, 20)
	for i := range samples {
		samples[i] = Sample{T: int64(i), AuthIndex: "a"}
	}
	reset := int64(8)
	samples[7].Windows = map[string]Window{"a": {ResetsAt: &reset}, "b": {ResetsAt: &reset}}
	samples[8].Error = "request failed"
	samples[9].Windows = map[string]Window{"b": {}}
	samples[11].Windows = map[string]Window{"a": {}}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				got := downsample(samples, 5)
				if len(got) != 5 || got[1].T != 7 || got[2].T != 9 {
					t.Error("expected the closest reset pair within the reserved budget")
					return
				}
				if both := downsample(samples, 6); len(both) != 6 || both[4].T != 11 {
					t.Error("shared pre-reset reading should leave room for both pairs")
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestHistoryClockSkewAndPrivateDiagnostics(t *testing.T) {
	r := newTestRecorder(t, &fakeUpstream{})
	now := time.UnixMilli(1731600000000)
	r.now = func() time.Time { return now }
	if err := r.Apply(enabledSettings(t)); err != nil {
		t.Fatal(err)
	}
	r.deps.Do = func(context.Context, *coreauth.Auth, string, string, map[string]string) (int, []byte, error) {
		return 0, nil, errors.New("transport detail fixture-private")
	}
	if got := r.sample(t.Context(), testAuths()[2]); got.Error != "request failed" {
		t.Fatal("raw transport details reached the recorder")
	}
	for offset, message := range []string{"transport detail fixture-private", "HTTP 403 FIXTURE_PRIVATE", ""} {
		if err := r.store.put(record{Sample: Sample{T: now.UnixMilli() + int64(offset) - 1, AuthIndex: "a", Error: message}}); err != nil {
			t.Fatal(err)
		}
	}
	start := now.UnixMilli() - 1
	h, err := r.HistorySince(start, start, start+1000)
	if err != nil || len(h.Samples) != 2 || h.Window == nil || h.Window.Samples != 2 || h.Samples[0].Error != "request failed" || h.Samples[1].Error != "HTTP 403" {
		t.Fatal("history and digest must stop at the hub clock and omit private details")
	}
	empty, errEmpty := r.HistorySince(start+2, start+2, start+1000)
	if errEmpty != nil || empty.Samples == nil || len(empty.Samples) != 0 || empty.Window == nil || empty.Window.Samples != 0 {
		t.Fatal("future range must have an empty sample list and digest")
	}
}
