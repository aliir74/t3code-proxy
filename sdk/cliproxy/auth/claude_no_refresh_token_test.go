package auth

import (
	"testing"
	"time"

	internalconfig "github.com/rune-oai/t3code-proxy/internal/config"
)

func TestClaudeSetupTokenCannotRecoverByNoOpRefresh(t *testing.T) {
	now := time.Now()
	lead := time.Hour
	setRefreshLeadFactory(t, "claude", func() *time.Duration { return &lead })
	m := NewManager(nil, nil, nil)
	exec := &countingRefreshExecutor{id: "claude"}
	m.RegisterExecutor(exec)
	a := &Auth{
		ID: "setup-token", Provider: "claude", Runtime: struct{}{},
		Metadata: map[string]any{"access_token": "access", "refresh_token": "  ", "expired": now.Add(-time.Hour).Format(time.RFC3339)},
	}
	if _, err := m.Register(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if _, scheduled := m.nextRefreshCheckAt(now, a, time.Second); scheduled || m.shouldRefresh(a, now) {
		t.Fatal("setup token scheduled for refresh")
	}
	if _, err := m.ForceRefreshAuth(t.Context(), a.ID); err == nil {
		t.Fatal("manual refresh succeeded without a renewal credential")
	}
	if results := m.ForceRefreshAll(t.Context()); len(results) != 0 || exec.refreshCalls.Load() != 0 {
		t.Fatal("local refresh called for a setup token")
	}
	a.Metadata["refreshToken"] = "renewable"
	if !m.shouldRefresh(a, now) {
		t.Fatal("renewable Claude login was skipped")
	}
	delete(a.Metadata, "refreshToken")
	a.Runtime = codexRenewalEvaluator{}
	if !m.shouldRefresh(a, now) {
		t.Fatal("custom renewal evaluator was skipped")
	}
	a.Runtime = nil
	m.SetConfig(&internalconfig.Config{Home: internalconfig.HomeConfig{Enabled: true}})
	if !m.shouldRefresh(a, now) {
		t.Fatal("Home-managed renewal was skipped")
	}
}
