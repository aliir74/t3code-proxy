package management

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rune-oai/t3code-proxy/internal/clientusage"
	"github.com/rune-oai/t3code-proxy/internal/config"
	"github.com/rune-oai/t3code-proxy/internal/util"
	log "github.com/sirupsen/logrus"
)

type clientUsageState struct {
	once sync.Once
	rec  *clientusage.Recorder
}

func (h *Handler) clientUsageRecorder() *clientusage.Recorder {
	h.clientUsage.once.Do(func() {
		h.clientUsage.rec = clientusage.NewRecorder()
	})
	return h.clientUsage.rec
}

func resolveClientUsageDBPath(cfg *config.Config, configFilePath string) string {
	if cfg == nil || cfg.Home.Enabled {
		return ""
	}
	trimmedCfg := strings.TrimSpace(configFilePath)
	if trimmedCfg == "" {
		return ""
	}
	absPath, errAbs := filepath.Abs(filepath.Join(filepath.Dir(trimmedCfg), clientusage.DefaultFileName))
	if errAbs != nil {
		return ""
	}
	if authDir, errAuth := util.ResolveAuthDir(cfg.AuthDir); errAuth == nil {
		if absAuth, errAbsAuth := filepath.Abs(authDir); errAbsAuth == nil {
			rel, errRel := filepath.Rel(absAuth, absPath)
			if errRel == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
				log.Warnf("client-usage: refusing db path %q inside auth-dir %q", absPath, absAuth)
				return ""
			}
		}
	}
	return absPath
}

// ApplyClientUsageConfig opens, updates, or closes the persistent per-client
// usage recorder from cfg. Must not be called while holding h.mu.
func (h *Handler) ApplyClientUsageConfig(cfg *config.Config) {
	if h == nil {
		return
	}
	dbPath := resolveClientUsageDBPath(cfg, h.configFilePath)
	rec := h.clientUsageRecorder()
	if errApply := rec.Apply(dbPath); errApply != nil {
		log.WithError(errApply).Error("client-usage: recorder not started")
		clientusage.ClearActiveRecorder(rec)
		return
	}
	if dbPath != "" {
		clientusage.SetActiveRecorder(rec)
	} else {
		clientusage.ClearActiveRecorder(rec)
	}
}

// CloseClientUsage flushes pending client usage records and closes the database.
func (h *Handler) CloseClientUsage() {
	if h == nil {
		return
	}
	rec := h.clientUsageRecorder()
	clientusage.ClearActiveRecorder(rec)
	rec.Close()
}

// GetClientUsage returns aggregated per-client-key request and token analytics.
// Route: GET /v8/management/observability/usage/clients
func (h *Handler) GetClientUsage(c *gin.Context) {
	if h == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "handler unavailable"})
		return
	}

	nowMs := time.Now().UnixMilli()
	sinceMs, errSince := parseClientUsageSince(c.Query("since"), c.Query("days"), nowMs)
	if errSince != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": errSince.Error()})
		return
	}

	recentLimit := 50
	if rawRecent := strings.TrimSpace(c.Query("recent")); rawRecent != "" {
		parsed, errParse := strconv.Atoi(rawRecent)
		if errParse != nil || parsed < 0 || parsed > 200 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "recent must be an integer between 0 and 200"})
			return
		}
		recentLimit = parsed
	}

	cfg := h.configSnapshot()
	var configuredKeys []string
	if cfg != nil {
		configuredKeys = append(configuredKeys, cfg.APIKeys...)
	}
	hashToLabel, configured := clientusage.LoadKeyLabels(h.configFilePath, configuredKeys)

	report, errQuery := h.clientUsageRecorder().Query(sinceMs, nowMs, hashToLabel, configured, recentLimit)
	if errQuery != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read client usage"})
		return
	}
	c.JSON(http.StatusOK, report)
}

func parseClientUsageSince(sinceParam, daysParam string, nowMs int64) (int64, error) {
	if raw := strings.TrimSpace(sinceParam); raw != "" {
		val, errParse := strconv.ParseInt(raw, 10, 64)
		if errParse != nil || val < 0 {
			return 0, errInvalidParam("since must be a non-negative unix timestamp in milliseconds")
		}
		return val, nil
	}
	rawDays := strings.ToLower(strings.TrimSpace(daysParam))
	if rawDays == "" {
		return nowMs - int64(7*24*time.Hour/time.Millisecond), nil
	}
	if rawDays == "all" || rawDays == "0" {
		return 0, nil
	}
	days, errParse := strconv.Atoi(rawDays)
	if errParse != nil || days < 0 || days > 3650 {
		return 0, errInvalidParam("days must be 'all' or an integer between 0 and 3650")
	}
	return nowMs - int64(time.Duration(days)*24*time.Hour/time.Millisecond), nil
}

type invalidParamError string

func (e invalidParamError) Error() string { return string(e) }

func errInvalidParam(msg string) error { return invalidParamError(msg) }
