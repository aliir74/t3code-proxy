package clientusage

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	coreusage "github.com/rune-oai/t3code-proxy/sdk/cliproxy/usage"
)

func TestLoadKeyLabelsV8AndLegacy(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "t3code.yaml")
	yamlText := `config-version: 8
management:
  secret-key: "admin-secret-do-not-parse"
access:
  api-keys:
    - "key-home-secret" # Home
    - "key-work-secret" # Work
    - "key-maryam-secret" # Maryam
    - "key-unlabeled-secret"
routing:
  strategy: "soonest-reset-first"
`
	if errWrite := os.WriteFile(cfgPath, []byte(yamlText), 0o600); errWrite != nil {
		t.Fatal(errWrite)
	}

	keys := []string{"key-home-secret", "key-work-secret", "key-maryam-secret", "key-unlabeled-secret"}
	labels, configured := LoadKeyLabels(cfgPath, keys)
	if len(configured) != 4 {
		t.Fatalf("configured len = %d, want 4", len(configured))
	}
	if labels[KeyHash("key-home-secret")] != "Home" {
		t.Fatalf("home label = %q, want Home", labels[KeyHash("key-home-secret")])
	}
	if labels[KeyHash("key-maryam-secret")] != "Maryam" {
		t.Fatalf("maryam label = %q, want Maryam", labels[KeyHash("key-maryam-secret")])
	}
	if labels[KeyHash("key-unlabeled-secret")] != "Key 4" {
		t.Fatalf("unlabeled label = %q, want Key 4", labels[KeyHash("key-unlabeled-secret")])
	}
	if _, exists := labels[KeyHash("admin-secret-do-not-parse")]; exists {
		t.Fatal("management secret was mistakenly parsed as a client key")
	}
}

func TestStoreRecordQueryPruneAndNoRawKeyLeak(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, DefaultFileName)

	rec := NewRecorder()
	if errApply := rec.Apply(dbPath); errApply != nil {
		t.Fatal(errApply)
	}
	t.Cleanup(rec.Close)

	now := time.Date(2026, 12, 29, 22, 0, 0, 0, time.UTC)
	homeRaw := "secret-home-api-key-1234567890"
	maryamRaw := "secret-maryam-api-key-1234567890"
	officeRaw := "secret-office-api-key-1234567890"

	events := []Event{
		{
			ExecutionID:     "e1",
			TimestampMs:     now.Add(-2 * time.Hour).UnixMilli(),
			KeyHash:         KeyHash(homeRaw),
			Provider:        "codex",
			Model:           "gpt-6.3-astra",
			Endpoint:        "/v1/responses",
			StatusCode:      200,
			LatencyMs:       1200,
			InputTokens:     1000,
			CachedTokens:    400,
			OutputTokens:    200,
			ReasoningTokens: 50,
			TotalTokens:     1250,
		},
		{
			ExecutionID:     "e2",
			TimestampMs:     now.Add(-1 * time.Hour).UnixMilli(),
			KeyHash:         KeyHash(maryamRaw),
			Provider:        "codex",
			Model:           "gpt-6.3-astra",
			Endpoint:        "/v1/responses",
			StatusCode:      200,
			LatencyMs:       800,
			InputTokens:     300,
			CachedTokens:    100,
			OutputTokens:    100,
			ReasoningTokens: 25,
			TotalTokens:     425,
		},
		{
			ExecutionID: "e3",
			TimestampMs: now.Add(-10 * 24 * time.Hour).UnixMilli(),
			KeyHash:     KeyHash(maryamRaw),
			Provider:    "codex",
			Model:       "gpt-6.2-sol",
			Endpoint:    "/v1/responses",
			StatusCode:  429,
			Failed:      true,
			LatencyMs:   500,
			InputTokens: 100,
			TotalTokens: 100,
		},
	}
	for _, ev := range events {
		if errPut := rec.PutSync(ev); errPut != nil {
			t.Fatal(errPut)
		}
	}

	hashToLabel := map[string]string{
		KeyHash(homeRaw):   "Home",
		KeyHash(maryamRaw): "Maryam",
		KeyHash(officeRaw): "Office",
	}
	configured := []ConfiguredClient{
		{Label: "Home", KeyHash: KeyHash(homeRaw)},
		{Label: "Maryam", KeyHash: KeyHash(maryamRaw)},
		{Label: "Office", KeyHash: KeyHash(officeRaw)},
	}

	// 7-day query should include e1 + e2, exclude e3, and still list Office as configured with 0 requests.
	report, errQuery := rec.Query(now.Add(-7*24*time.Hour).UnixMilli(), now.UnixMilli(), hashToLabel, configured, 10)
	if errQuery != nil {
		t.Fatal(errQuery)
	}
	if report.Summary.TotalRequests != 2 {
		t.Fatalf("total_requests = %d, want 2", report.Summary.TotalRequests)
	}
	if report.Summary.ActiveClients != 2 || report.Summary.ConfiguredClients != 3 {
		t.Fatalf("active=%d configured=%d, want 2 and 3", report.Summary.ActiveClients, report.Summary.ConfiguredClients)
	}
	if report.Summary.TotalTokens != 1675 {
		t.Fatalf("total_tokens = %d, want 1675", report.Summary.TotalTokens)
	}
	if len(report.Clients) != 3 {
		t.Fatalf("clients len = %d, want 3", len(report.Clients))
	}
	if report.Clients[0].Label != "Home" || report.Clients[1].Label != "Maryam" || report.Clients[2].Label != "Office" {
		t.Fatalf("unexpected client order: %+v", report.Clients)
	}
	if len(report.Recent) != 2 || report.Recent[0].ExecutionID != "e2" {
		t.Fatalf("recent = %+v, want newest e2 first", report.Recent)
	}

	// Verify raw keys never appear in serialized JSON or bbolt file bytes.
	payload, errMarshal := json.Marshal(report)
	if errMarshal != nil {
		t.Fatal(errMarshal)
	}
	rawDB, errReadDB := os.ReadFile(dbPath)
	if errReadDB != nil {
		t.Fatal(errReadDB)
	}
	for _, rawKey := range []string{homeRaw, maryamRaw, officeRaw} {
		if bytes.Contains(payload, []byte(rawKey)) {
			t.Fatalf("raw key leaked into JSON report")
		}
		if bytes.Contains(rawDB, []byte(rawKey)) {
			t.Fatalf("raw key leaked into bbolt file")
		}
	}

	// Prune older than 5 days removes only e3.
	rec.mu.Lock()
	store := rec.store
	rec.mu.Unlock()
	deleted, errPrune := store.Prune(now.Add(-5 * 24 * time.Hour).UnixMilli())
	if errPrune != nil {
		t.Fatal(errPrune)
	}
	if deleted != 1 {
		t.Fatalf("pruned = %d, want 1", deleted)
	}
}

func TestPluginHandleUsageWritesToActiveRecorder(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, DefaultFileName)

	rec := NewRecorder()
	if errApply := rec.Apply(dbPath); errApply != nil {
		t.Fatal(errApply)
	}
	SetActiveRecorder(rec)
	t.Cleanup(func() {
		ClearActiveRecorder(rec)
		rec.Close()
	})

	plugin := &clientUsagePlugin{}
	plugin.HandleUsage(context.Background(), coreusage.Record{
		RequestedAt: time.Date(2026, 12, 29, 22, 10, 0, 0, time.UTC),
		APIKey:      "plugin-maryam-key",
		Provider:    "codex",
		Model:       "gpt-6.3-astra",
		RequestID:   "req-plugin-1",
		Latency:     950 * time.Millisecond,
		Detail: coreusage.Detail{
			InputTokens:  500,
			OutputTokens: 120,
			TotalTokens:  620,
		},
	})

	// Closing flushes buffered writes synchronously; reopen store to verify durability.
	ClearActiveRecorder(rec)
	rec.Close()

	store, errOpen := OpenStore(dbPath)
	if errOpen != nil {
		t.Fatal(errOpen)
	}
	t.Cleanup(func() {
		if errClose := store.Close(); errClose != nil {
			t.Errorf("close store: %v", errClose)
		}
	})

	fp := KeyHash("plugin-maryam-key")
	report, errQuery := store.Query(0, time.Now().UnixMilli(), map[string]string{fp: "Maryam"}, nil, 10)
	if errQuery != nil {
		t.Fatal(errQuery)
	}
	if report.Summary.TotalRequests != 1 || report.Summary.TotalTokens != 620 {
		t.Fatalf("summary = %+v, want 1 req / 620 tokens", report.Summary)
	}
	if len(report.Clients) != 1 || report.Clients[0].Label != "Maryam" {
		t.Fatalf("clients = %+v, want Maryam", report.Clients)
	}
}
