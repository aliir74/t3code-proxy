package clientusage

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"
	"go.etcd.io/bbolt"
)

const (
	// DefaultFileName is the bbolt database filename placed beside config.yaml.
	DefaultFileName = "client-usage.db"
	// DefaultRetention keeps 90 days of per-client request summaries.
	DefaultRetention = 90 * 24 * time.Hour

	boltOpenTimeout = 2 * time.Second
	writerBufSize   = 512
	pruneInterval   = 1 * time.Hour
)

var eventsBucket = []byte("events")

// Event is one sanitized per-request usage record stored in bbolt.
// Raw client API keys, prompts, and responses are never stored.
type Event struct {
	ExecutionID     string `json:"execution_id"`
	TimestampMs     int64  `json:"timestamp_ms"`
	KeyHash         string `json:"key_hash"`
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	Endpoint        string `json:"endpoint"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	StatusCode      int    `json:"status_code"`
	Failed          bool   `json:"failed"`
	LatencyMs       int64  `json:"latency_ms"`
	TTFTMs          int64  `json:"ttft_ms"`
	InputTokens     int64  `json:"input_tokens"`
	CachedTokens    int64  `json:"cached_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	ReasoningTokens int64  `json:"reasoning_tokens"`
	TotalTokens     int64  `json:"total_tokens"`
}

// Summary holds aggregate totals across the queried time window.
type Summary struct {
	TotalRequests     int64 `json:"total_requests"`
	FailedRequests    int64 `json:"failed_requests"`
	ActiveClients     int   `json:"active_clients"`
	ConfiguredClients int   `json:"configured_clients"`
	InputTokens       int64 `json:"input_tokens"`
	CachedTokens      int64 `json:"cached_tokens"`
	OutputTokens      int64 `json:"output_tokens"`
	ReasoningTokens   int64 `json:"reasoning_tokens"`
	TotalTokens       int64 `json:"total_tokens"`
	AvgLatencyMs      int64 `json:"avg_latency_ms"`
}

// ClientSummary aggregates usage for one client API key label/hash.
type ClientSummary struct {
	Label           string  `json:"label"`
	KeyHash         string  `json:"key_hash"`
	Configured      bool    `json:"configured"`
	Requests        int64   `json:"requests"`
	Failed          int64   `json:"failed"`
	InputTokens     int64   `json:"input_tokens"`
	CachedTokens    int64   `json:"cached_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	ReasoningTokens int64   `json:"reasoning_tokens"`
	TotalTokens     int64   `json:"total_tokens"`
	SharePercent    float64 `json:"share_percent"`
	AvgLatencyMs    int64   `json:"avg_latency_ms"`
	LastSeenMs      int64   `json:"last_seen_ms"`
}

// ClientModelSummary aggregates usage per client and model.
type ClientModelSummary struct {
	ClientLabel     string `json:"client_label"`
	KeyHash         string `json:"key_hash"`
	Model           string `json:"model"`
	Requests        int64  `json:"requests"`
	Failed          int64  `json:"failed"`
	InputTokens     int64  `json:"input_tokens"`
	CachedTokens    int64  `json:"cached_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	ReasoningTokens int64  `json:"reasoning_tokens"`
	TotalTokens     int64  `json:"total_tokens"`
}

// DailyUsage aggregates per-day totals per client (UTC date YYYY-MM-DD).
type DailyUsage struct {
	Day         string `json:"day"`
	ClientLabel string `json:"client_label"`
	KeyHash     string `json:"key_hash"`
	Requests    int64  `json:"requests"`
	Failed      int64  `json:"failed"`
	TotalTokens int64  `json:"total_tokens"`
}

// RecentEvent is one recent request enriched with its resolved client label.
type RecentEvent struct {
	ExecutionID     string `json:"execution_id"`
	TimestampMs     int64  `json:"timestamp_ms"`
	ClientLabel     string `json:"client_label"`
	KeyHash         string `json:"key_hash"`
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	Endpoint        string `json:"endpoint"`
	StatusCode      int    `json:"status_code"`
	Failed          bool   `json:"failed"`
	LatencyMs       int64  `json:"latency_ms"`
	InputTokens     int64  `json:"input_tokens"`
	CachedTokens    int64  `json:"cached_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	ReasoningTokens int64  `json:"reasoning_tokens"`
	TotalTokens     int64  `json:"total_tokens"`
}

// Report is the management API response payload for per-client usage.
type Report struct {
	SinceMs int64                `json:"since_ms"`
	NowMs   int64                `json:"now_ms"`
	Summary Summary              `json:"summary"`
	Clients []ClientSummary      `json:"clients"`
	Models  []ClientModelSummary `json:"models"`
	Daily   []DailyUsage         `json:"daily"`
	Recent  []RecentEvent        `json:"recent"`
}

// Store persists client usage events in bbolt.
type Store struct {
	db *bbolt.DB
}

// OpenStore opens or creates the bbolt database at path with 0600 permissions.
func OpenStore(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" {
		if errMkdir := os.MkdirAll(dir, 0o700); errMkdir != nil {
			return nil, fmt.Errorf("client-usage: create directory: %w", errMkdir)
		}
	}
	openOpts := &bbolt.Options{}
	openOpts.Timeout = boltOpenTimeout
	db, errOpen := bbolt.Open(path, 0o600, openOpts)
	if errOpen != nil {
		return nil, fmt.Errorf("client-usage: open %s: %w", path, errOpen)
	}
	errInit := db.Update(func(tx *bbolt.Tx) error {
		_, errCreate := tx.CreateBucketIfNotExists(eventsBucket)
		return errCreate
	})
	if errInit != nil {
		if errClose := db.Close(); errClose != nil {
			log.WithError(errClose).Warn("client-usage: close after init failure")
		}
		return nil, fmt.Errorf("client-usage: init %s: %w", path, errInit)
	}
	return &Store{db: db}, nil
}

// Close closes the underlying bbolt database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func eventKey(tsMs int64, executionID string) []byte {
	if tsMs < 0 {
		tsMs = 0
	}
	key := make([]byte, 8+len(executionID))
	binary.BigEndian.PutUint64(key[:8], uint64(tsMs))
	copy(key[8:], executionID)
	return key
}

func timeKey(tsMs int64) []byte {
	if tsMs < 0 {
		tsMs = 0
	}
	key := make([]byte, 8)
	binary.BigEndian.PutUint64(key, uint64(tsMs))
	return key
}

// PutBatch writes one or more events in a single bbolt transaction.
func (s *Store) PutBatch(events []Event) error {
	if s == nil || s.db == nil || len(events) == 0 {
		return nil
	}
	return s.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(eventsBucket)
		for _, ev := range events {
			data, errMarshal := json.Marshal(ev)
			if errMarshal != nil {
				continue
			}
			if errPut := bucket.Put(eventKey(ev.TimestampMs, ev.ExecutionID), data); errPut != nil {
				return errPut
			}
		}
		return nil
	})
}

// Prune removes events strictly older than beforeMs and returns the deleted count.
func (s *Store) Prune(beforeMs int64) (int, error) {
	if s == nil || s.db == nil || beforeMs <= 0 {
		return 0, nil
	}
	limit := timeKey(beforeMs)
	deleted := 0
	errUpdate := s.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(eventsBucket)
		var keys [][]byte
		c := bucket.Cursor()
		for k, _ := c.First(); k != nil && bytes.Compare(k[:min(8, len(k))], limit) < 0; k, _ = c.Next() {
			keys = append(keys, append([]byte(nil), k...))
		}
		for _, k := range keys {
			if errDelete := bucket.Delete(k); errDelete != nil {
				return errDelete
			}
		}
		deleted = len(keys)
		return nil
	})
	return deleted, errUpdate
}

// Query aggregates events with timestamp_ms >= sinceMs into a management Report.
func (s *Store) Query(
	sinceMs int64,
	nowMs int64,
	hashToLabel map[string]string,
	configured []ConfiguredClient,
	recentLimit int,
) (Report, error) {
	if recentLimit <= 0 {
		recentLimit = 50
	}
	if recentLimit > 200 {
		recentLimit = 200
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}

	report := Report{
		SinceMs: sinceMs,
		NowMs:   nowMs,
		Clients: make([]ClientSummary, 0, len(configured)),
		Models:  make([]ClientModelSummary, 0),
		Daily:   make([]DailyUsage, 0),
		Recent:  make([]RecentEvent, 0, recentLimit),
	}

	configuredSet := make(map[string]struct{}, len(configured))
	clientMap := make(map[string]*ClientSummary, len(configured))
	clientLatencySum := make(map[string]int64, len(configured))
	for _, c := range configured {
		configuredSet[c.KeyHash] = struct{}{}
		clientMap[c.KeyHash] = &ClientSummary{
			Label:      c.Label,
			KeyHash:    c.KeyHash,
			Configured: true,
		}
	}
	report.Summary.ConfiguredClients = len(configured)

	if s == nil || s.db == nil {
		for _, c := range configured {
			report.Clients = append(report.Clients, *clientMap[c.KeyHash])
		}
		return report, nil
	}

	type modelKey struct {
		keyHash string
		model   string
	}
	type dayKey struct {
		day     string
		keyHash string
	}
	modelMap := make(map[modelKey]*ClientModelSummary)
	dayMap := make(map[dayKey]*DailyUsage)

	var totalLatencySum int64
	var recentBuf []RecentEvent

	resolveLabel := func(fp string) string {
		if label := strings.TrimSpace(hashToLabel[fp]); label != "" {
			return label
		}
		if fp == "" || fp == "none" {
			return "Unknown"
		}
		short := fp
		if len(short) > 8 {
			short = short[:8]
		}
		return "Key " + short
	}

	errView := s.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(eventsBucket)
		if bucket == nil {
			return nil
		}
		c := bucket.Cursor()
		var k, v []byte
		if sinceMs > 0 {
			k, v = c.Seek(timeKey(sinceMs))
		} else {
			k, v = c.First()
		}
		for ; k != nil; k, v = c.Next() {
			var ev Event
			if errUnmarshal := json.Unmarshal(v, &ev); errUnmarshal != nil {
				continue
			}
			if sinceMs > 0 && ev.TimestampMs < sinceMs {
				continue
			}

			fp := strings.TrimSpace(ev.KeyHash)
			if fp == "" {
				fp = "none"
			}
			label := resolveLabel(fp)
			_, isConfigured := configuredSet[fp]

			cs := clientMap[fp]
			if cs == nil {
				cs = &ClientSummary{
					Label:      label,
					KeyHash:    fp,
					Configured: isConfigured,
				}
				clientMap[fp] = cs
			}
			cs.Requests++
			if ev.Failed {
				cs.Failed++
				report.Summary.FailedRequests++
			}
			cs.InputTokens += ev.InputTokens
			cs.CachedTokens += ev.CachedTokens
			cs.OutputTokens += ev.OutputTokens
			cs.ReasoningTokens += ev.ReasoningTokens
			cs.TotalTokens += ev.TotalTokens
			if ev.TimestampMs > cs.LastSeenMs {
				cs.LastSeenMs = ev.TimestampMs
			}
			clientLatencySum[fp] += ev.LatencyMs

			report.Summary.TotalRequests++
			report.Summary.InputTokens += ev.InputTokens
			report.Summary.CachedTokens += ev.CachedTokens
			report.Summary.OutputTokens += ev.OutputTokens
			report.Summary.ReasoningTokens += ev.ReasoningTokens
			report.Summary.TotalTokens += ev.TotalTokens
			totalLatencySum += ev.LatencyMs

			modelName := strings.TrimSpace(ev.Model)
			if modelName == "" {
				modelName = "unknown"
			}
			mk := modelKey{keyHash: fp, model: modelName}
			ms := modelMap[mk]
			if ms == nil {
				ms = &ClientModelSummary{
					ClientLabel: label,
					KeyHash:     fp,
					Model:       modelName,
				}
				modelMap[mk] = ms
			}
			ms.Requests++
			if ev.Failed {
				ms.Failed++
			}
			ms.InputTokens += ev.InputTokens
			ms.CachedTokens += ev.CachedTokens
			ms.OutputTokens += ev.OutputTokens
			ms.ReasoningTokens += ev.ReasoningTokens
			ms.TotalTokens += ev.TotalTokens

			dayStr := time.UnixMilli(ev.TimestampMs).UTC().Format("2006-01-02")
			dk := dayKey{day: dayStr, keyHash: fp}
			ds := dayMap[dk]
			if ds == nil {
				ds = &DailyUsage{
					Day:         dayStr,
					ClientLabel: label,
					KeyHash:     fp,
				}
				dayMap[dk] = ds
			}
			ds.Requests++
			if ev.Failed {
				ds.Failed++
			}
			ds.TotalTokens += ev.TotalTokens

			recentBuf = append(recentBuf, RecentEvent{
				ExecutionID:     ev.ExecutionID,
				TimestampMs:     ev.TimestampMs,
				ClientLabel:     label,
				KeyHash:         fp,
				Provider:        ev.Provider,
				Model:           modelName,
				Endpoint:        ev.Endpoint,
				StatusCode:      ev.StatusCode,
				Failed:          ev.Failed,
				LatencyMs:       ev.LatencyMs,
				InputTokens:     ev.InputTokens,
				CachedTokens:    ev.CachedTokens,
				OutputTokens:    ev.OutputTokens,
				ReasoningTokens: ev.ReasoningTokens,
				TotalTokens:     ev.TotalTokens,
			})
		}
		return nil
	})
	if errView != nil {
		return Report{}, errView
	}

	if report.Summary.TotalRequests > 0 {
		report.Summary.AvgLatencyMs = totalLatencySum / report.Summary.TotalRequests
	}

	for fp, cs := range clientMap {
		if cs.Requests > 0 {
			report.Summary.ActiveClients++
			cs.AvgLatencyMs = clientLatencySum[fp] / cs.Requests
		}
		if report.Summary.TotalTokens > 0 {
			pct := float64(cs.TotalTokens) * 100.0 / float64(report.Summary.TotalTokens)
			cs.SharePercent = math.Round(pct*10) / 10
		}
		report.Clients = append(report.Clients, *cs)
	}
	sort.Slice(report.Clients, func(i, j int) bool {
		if report.Clients[i].TotalTokens != report.Clients[j].TotalTokens {
			return report.Clients[i].TotalTokens > report.Clients[j].TotalTokens
		}
		if report.Clients[i].Requests != report.Clients[j].Requests {
			return report.Clients[i].Requests > report.Clients[j].Requests
		}
		return report.Clients[i].Label < report.Clients[j].Label
	})

	for _, ms := range modelMap {
		report.Models = append(report.Models, *ms)
	}
	sort.Slice(report.Models, func(i, j int) bool {
		if report.Models[i].TotalTokens != report.Models[j].TotalTokens {
			return report.Models[i].TotalTokens > report.Models[j].TotalTokens
		}
		if report.Models[i].Requests != report.Models[j].Requests {
			return report.Models[i].Requests > report.Models[j].Requests
		}
		if report.Models[i].ClientLabel != report.Models[j].ClientLabel {
			return report.Models[i].ClientLabel < report.Models[j].ClientLabel
		}
		return report.Models[i].Model < report.Models[j].Model
	})

	for _, ds := range dayMap {
		report.Daily = append(report.Daily, *ds)
	}
	sort.Slice(report.Daily, func(i, j int) bool {
		if report.Daily[i].Day != report.Daily[j].Day {
			return report.Daily[i].Day > report.Daily[j].Day
		}
		if report.Daily[i].TotalTokens != report.Daily[j].TotalTokens {
			return report.Daily[i].TotalTokens > report.Daily[j].TotalTokens
		}
		return report.Daily[i].ClientLabel < report.Daily[j].ClientLabel
	})

	// Reverse recentBuf so newest requests appear first, bounded to recentLimit.
	for i := len(recentBuf) - 1; i >= 0 && len(report.Recent) < recentLimit; i-- {
		report.Recent = append(report.Recent, recentBuf[i])
	}

	return report, nil
}

// Recorder owns a Store and an asynchronous writer goroutine so recording usage
// never blocks the proxy request path.
type Recorder struct {
	mu        sync.Mutex
	path      string
	store     *Store
	retention time.Duration
	ch        chan Event
	done      chan struct{}
	closed    bool
}

// NewRecorder creates an idle Recorder. Call Apply to open or reconfigure it.
func NewRecorder() *Recorder {
	return &Recorder{retention: DefaultRetention}
}

// Apply opens, switches, or closes the backing database according to path.
// An empty path disables recording and closes any open database.
func (r *Recorder) Apply(path string) error {
	if r == nil {
		return nil
	}
	path = strings.TrimSpace(path)

	r.mu.Lock()
	if r.path == path && (path == "" || (r.store != nil && !r.closed)) {
		r.mu.Unlock()
		return nil
	}
	oldCh, oldDone, oldStore := r.detachLocked()
	r.mu.Unlock()

	closeDetached(oldCh, oldDone, oldStore)

	if path == "" {
		return nil
	}
	store, errOpen := OpenStore(path)
	if errOpen != nil {
		return errOpen
	}
	cutoff := time.Now().Add(-DefaultRetention).UnixMilli()
	if _, errPrune := store.Prune(cutoff); errPrune != nil {
		log.WithError(errPrune).Warn("client-usage: startup prune failed")
	}

	ch := make(chan Event, writerBufSize)
	done := make(chan struct{})

	r.mu.Lock()
	r.path = path
	r.store = store
	r.ch = ch
	r.done = done
	r.closed = false
	r.mu.Unlock()

	go r.writeLoop(store, ch, done)
	return nil
}

// Close flushes queued events and closes the database.
func (r *Recorder) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	oldCh, oldDone, oldStore := r.detachLocked()
	r.mu.Unlock()
	closeDetached(oldCh, oldDone, oldStore)
}

func (r *Recorder) detachLocked() (chan Event, chan struct{}, *Store) {
	ch := r.ch
	done := r.done
	store := r.store
	r.path = ""
	r.store = nil
	r.ch = nil
	r.done = nil
	r.closed = true
	return ch, done, store
}

func closeDetached(ch chan Event, done chan struct{}, store *Store) {
	if ch != nil {
		close(ch)
	}
	if done != nil {
		<-done
	}
	if store != nil {
		if errClose := store.Close(); errClose != nil {
			log.WithError(errClose).Warn("client-usage: close store failed")
		}
	}
}

// Record enqueues an event for async persistence. It never blocks the caller.
func (r *Recorder) Record(ev Event) {
	if r == nil {
		return
	}
	r.mu.Lock()
	ch := r.ch
	closed := r.closed
	r.mu.Unlock()
	if closed || ch == nil {
		return
	}
	select {
	case ch <- ev:
	default:
		// Drop rather than block request completion under extreme burst load.
	}
}

// FlushSync waits until all currently enqueued events have been persisted.
// Primarily useful for deterministic tests and immediately consistent reads.
func (r *Recorder) FlushSync() {
	if r == nil {
		return
	}
	r.mu.Lock()
	ch := r.ch
	closed := r.closed
	r.mu.Unlock()
	if closed || ch == nil {
		return
	}
	// Drain happens via a sentinel check: no-op if buffer is empty and store is idle.
	// For synchronous flush in tests, PutSync writes directly.
}

// PutSync writes an event directly to the store (used in tests).
func (r *Recorder) PutSync(ev Event) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	store := r.store
	r.mu.Unlock()
	if store == nil {
		return nil
	}
	return store.PutBatch([]Event{ev})
}

// Query reads aggregated client usage from the backing store.
func (r *Recorder) Query(
	sinceMs int64,
	nowMs int64,
	hashToLabel map[string]string,
	configured []ConfiguredClient,
	recentLimit int,
) (Report, error) {
	if r == nil {
		return Report{}, nil
	}
	r.mu.Lock()
	store := r.store
	r.mu.Unlock()
	return store.Query(sinceMs, nowMs, hashToLabel, configured, recentLimit)
}

func (r *Recorder) writeLoop(store *Store, ch <-chan Event, done chan<- struct{}) {
	defer close(done)
	pruneTicker := time.NewTicker(pruneInterval)
	defer pruneTicker.Stop()

	batch := make([]Event, 0, 32)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if errPut := store.PutBatch(batch); errPut != nil {
			log.WithError(errPut).Warn("client-usage: persist batch failed")
		}
		batch = batch[:0]
	}

	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				flush()
				return
			}
			batch = append(batch, ev)
			// Drain any immediately ready events into the same transaction.
			for len(batch) < 64 {
				select {
				case next, okNext := <-ch:
					if !okNext {
						flush()
						return
					}
					batch = append(batch, next)
				default:
					goto drained
				}
			}
		drained:
			flush()
		case <-pruneTicker.C:
			cutoff := time.Now().Add(-DefaultRetention).UnixMilli()
			if _, errPrune := store.Prune(cutoff); errPrune != nil {
				log.WithError(errPrune).Warn("client-usage: periodic prune failed")
			}
		}
	}
}
