package corosmcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeAS is a COROS-shaped authorization server: the two well-known documents, dynamic client
// registration, the code exchange and the refresh. It is the only thing the tests talk to, so the
// CI never reaches COROS.
type fakeAS struct {
	t           *testing.T
	server      *httptest.Server
	mu          sync.Mutex
	registrered map[string]any
	tokenForms  []url.Values
	grantFails  bool
}

func newFakeAS(t *testing.T) *fakeAS {
	t.Helper()
	f := &fakeAS{t: t, registrered: map[string]any{}}
	mux := http.NewServeMux()
	as := "" // filled below, the handlers are mounted on the same server

	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"resource":                 as,
			"authorization_servers":    []string{as},
			"scopes_supported":         []string{"openid", "mcp.tools", "offline_access"},
			"bearer_methods_supported": []string{"header"},
		})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"issuer":                           as,
			"authorization_endpoint":           as + "/oauth2/authorize",
			"token_endpoint":                   as + "/oauth2/token",
			"registration_endpoint":            as + "/connect/register",
			"code_challenge_methods_supported": []string{"S256"},
			"scopes_supported":                 []string{"openid", "mcp.tools", "offline_access"},
		})
	})
	mux.HandleFunc("/connect/register", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.registrered = body
		f.mu.Unlock()
		writeJSON(w, map[string]any{"client_id": "stride-client", "client_secret": ""})
	})
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.tokenForms = append(f.tokenForms, r.PostForm)
		fail := f.grantFails
		f.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, map[string]any{"error": "invalid_grant"})
			return
		}
		grant := r.PostForm.Get("grant_type")
		access := "access-for-" + grant
		refresh := "refresh-1"
		if grant == "refresh_token" {
			access = "access-refreshed"
			refresh = ""
		}
		writeJSON(w, map[string]any{
			"access_token":  access,
			"refresh_token": refresh,
			"token_type":    "Bearer",
			"expires_in":    3600,
		})
	})

	f.server = httptest.NewServer(mux)
	as = f.server.URL
	t.Cleanup(f.server.Close)
	return f
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// withRegion points the gateway at the fake server instead of a COROS host.
func withRegion(t *testing.T, endpoint string) {
	t.Helper()
	previous, ok := Regions["eu"]
	Regions["eu"] = endpoint
	t.Cleanup(func() {
		if ok {
			Regions["eu"] = previous
		} else {
			delete(Regions, "eu")
		}
	})
}

func TestAuthorizeDiscoversRegistersAndBuildsTheURL(t *testing.T) {
	as := newFakeAS(t)
	withRegion(t, as.server.URL+"/mcp")

	client := New(as.server.Client())
	auth, err := client.Authorize(context.Background(), OpenOptions{RedirectURL: "https://stride.example/api/coros/callback", Region: "eu"})
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}

	if auth.ClientID != "stride-client" || auth.TokenURL != as.server.URL+"/oauth2/token" {
		t.Fatalf("discovery/registration not used: %+v", auth)
	}
	parsed, err := url.Parse(auth.URL)
	if err != nil {
		t.Fatalf("authorize URL: %v", err)
	}
	q := parsed.Query()
	for key, want := range map[string]string{
		"response_type":         "code",
		"client_id":             "stride-client",
		"redirect_uri":          "https://stride.example/api/coros/callback",
		"code_challenge_method": "S256",
		"scope":                 "openid mcp.tools offline_access",
		"state":                 auth.State,
	} {
		if got := q.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if q.Get("code_challenge") == "" || q.Get("code_challenge") == auth.Verifier {
		t.Errorf("code_challenge must be the S256 hash of the verifier")
	}
	if q.Get("resource") != as.server.URL {
		t.Errorf("resource = %q, want the authorization server", q.Get("resource"))
	}

	// A public client: no secret, an authorization-code grant, PKCE only.
	if got := as.registrered["token_endpoint_auth_method"]; got != "none" {
		t.Errorf("registration auth method = %v, want none", got)
	}
	if uris, _ := as.registrered["redirect_uris"].([]any); len(uris) != 1 || uris[0] != "https://stride.example/api/coros/callback" {
		t.Errorf("registration redirect_uris = %v", as.registrered["redirect_uris"])
	}
}

func TestCompleteExchangesTheCodeOnce(t *testing.T) {
	as := newFakeAS(t)
	withRegion(t, as.server.URL+"/mcp")
	client := New(as.server.Client())

	raw, err := client.Begin(context.Background(), OpenOptions{RedirectURL: "https://stride.example/cb", Region: "eu"})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	state := mustQuery(t, raw).Get("state")

	tokens, err := client.Complete(context.Background(), state, "the-code")
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if tokens.AccessToken != "access-for-authorization_code" || tokens.RefreshToken != "refresh-1" {
		t.Fatalf("tokens = %+v", tokens)
	}
	if tokens.Region != "eu" || tokens.ClientID != "stride-client" {
		t.Errorf("tokens keep the region and the registered client: %+v", tokens)
	}
	if tokens.Expiry.Before(time.Now().Add(30 * time.Minute)) {
		t.Errorf("expiry not read from expires_in: %v", tokens.Expiry)
	}
	form := as.tokenForms[len(as.tokenForms)-1]
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "the-code" || form.Get("code_verifier") == "" {
		t.Errorf("token request = %v", form)
	}

	// A replayed callback must not authorise anything.
	if _, err := client.Complete(context.Background(), state, "the-code"); !errors.Is(err, ErrDenied) {
		t.Errorf("replayed state: %v, want ErrDenied", err)
	}
}

func TestCompleteRejectsAnUnknownState(t *testing.T) {
	as := newFakeAS(t)
	withRegion(t, as.server.URL+"/mcp")
	client := New(as.server.Client())

	if _, err := client.Complete(context.Background(), "never-issued", "code"); !errors.Is(err, ErrDenied) {
		t.Fatalf("unknown state: %v, want ErrDenied", err)
	}
}

func TestRefreshKeepsTheRefreshTokenAndTheClient(t *testing.T) {
	as := newFakeAS(t)
	withRegion(t, as.server.URL+"/mcp")
	client := New(as.server.Client())

	tokens := Tokens{
		AccessToken:  "old",
		RefreshToken: "refresh-1",
		ClientID:     "stride-client",
		TokenURL:     as.server.URL + "/oauth2/token",
		Region:       "eu",
		Expiry:       time.Now().Add(-time.Hour),
	}
	refreshed, err := client.Refresh(context.Background(), tokens)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if refreshed.AccessToken != "access-refreshed" {
		t.Errorf("access token not renewed: %+v", refreshed)
	}
	if refreshed.RefreshToken != "refresh-1" {
		t.Errorf("refresh token must be kept when the answer omits it: %+v", refreshed)
	}
	if refreshed.ClientID != "stride-client" || refreshed.TokenURL != tokens.TokenURL {
		t.Errorf("the refresh must reuse the issuing client: %+v", refreshed)
	}

	// A revoked grant is an expired authorization, not a COROS outage.
	as.grantFails = true
	if _, err := client.Refresh(context.Background(), tokens); !errors.Is(err, ErrExpired) {
		t.Fatalf("invalid_grant: %v, want ErrExpired", err)
	}
}

func TestAvailableRefreshesAnExpiredToken(t *testing.T) {
	as := newFakeAS(t)
	withRegion(t, as.server.URL+"/mcp")
	client := New(as.server.Client())

	if _, err := client.Available(context.Background(), Tokens{}); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("no tokens: %v, want ErrNotConnected", err)
	}

	status, err := client.Available(context.Background(), Tokens{
		AccessToken:  "old",
		RefreshToken: "refresh-1",
		ClientID:     "stride-client",
		TokenURL:     as.server.URL + "/oauth2/token",
		Expiry:       time.Now().Add(-time.Minute),
	})
	if err != nil || status.State != StateConnected {
		t.Fatalf("expired token not refreshed: %+v %v", status, err)
	}

	// Without a refresh token, an expired access token is a reconnect.
	status, err = client.Available(context.Background(), Tokens{AccessToken: "old", Expiry: time.Now().Add(-time.Minute)})
	if !errors.Is(err, ErrExpired) || status.State != StateExpired {
		t.Fatalf("expired without refresh: %+v %v", status, err)
	}
}

// TestCallSpeaksMCPOverHTTP drives the real SDK against an MCP server: the tool answer comes back
// and every request carries the bearer token.
func TestCallSpeaksMCPOverHTTP(t *testing.T) {
	var seen []string
	var mu sync.Mutex
	server := mcp.NewServer(&mcp.Implementation{Name: "coros-fake", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "querySportRecords", Description: "fake"},
		func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
			StartDate string `json:"startDate"`
		}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.TextContent{Text: "Sport Records — 2026-10-03 (1 records)\n1. Sport(9807) — 2026-10-03"},
			}}, nil, nil
		})

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(httpServer.Close)

	withRegion(t, httpServer.URL+"/mcp")
	client := New(httpServer.Client())

	text, _, err := client.Call(context.Background(), Tokens{AccessToken: "tok-123", Region: "eu"}, "querySportRecords", map[string]any{"startDate": "20261001"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !strings.Contains(text, "Sport(9807)") {
		t.Fatalf("unexpected answer: %q", text)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("no request reached the MCP server")
	}
	for _, header := range seen {
		if header != "Bearer tok-123" {
			t.Errorf("Authorization = %q, want the bearer token", header)
		}
	}
}

func mustQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return parsed.Query()
}
