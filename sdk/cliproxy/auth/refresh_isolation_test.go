package auth

import (
	"context"
	"testing"
	"time"
)

func TestUpdateKeepsLiveModelCooldownUntilSave(t *testing.T) {
	var manager *Manager
	var duringSave *Auth
	store := &refreshCommitStore{
		memoryAuthTestStore: newMemoryAuthTestStore(),
		checkContext:        func(context.Context) { duringSave, _ = manager.GetByID("account") },
	}
	manager = NewManager(store, nil, nil)
	old := &Auth{
		ID: "account", Provider: "codex", Status: StatusActive,
		Metadata: map[string]any{"access_token": "old"},
		ModelStates: map[string]*ModelState{"gpt-5": {
			Unavailable: true, Status: StatusError, NextRetryAfter: time.Now().Add(time.Hour),
			LastError: &Error{HTTPStatus: 401, Code: "unauthorized", Message: "401 unauthorized"},
		}},
	}
	if _, err := manager.Register(WithSkipPersist(t.Context()), old); err != nil {
		t.Fatal(err)
	}
	updated, err := manager.Update(t.Context(), &Auth{
		ID: old.ID, Provider: old.Provider, Status: StatusActive,
		Metadata: map[string]any{"access_token": "new"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if duringSave == nil || duringSave.Metadata["access_token"] != "old" {
		t.Fatal("old account must remain visible during save")
	}
	if state := duringSave.ModelStates["gpt-5"]; state == nil || !state.Unavailable || state.LastError == nil {
		t.Errorf("model cooldown cleared before save: %+v", state)
	}
	if state := updated.ModelStates["gpt-5"]; state == nil || state.Unavailable || state.LastError != nil {
		t.Errorf("committed model still blocked: %+v", state)
	}
}

func TestRefreshSnapshotsDoNotShareMutableState(t *testing.T) {
	base := &Auth{Status: StatusActive}
	current := base.Clone()
	current.LastError = &Error{Message: "concurrent failure"}
	updated := base.Clone()
	updated.ModelStates = map[string]*ModelState{"a": {
		Status: StatusActive,
		Quota:  QuotaState{Signals: map[string]string{}, cooldownSignals: map[string]string{}},
	}}
	merged := MergeRefreshedAuth(base, current, updated)
	merged.LastError.Message = "changed"
	merged.ModelStates["a"].Status = StatusError
	if current.LastError.Message != "concurrent failure" || updated.ModelStates["a"].Status != StatusActive {
		t.Error("merged result mutated a source snapshot")
	}
	snapshot := merged.Clone()
	snapshot.ModelStates["a"].Quota.Signals["reset"] = "1"
	snapshot.ModelStates["a"].Quota.cooldownSignals["reset"] = "2"
	if q := merged.ModelStates["a"].Quota; len(q.Signals) != 0 || len(q.cooldownSignals) != 0 {
		t.Error("clone shared empty quota maps")
	}
}

func TestRefreshKeepsForceCooldownWhenAddingFirstModel(t *testing.T) {
	now := time.Now()
	until := now.Add(time.Hour)
	current := &Auth{Status: StatusError, LastError: &Error{Code: ErrorCodeForceCooldown}, NextRetryAfter: until, Unavailable: true}
	updated := &Auth{Status: StatusActive, ModelStates: map[string]*ModelState{"a": {Status: StatusActive}}}
	merged := MergeRefreshedAuth(current.Clone(), current, updated)
	if blocked, _, retry := isAuthBlockedForModel(merged, "a", now); !blocked || !retry.Equal(until) {
		t.Fatalf("refreshed model blocked=%v until %v, want blocked until %v", blocked, retry, until)
	}
}
