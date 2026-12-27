package management

import (
	"bufio"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	log "github.com/sirupsen/logrus"
)

// A request transcript can contain arbitrary secrets, including in SSE data
// and multiline bodies. Only export typed metadata, even for older files.
var diagnosticMetadata = regexp.MustCompile(`^(?:(?:HTTP )?Status: [1-5][0-9]{2}|Method: (?:GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS)|(?:Upstream|Downstream) Transport: (?:http|websocket|websocket\+http)|Timestamp: [0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?(?:Z|[+-][0-9]{2}:[0-9]{2}))$`)

func serveLogDiagnostic(c *gin.Context, path, name string) {
	info, errStat := os.Lstat(path)
	if errStat != nil || !info.Mode().IsRegular() {
		c.JSON(http.StatusNotFound, gin.H{"error": "log file not found"})
		return
	}
	file, errOpen := os.Open(path)
	if errOpen != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to open log file"})
		return
	}
	defer func() {
		if errClose := file.Close(); errClose != nil {
			log.Warn("failed to close diagnostic log")
		}
	}()
	opened, errOpened := file.Stat()
	if errOpened != nil || !os.SameFile(info, opened) {
		c.JSON(http.StatusConflict, gin.H{"error": "log changed during download"})
		return
	}

	// Ignore later appends. Discard oversized body lines in bounded pieces.
	reader := bufio.NewReader(io.LimitReader(file, opened.Size()))
	var summary strings.Builder
	summary.WriteString("=== REQUEST DIAGNOSTIC ===\n[Headers, URLs and payloads redacted]\n")
	for summary.Len() < 64*1024 {
		if c.Request.Context().Err() != nil {
			return
		}
		line, more, errRead := reader.ReadLine()
		if more {
			for more && errRead == nil {
				_, more, errRead = reader.ReadLine()
			}
			line = nil
		}
		if errors.Is(errRead, io.EOF) {
			break
		}
		if errRead != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read log file"})
			return
		}
		if diagnosticMetadata.Match(line) {
			summary.Write(line)
			summary.WriteByte('\n')
		}
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(summary.String()))
}
