package auth

import (
	"encoding/json"
	"strings"
	"time"

	baseauth "github.com/rune-oai/t3code-proxy/internal/auth"
	"github.com/rune-oai/t3code-proxy/internal/logging"
	"github.com/rune-oai/t3code-proxy/internal/redisqueue"
)

type errorEvent struct {
	Timestamp  time.Time            `json:"timestamp"`
	Provider   string               `json:"provider,omitempty"`
	Model      string               `json:"model,omitempty"`
	AuthID     string               `json:"auth_id,omitempty"`
	AuthIndex  string               `json:"auth_index"`
	StatusCode int                  `json:"status_code"`
	Body       string               `json:"body"`
	Code       string               `json:"code,omitempty"`
	Retryable  bool                 `json:"retryable,omitempty"`
	AuthStatus errorEventAuthStatus `json:"auth_status"`
}

type errorEventAuthStatus struct {
	Status         Status                 `json:"status"`
	StatusMessage  string                 `json:"status_message,omitempty"`
	Disabled       bool                   `json:"disabled"`
	Unavailable    bool                   `json:"unavailable"`
	NextRetryAfter *time.Time             `json:"next_retry_after,omitempty"`
	Quota          *errorEventQuotaStatus `json:"quota,omitempty"`
	Model          *errorEventModelStatus `json:"model,omitempty"`
}

type errorEventQuotaStatus struct {
	Exceeded      bool       `json:"exceeded"`
	Reason        string     `json:"reason,omitempty"`
	NextRecoverAt *time.Time `json:"next_recover_at,omitempty"`
	BackoffLevel  int        `json:"backoff_level,omitempty"`
}

type errorEventModelStatus struct {
	Name           string                 `json:"name"`
	Status         Status                 `json:"status"`
	StatusMessage  string                 `json:"status_message,omitempty"`
	Unavailable    bool                   `json:"unavailable"`
	NextRetryAfter *time.Time             `json:"next_retry_after,omitempty"`
	Quota          *errorEventQuotaStatus `json:"quota,omitempty"`
}

func (m *Manager) publishErrorEvent(result Result, authSnapshot *Auth) {
	if m == nil || result.Success || authSnapshot == nil || m.HomeEnabled() {
		return
	}
	payload, ok := buildErrorEventPayload(result, authSnapshot)
	if !ok {
		return
	}
	redisqueue.EnqueueError(payload)
}

// failureField checks the complete field before truncating it. A provider may
// echo an opaque credential without a header name or recognizable prefix.
func failureField(auth *Auth, raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if auth != nil {
		baseauth.MetadataMu.RLock()
		secrets := []string{authAttribute(auth, AttributeAPIKey), accessTokenForFingerprint(auth),
			authMetadataStringLocked(auth, "refresh_token"), authMetadataStringLocked(auth, "id_token"),
			authMetadataStringLocked(auth, "api_key")}
		baseauth.MetadataMu.RUnlock()
		for _, secret := range secrets {
			if secret != "" && strings.Contains(value, secret) {
				return "[REDACTED]"
			}
		}
	}
	return logging.RedactDiagnosticLine(value)
}

func buildErrorEventPayload(result Result, authSnapshot *Auth) ([]byte, bool) {
	if authSnapshot == nil || result.Success {
		return nil, false
	}
	authSnapshot.EnsureIndex()
	event := errorEvent{
		Timestamp:  time.Now(),
		Provider:   failureField(authSnapshot, result.Provider),
		Model:      failureField(authSnapshot, result.Model),
		AuthID:     failureField(authSnapshot, result.AuthID),
		AuthIndex:  failureField(authSnapshot, authSnapshot.Index),
		StatusCode: errorEventStatusCode(result.Error),
		Body:       failureField(authSnapshot, errorEventBody(result.Error)),
		AuthStatus: buildErrorEventAuthStatus(result.Model, authSnapshot),
	}
	if result.Error != nil {
		event.Code = failureField(authSnapshot, result.Error.Code)
		event.Retryable = result.Error.Retryable
	}
	payload, errMarshal := json.Marshal(event)
	if errMarshal != nil {
		return nil, false
	}
	return payload, true
}

func buildErrorEventAuthStatus(model string, authSnapshot *Auth) errorEventAuthStatus {
	status := errorEventAuthStatus{
		Status:         authSnapshot.Status,
		StatusMessage:  failureField(authSnapshot, authSnapshot.StatusMessage),
		Disabled:       authSnapshot.Disabled,
		Unavailable:    authSnapshot.Unavailable,
		NextRetryAfter: timePtrIfSet(authSnapshot.NextRetryAfter),
		Quota:          errorEventQuotaStatusFrom(authSnapshot, authSnapshot.Quota),
	}
	if modelState := errorEventModelStatusFrom(model, authSnapshot); modelState != nil {
		status.Model = modelState
	}
	return status
}

func errorEventModelStatusFrom(model string, authSnapshot *Auth) *errorEventModelStatus {
	model = strings.TrimSpace(model)
	if model == "" || authSnapshot == nil || authSnapshot.ModelStates == nil {
		return nil
	}
	state := existingModelState(authSnapshot, model)
	if state == nil {
		return nil
	}
	return &errorEventModelStatus{
		Name:           failureField(authSnapshot, model),
		Status:         state.Status,
		StatusMessage:  failureField(authSnapshot, state.StatusMessage),
		Unavailable:    state.Unavailable,
		NextRetryAfter: timePtrIfSet(state.NextRetryAfter),
		Quota:          errorEventQuotaStatusFrom(authSnapshot, state.Quota),
	}
}

func errorEventQuotaStatusFrom(authSnapshot *Auth, quota QuotaState) *errorEventQuotaStatus {
	if !quota.Exceeded && strings.TrimSpace(quota.Reason) == "" && quota.NextRecoverAt.IsZero() && quota.BackoffLevel == 0 {
		return nil
	}
	return &errorEventQuotaStatus{
		Exceeded:      quota.Exceeded,
		Reason:        failureField(authSnapshot, quota.Reason),
		NextRecoverAt: timePtrIfSet(quota.NextRecoverAt),
		BackoffLevel:  quota.BackoffLevel,
	}
}

func errorEventStatusCode(err *Error) int {
	if err != nil && err.HTTPStatus > 0 {
		return err.HTTPStatus
	}
	return 500
}

func errorEventBody(err *Error) string {
	if err == nil {
		return "request failed"
	}
	if msg := strings.TrimSpace(err.Message); msg != "" {
		return msg
	}
	if msg := strings.TrimSpace(err.Error()); msg != "" {
		return msg
	}
	return "request failed"
}

func timePtrIfSet(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	copyValue := value
	return &copyValue
}
