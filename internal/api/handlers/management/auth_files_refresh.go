package management

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rune-oai/t3code-proxy/internal/clienterror"
	coreauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
)

// RefreshAuthFiles triggers active refresh for a single auth file or all auth files.
// Accepts query parameters (?all=true, ?name=file.json) or JSON body ({"all": true, "name": "file.json"}).
func (h *Handler) RefreshAuthFiles(c *gin.Context) {
	manager := h.authManagerSnapshot()
	if manager == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "core auth manager unavailable"})
		return
	}

	var req struct {
		Name      string `json:"name"`
		AuthIndex string `json:"auth_index"`
		All       bool   `json:"all"`
	}
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if errBind := decodeManagementCommand(c.Request, &req); errBind != nil && !errors.Is(errBind, io.EOF) {
			c.JSON(clienterror.HTTPStatusFromErrorOr(errBind, http.StatusBadRequest), gin.H{"error": "invalid request body"})
			return
		}
	}
	if c.Query("all") == "true" {
		req.All = true
	}
	if queryName := strings.TrimSpace(c.Query("name")); queryName != "" && req.Name == "" {
		req.Name = queryName
	}
	if queryAuthIndex := strings.TrimSpace(c.Query("auth_index")); queryAuthIndex != "" && req.AuthIndex == "" {
		req.AuthIndex = queryAuthIndex
	}

	ctx := c.Request.Context()

	if req.All {
		results := manager.ForceRefreshAll(ctx)
		for i := range results {
			if results[i].Error != "" {
				results[i].Error = coreauth.SanitizeRenewalMessage(results[i].Error)
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"ok":      true,
			"results": results,
		})
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name or all=true is required"})
		return
	}

	targetAuth, ok := lookupAuthFile(manager, name, req.AuthIndex)
	if !ok || targetAuth == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "auth file not found"})
		return
	}

	refreshed, err := manager.ForceRefreshAuth(ctx, targetAuth.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": coreauth.SanitizeRenewalMessage(err.Error()),
		})
		return
	}

	if c.GetBool(ConfigV8ContextKey) {
		h.mu.Lock()
		host := h.pluginHost
		h.mu.Unlock()
		quota := authFileQuotaContext{v8: true}
		if host != nil {
			quota.pluginIDs = host.QuotaProviderPluginIDs(ctx)
		}
		c.JSON(http.StatusOK, gin.H{
			"ok":   true,
			"auth": h.buildAuthFileEntry(refreshed, quota),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":   true,
		"auth": refreshed,
	})
}
