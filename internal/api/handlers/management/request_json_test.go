package management

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rune-oai/t3code-proxy/internal/config"
	coreauth "github.com/rune-oai/t3code-proxy/sdk/cliproxy/auth"
)

func TestManagementCommandsReadToEOF(t *testing.T) {
	h := &Handler{authManager: coreauth.NewManager(nil, nil, nil)}
	for path, handler := range map[string]gin.HandlerFunc{
		"/requests/api-call":      h.APICall,
		"/routing/cooldown/reset": h.ResetQuota,
		"/credentials/refresh":    h.RefreshAuthFiles,
		"/credentials/status":     h.PatchAuthFileStatus,
		"/plugins/test/quota":     h.ResetPluginQuota,
	} {
		t.Run(path, func(t *testing.T) {
			const command = `{"auth_index":"fixture-private","name":"file","disabled":true,"method":"GET","url":"http://127.0.0.1:1"}`
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, int64(len(command)+4))
			})
			router.POST(path, handler)
			for suffix, want := range map[string]int{" {}": 400, " x": 400, "     ": 413} {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(command+suffix))
				req.ContentLength = -1
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != want || !json.Valid(rec.Body.Bytes()) || strings.Contains(rec.Body.String(), "fixture-private") {
					t.Errorf("suffix %q: got %d, want sanitized JSON with status %d", suffix, rec.Code, want)
				}
			}
		})
	}
}

func TestAPICallValidatesBeforeDispatch(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer upstream.Close()
	router := gin.New()
	router.POST("/", (&Handler{}).APICall)
	for _, body := range []string{
		`{"method":"GET","url":"ftp://example.invalid"}`,
		`{"method":"GET","url":"http://:80"}`,
		`{"method":"GET","url":"` + upstream.URL + `","header":{"Invalid Name":"fixture-private"}}`,
		`{"method":"GET","url":"` + upstream.URL + `","header":{"X-Test":"fixture-private\r\n"}}`,
		`{"method":"BAD METHOD","url":"` + upstream.URL + `"}`,
		`{"method":"GET","url":"` + upstream.URL + `"}{}`,
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
		if rec.Code != 400 || strings.Contains(rec.Body.String(), "fixture-private") {
			t.Fatalf("expected sanitized 400, got %d", rec.Code)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("invalid request reached upstream")
	}
}

func TestAPICallLimitsAndRedirects(t *testing.T) {
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Store(true) }))
	defer target.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
		case "/other":
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
		case "/large":
			w.(http.Flusher).Flush()
			_, _ = w.Write(make([]byte, maxAPICallResponseBytes+1))
		case "/short":
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("fixture-private"))
		}
	}))
	defer upstream.Close()
	manager := coreauth.NewManager(nil, nil, nil)
	auth := &coreauth.Auth{ID: "test", Provider: "test", Attributes: map[string]string{"api_key": strings.Repeat("a", 1024)}}
	if _, err := manager.Register(t.Context(), auth); err != nil {
		t.Fatal(err)
	}
	h := &Handler{authManager: manager}
	router := gin.New()
	router.POST("/", h.APICall)
	for _, test := range []struct {
		path, data string
		want       int
	}{
		{"/large", "", 502},
		{"/short", "", 502},
		{"/redirect", "$TOKEN$", 200},
		{"/expanded", strings.Repeat("$TOKEN$", maxAPICallRequestBytes/1024+1), 413},
		{"/large-request", strings.Repeat("x", maxAPICallRequestBytes), 413},
	} {
		t.Run(test.path, func(t *testing.T) {
			body := fmt.Sprintf(`{"auth_index":%q,"method":"POST","url":%q,"data":%q}`, auth.EnsureIndex(), upstream.URL+test.path, test.data)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
			if rec.Code != test.want || strings.Contains(rec.Body.String(), "fixture-private") {
				t.Fatalf("got %d, want %d without partial data", rec.Code, test.want)
			}
			if test.path == "/redirect" {
				var result apiCallResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.StatusCode != http.StatusTemporaryRedirect || http.Header(result.Header).Get("Location") != target.URL || redirected.Load() {
					t.Fatal("expected to follow only the same-origin redirect")
				}
			}
		})
	}
}

func TestAPICallConcurrentReload(t *testing.T) {
	h := &Handler{cfg: &config.Config{}}
	manager := coreauth.NewManager(nil, nil, nil)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 40 {
			h.SetAuthManager(manager)
			h.SetConfig(&config.Config{})
			h.SetAuthManager(nil)
		}
	}()
	for range 40 {
		_ = h.authByIndex("absent")
		_ = h.apiCallTransport(nil, "")
	}
	wg.Wait()
}

func TestQuotaProbeDoesNotReturnFailureBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "fixture-private", http.StatusServiceUnavailable)
	}))
	defer upstream.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	h := &Handler{}
	_, attempted, err := h.executeQuotaProbe(c, nil, map[string]any{"url": upstream.URL})
	if !attempted || err == nil || err.Error() != "probe returned status 503" {
		t.Fatal("expected only the quota probe status")
	}
}
