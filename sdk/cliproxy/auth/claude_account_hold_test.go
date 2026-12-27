package auth

import (
	"errors"
	"testing"
	"time"
)

func TestClaudeAccountHoldPersistsUntilReenabled(t *testing.T) {
	var persisted *Auth
	store := &callbackAuthStore{save: func(a *Auth) error {
		persisted = a.Clone()
		return nil
	}}
	m := NewManager(store, nil, nil)
	exec := &mockOAuthErrorExecutor{id: "claude", errToReturn: ErrClaudeAccountOnHold}
	m.RegisterExecutor(exec)
	a := &Auth{ID: "held", Provider: "claude", Metadata: map[string]any{"access_token": "access", "refresh_token": "refresh"}}
	if _, err := m.Register(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ForceRefreshAuth(t.Context(), a.ID); !errors.Is(err, ErrClaudeAccountOnHold) {
		t.Fatalf("refresh error = %v", err)
	}
	if !persisted.Disabled || persisted.Metadata["disabled_reason"] != claudeAccountOnHold || persisted.Metadata["disabled"] != true {
		t.Fatal("account hold was not saved")
	}
	reloaded := &Auth{ID: a.ID, Provider: a.Provider, Metadata: persisted.Metadata, Disabled: true, Status: StatusDisabled}
	m = NewManager(&reloadAuthStore{records: map[string]*Auth{a.ID: reloaded}, listEntered: make(chan struct{})}, nil, nil)
	m.RegisterExecutor(exec)
	if errLoad := m.Load(t.Context()); errLoad != nil {
		t.Fatal(errLoad)
	}
	held, ok := m.GetByID(a.ID)
	if !ok {
		t.Fatal("held account not reloaded")
	}
	if _, scheduled := m.nextRefreshCheckAt(time.Now(), held, time.Second); scheduled || held.RefreshError == nil || held.RefreshError.Code != claudeAccountOnHold {
		t.Fatal("reloaded account hold lost its reason or scheduled a renewal")
	}
	if _, errRefresh := m.ForceRefreshAuth(t.Context(), a.ID); errRefresh == nil || exec.refreshCalls.Load() != 1 {
		t.Fatal("refresh retried despite an explicit account hold")
	}
	held.Disabled, held.Status, held.Metadata["disabled"] = false, StatusActive, false
	enabled, errUpdate := m.Update(t.Context(), held)
	if errUpdate != nil {
		t.Fatal(errUpdate)
	}
	if enabled.Metadata["disabled_reason"] != nil || enabled.RefreshError != nil || enabled.Unavailable {
		t.Fatal("re-enable left stale account hold state")
	}
}
