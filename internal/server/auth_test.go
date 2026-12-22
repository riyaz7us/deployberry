package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/version"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "test-secret"

// testEngine serves the authenticated routes of server.New, with a fresh database whose
// whitelist_ip is whitelistIP (none when empty).
func testEngine(t *testing.T, whitelistIP string) *gin.Engine {
	t.Helper()
	t.Setenv("JWT_SECRET", testSecret)
	dataDir, dbPath := globals.DATA_DIR, globals.DB_PATH
	globals.DATA_DIR = t.TempDir()
	globals.DB_PATH = filepath.Join(globals.DATA_DIR, "panel.db")
	t.Cleanup(func() {
		_ = repository.Close()
		globals.DATA_DIR, globals.DB_PATH = dataDir, dbPath
	})
	if err := repository.InitDatabase(); err != nil {
		t.Fatal(err)
	}
	if whitelistIP != "" {
		repository.GetDB().Save(&repository.Config{Key: "whitelist_ip", Value: whitelistIP})
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	api.Use(authMiddleware())
	api.GET("/logged-in", loggedIn)
	api.GET("/version", versionHandler)
	return r
}

func TestRevokedAgentToken(t *testing.T) {
	r := testEngine(t, "")
	old, user := token(t, agentRole), token(t, "") // neither has an "iat", like a token from before it mattered
	since := time.Now().Unix()
	// Twice: a later registration must replace the earlier time
	for _, value := range []string{"1", strconv.FormatInt(since, 10)} {
		if err := repository.SetConfig(repository.GetDB(), repository.AgentTokensSinceKey, value); err != nil {
			t.Fatal(err)
		}
	}
	fresh, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"username": "orchestrator", "role": agentRole, "iat": since, "exp": since + 3600,
	}).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatal(err)
	}

	for bearer, want := range map[string]int{old: http.StatusUnauthorized, fresh: http.StatusOK, user: http.StatusOK} {
		if w := get(r, "/api/logged-in", bearer, "198.51.100.1:5000", ""); w.Code != want {
			t.Errorf("status %d, want %d (%s)", w.Code, want, w.Body)
		}
	}
}

// token signs claims like register-agent (role "agent") or the login (no role) do.
func token(t *testing.T, role string) string {
	claims := jwt.MapClaims{"username": "someone", "exp": time.Now().Add(time.Hour).Unix()}
	if role != "" {
		claims["role"] = role
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func get(r *gin.Engine, path, bearer, remoteAddr, forwardedFor string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", forwardedFor)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestWhitelist(t *testing.T) {
	r := testEngine(t, "203.0.113.7, 2001:db8::7")
	agent, user := token(t, agentRole), token(t, "")

	tests := []struct {
		name, bearer, remote, forwarded string
		want                            int
	}{
		{"agent from the whitelisted IP", agent, "203.0.113.7:5000", "", http.StatusOK},
		{"agent from a second whitelisted IP", agent, "[2001:db8::7]:5000", "", http.StatusOK},
		{"agent from another IP", agent, "198.51.100.1:5000", "", http.StatusForbidden},
		{"forwarded-for is ignored from a remote peer", agent, "198.51.100.1:5000", "203.0.113.7", http.StatusForbidden},
		{"forwarded-for is believed from a local proxy", agent, "127.0.0.1:5000", "203.0.113.7", http.StatusOK},
		{"only the address the local proxy added counts", agent, "[::1]:5000", "203.0.113.7, 198.51.100.1", http.StatusForbidden},
		{"local request without a proxy", agent, "127.0.0.1:5000", "", http.StatusForbidden},
		{"a user's login token is not limited", user, "198.51.100.1:5000", "", http.StatusOK},
	}
	for _, tt := range tests {
		w := get(r, "/api/logged-in", tt.bearer, tt.remote, tt.forwarded)
		if w.Code != tt.want {
			t.Errorf("%s: status %d, want %d (%s)", tt.name, w.Code, tt.want, w.Body)
		}
		if w.Code == http.StatusForbidden {
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["success"] != false || body["error"] == "" {
				t.Errorf("%s: body %s, want {success:false,error}", tt.name, w.Body)
			}
		}
	}
}

func TestNoWhitelist(t *testing.T) {
	r := testEngine(t, "")
	if w := get(r, "/api/logged-in", token(t, agentRole), "198.51.100.1:5000", ""); w.Code != http.StatusOK {
		t.Errorf("status %d, want 200 (%s)", w.Code, w.Body)
	}
}

func TestVersion(t *testing.T) {
	r := testEngine(t, "")
	if w := get(r, "/api/version", "", "198.51.100.1:5000", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("without a token: status %d, want 401", w.Code)
	}

	w := get(r, "/api/version", token(t, ""), "198.51.100.1:5000", "")
	var body struct {
		Success  bool     `json:"success"`
		Version  string   `json:"version"`
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Success || body.Version != "dev" || !reflect.DeepEqual(body.Features, version.Features) {
		t.Errorf("body = %s", w.Body)
	}
}
