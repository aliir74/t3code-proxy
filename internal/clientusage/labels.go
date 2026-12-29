// Package clientusage persists per-client-key request and token usage in bbolt
// so the management panel can display per-client analytics without storing raw
// API keys or prompt/response bodies.
package clientusage

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// ConfiguredClient describes one client key configured in access.api-keys.
type ConfiguredClient struct {
	Label   string `json:"label"`
	KeyHash string `json:"key_hash"`
}

// KeyHash returns the first 12 hex characters of the SHA-256 digest of rawKey.
// Raw client API keys are never persisted or returned by management endpoints.
func KeyHash(rawKey string) string {
	trimmed := strings.TrimSpace(rawKey)
	if trimmed == "" {
		return "none"
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])[:12]
}

var (
	topLevelKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]+:`)
	secondLevelRe = regexp.MustCompile(`^  [A-Za-z0-9_-]+:`)
	v8APIKeysRe   = regexp.MustCompile(`^  api-keys:\s*$`)
	yamlItemRe    = regexp.MustCompile(`^\s*-\s*(?:"([^"]+)"|'([^']+)'|([^\s#]+))(?:\s*#\s*(.+?))?\s*$`)
)

// LoadKeyLabels maps SHA-256 key fingerprints to human-readable labels parsed
// from inline YAML comments under access.api-keys (v8) or top-level api-keys
// (legacy). Keys without a comment receive a stable positional label ("Key N").
func LoadKeyLabels(configPath string, configuredKeys []string) (map[string]string, []ConfiguredClient) {
	hashToLabel := make(map[string]string)

	if trimmedPath := strings.TrimSpace(configPath); trimmedPath != "" {
		if data, errRead := os.ReadFile(trimmedPath); errRead == nil {
			parseCommentLabels(string(data), hashToLabel)
		}
	}

	configured := make([]ConfiguredClient, 0, len(configuredKeys))
	seen := make(map[string]struct{}, len(configuredKeys))
	for i, rawKey := range configuredKeys {
		trimmed := strings.TrimSpace(rawKey)
		if trimmed == "" {
			continue
		}
		fp := KeyHash(trimmed)
		if _, dup := seen[fp]; dup {
			continue
		}
		seen[fp] = struct{}{}
		label := strings.TrimSpace(hashToLabel[fp])
		if label == "" {
			label = fmt.Sprintf("Key %d", i+1)
			hashToLabel[fp] = label
		}
		configured = append(configured, ConfiguredClient{
			Label:   label,
			KeyHash: fp,
		})
	}

	return hashToLabel, configured
}

func parseCommentLabels(yamlText string, out map[string]string) {
	inAccess := false
	inV8APIKeys := false
	inLegacyAPIKeys := false

	for _, line := range strings.Split(yamlText, "\n") {
		line = strings.TrimRight(line, "\r")
		if topLevelKeyRe.MatchString(line) {
			inAccess = strings.HasPrefix(line, "access:")
			inLegacyAPIKeys = strings.HasPrefix(line, "api-keys:")
			inV8APIKeys = false
			continue
		}
		if inAccess {
			if v8APIKeysRe.MatchString(line) {
				inV8APIKeys = true
				continue
			}
			if secondLevelRe.MatchString(line) {
				inV8APIKeys = false
				continue
			}
		}
		if !inV8APIKeys && !inLegacyAPIKeys {
			continue
		}
		matches := yamlItemRe.FindStringSubmatch(line)
		if len(matches) < 5 {
			continue
		}
		rawKey := strings.TrimSpace(matches[1])
		if rawKey == "" {
			rawKey = strings.TrimSpace(matches[2])
		}
		if rawKey == "" {
			rawKey = strings.TrimSpace(matches[3])
		}
		label := strings.TrimSpace(matches[4])
		if rawKey != "" && label != "" {
			out[KeyHash(rawKey)] = label
		}
	}
}
