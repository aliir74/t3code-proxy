package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExplicitFalseOverridesSurviveSave(t *testing.T) {
	for name, initial := range map[string]string{
		"legacy": "port: 8317\n",
		"v8":     "config-version: 8\nserver:\n  port: 8317\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if errWrite := os.WriteFile(path, []byte(initial), 0o600); errWrite != nil {
				t.Fatal(errWrite)
			}
			disabled := false
			cfg := &Config{
				Port:    8317,
				Codex:   CodexConfig{WebsocketCompression: &disabled},
				Routing: RoutingConfig{SessionAffinitySubagents: &disabled},
				VertexCompatAPIKey: []VertexCompatKey{{
					APIKey: "test-key", Interactions: &disabled, OpenAPI: &disabled,
					Models: []VertexCompatModel{{Name: "gemini-2.5-pro", Alias: "test", OpenAPI: &disabled}},
				}},
				CodexKey:        []CodexKey{{APIKey: "test-key", BaseURL: "https://example.invalid", DisableCodexCloaking: &disabled}},
				OAuthModelAlias: map[string][]OAuthModelAlias{"vertex": {{Name: "gemini-2.5-pro", Alias: "test", OpenAPI: &disabled}}},
				OAuthSettings:   map[string][]OAuthModelSetting{"vertex": {{Name: "gemini-2.5-pro", OpenAPI: &disabled}}},
			}
			if errSave := SaveConfigPreserveComments(path, cfg); errSave != nil {
				t.Fatal(errSave)
			}
			loaded, errLoad := LoadConfig(path)
			if errLoad != nil {
				t.Fatal(errLoad)
			}
			if len(loaded.CodexKey) != 1 || len(loaded.VertexCompatAPIKey) != 1 || len(loaded.VertexCompatAPIKey[0].Models) != 1 ||
				len(loaded.OAuthModelAlias["vertex"]) != 1 || len(loaded.OAuthSettings["vertex"]) != 1 {
				t.Fatal("provider settings missing after save")
			}
			for field, value := range map[string]*bool{
				"codex.websocket-compression":          loaded.Codex.WebsocketCompression,
				"routing.session-affinity-subagents":   loaded.Routing.SessionAffinitySubagents,
				"vertex-api-key.interactions":          loaded.VertexCompatAPIKey[0].Interactions,
				"vertex-api-key.openapi":               loaded.VertexCompatAPIKey[0].OpenAPI,
				"vertex-api-key.models.openapi":        loaded.VertexCompatAPIKey[0].Models[0].OpenAPI,
				"oauth-model-alias.vertex.openapi":     loaded.OAuthModelAlias["vertex"][0].OpenAPI,
				"oauth-settings.vertex.openapi":        loaded.OAuthSettings["vertex"][0].OpenAPI,
				"codex-api-key.disable-codex-cloaking": loaded.CodexKey[0].DisableCodexCloaking,
			} {
				if value == nil || *value {
					t.Errorf("lost explicit false for %s", field)
				}
			}
			raw, errRead := os.ReadFile(path)
			if errRead != nil {
				t.Fatal(errRead)
			}
			if strings.Count(string(raw), "disable-codex-cloaking: false") != 1 {
				t.Error("only the per-key override should be written")
			}
		})
	}
}
