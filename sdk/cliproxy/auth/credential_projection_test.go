package auth

import (
	"testing"
	"time"
)

func TestCredentialCooldownProjection(t *testing.T) {
	now := time.Now()
	short, quota, long := now.Add(time.Minute), now.Add(time.Hour), now.Add(2*time.Hour)
	auth := &Auth{
		Quota: QuotaState{Reason: "credential_quota", Exceeded: true, NextRecoverAt: quota},
		ModelStates: map[string]*ModelState{
			"brief":     {Unavailable: true, StatusMessage: "timeout", NextRetryAfter: short},
			"long":      {Unavailable: true, StatusMessage: "unsupported", NextRetryAfter: long},
			"permanent": {Unavailable: true, StatusMessage: "permanent"},
		},
	}
	manager := NewManager(nil, nil, nil)
	for _, tc := range []struct {
		model, reason string
		until         time.Time
	}{
		{"brief", "credential_quota", quota},
		{"sibling", "credential_quota", quota},
		{"long", "unsupported", long},
		{"permanent", "permanent", time.Time{}},
	} {
		got := manager.clientModelProjectionForAuth(auth, tc.model, now)
		if !got.Suspended || !got.QuotaExceeded || !got.SuspendUntil.Equal(tc.until) || got.SuspendReason != tc.reason {
			t.Errorf("%s projection = %+v, want quota flagged and suspended for %s until %v", tc.model, got, tc.reason, tc.until)
		}
	}
	auth.Quota = QuotaState{}
	auth.credentialRetryAfter = long
	got := manager.clientModelProjectionForAuth(auth, "sibling", now)
	if !got.Suspended || got.QuotaExceeded || !got.SuspendUntil.Equal(long) {
		t.Errorf("sibling retry projection = %+v, want suspended until %v", got, long)
	}
}
