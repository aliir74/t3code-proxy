package clientusage

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	internallogging "github.com/rune-oai/t3code-proxy/internal/logging"
	coreusage "github.com/rune-oai/t3code-proxy/sdk/cliproxy/usage"
)

var activeRecorder atomic.Pointer[Recorder]

func init() {
	coreusage.RegisterPlugin(&clientUsagePlugin{})
}

// SetActiveRecorder installs the recorder that receives completed usage events.
// Passing nil disables recording.
func SetActiveRecorder(r *Recorder) {
	activeRecorder.Store(r)
}

// ClearActiveRecorder clears the active recorder only if it matches r.
func ClearActiveRecorder(r *Recorder) {
	activeRecorder.CompareAndSwap(r, nil)
}

type clientUsagePlugin struct{}

func (p *clientUsagePlugin) HandleUsage(ctx context.Context, record coreusage.Record) {
	rec := activeRecorder.Load()
	if rec == nil {
		return
	}

	ts := record.RequestedAt
	if ts.IsZero() {
		ts = time.Now()
	}

	rawKey := strings.TrimSpace(record.APIKey)
	if rawKey == "" {
		rawKey = strings.TrimSpace(coreusage.APIKeyFromContext(ctx))
	}

	modelName := strings.TrimSpace(record.Model)
	if modelName == "" {
		modelName = "unknown"
	}
	provider := strings.TrimSpace(record.Provider)
	if provider == "" {
		provider = "unknown"
	}
	execID := strings.TrimSpace(record.RequestID)
	if execID == "" {
		execID = strings.TrimSpace(internallogging.GetRequestID(ctx))
	}
	if execID == "" {
		execID = uuid.NewString()
	}

	detail := coreusage.EnsureTokenBreakdownForProvider(record.Detail, record.Provider, record.ExecutorType)
	cached := detail.CachedTokens
	if detail.CacheReadTokens > cached {
		cached = detail.CacheReadTokens
	}
	total := detail.TotalTokens
	if total == 0 && (detail.InputTokens > 0 || detail.OutputTokens > 0 || detail.ReasoningTokens > 0) {
		total = detail.InputTokens + detail.OutputTokens + detail.ReasoningTokens
	}

	statusCode := record.Fail.StatusCode
	if statusCode <= 0 {
		statusCode = internallogging.GetResponseStatus(ctx)
	}
	failed := record.Failed
	if !failed && statusCode >= http.StatusBadRequest {
		failed = true
	}
	if statusCode <= 0 {
		if failed {
			statusCode = http.StatusInternalServerError
		} else {
			statusCode = http.StatusOK
		}
	}

	effort := strings.TrimSpace(record.ReasoningEffort)
	if effort == "" {
		effort = strings.TrimSpace(coreusage.ReasoningEffortFromContext(ctx))
	}

	rec.Record(Event{
		ExecutionID:     execID,
		TimestampMs:     ts.UnixMilli(),
		KeyHash:         KeyHash(rawKey),
		Provider:        provider,
		Model:           modelName,
		Endpoint:        strings.TrimSpace(internallogging.GetEndpoint(ctx)),
		ReasoningEffort: effort,
		StatusCode:      statusCode,
		Failed:          failed,
		LatencyMs:       record.Latency.Milliseconds(),
		TTFTMs:          record.TTFT.Milliseconds(),
		InputTokens:     detail.InputTokens,
		CachedTokens:    cached,
		OutputTokens:    detail.OutputTokens,
		ReasoningTokens: detail.ReasoningTokens,
		TotalTokens:     total,
	})
}
