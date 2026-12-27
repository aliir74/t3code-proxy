package auth_test

import (
	"sync"
	"testing"

	claudeauth "github.com/rune-oai/t3code-proxy/internal/auth/claude"
	"github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
)

func TestClassificationWhileUpdatingClaudeProfile(t *testing.T) {
	a := &auth.Auth{Provider: "claude", Metadata: map[string]any{"access_token": "token", "email": "owner@example.com"}}
	var wg sync.WaitGroup
	wg.Go(func() {
		claudeauth.StoreMetadataString(&a.Metadata, "account_uuid", "account")
	})
	kind, email := a.AccountInfo()
	subscription := a.IsClaudeSubscription()
	wg.Wait()
	if !subscription || kind != auth.AuthKindOAuth || email != "owner@example.com" {
		t.Fatal("profile update changed the credential classification")
	}
}
