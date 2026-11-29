// Package corosmcp reads COROS activities and recovery data through the official COROS MCP server
// (SPEC §25, issue #154).
//
// COROS publishes an MCP endpoint with **no partnership, no application and no approval**: the
// client implements OAuth 2.0 itself (dynamic client registration + PKCE, discovery through
// `/.well-known/oauth-protected-resource`), which is exactly what this package does. The package is
// isolated on purpose:
//
//   - no import of `domain`, `store` or `workout` — the caller maps records onto its own tables;
//   - one narrow surface (Authorize, Exchange, Refresh, Records, Wellness) and its own HTTP client;
//   - deleting this package, its routes and its tokens removes the integration entirely.
//
// Access tokens live 30 days, refresh tokens 180 days, and COROS has **no webhook**: the caller
// polls. Nothing here is stored: tokens leave as a DTO and the caller seals them.
package corosmcp

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

// States exposed to the interface. They are stable codes: the interface localizes them.
const (
	StateDisconnected = "disconnected"
	StateConnected    = "connected"
	StateExpired      = "expired"
)

var (
	// ErrNotConnected means no tokens are stored for this user.
	ErrNotConnected = errors.New("coros mcp: compte COROS non connecté")
	// ErrExpired means the tokens no longer work and no refresh could save them.
	ErrExpired = errors.New("coros mcp: autorisation COROS expirée, reconnectez le compte")
	// ErrDenied is an explicit refusal at the authorization step.
	ErrDenied = errors.New("coros mcp: autorisation refusée")
	// ErrUnavailable is a discovery, registration or transport failure: COROS answered something
	// the gateway does not understand, or nothing at all.
	ErrUnavailable = errors.New("coros mcp: service COROS injoignable")
	// ErrNoRegion means the requested region is not one of the four COROS endpoints.
	ErrNoRegion = errors.New("coros mcp: région COROS inconnue")
)

// Regions are the four MCP endpoints COROS publishes, keyed by the account region.
var Regions = map[string]string{
	"global": "https://mcp.coros.com/mcp",
	"eu":     "https://mcpeu.coros.com/mcp",
	"us":     "https://mcpus.coros.com/mcp",
	"cn":     "https://mcpcn.coros.com/mcp",
}

// Scopes the COROS authorization server advertises for MCP access.
var defaultScopes = []string{"openid", "mcp.tools", "offline_access"}

// Tokens is what the caller seals and hands back on every call. There is no password anywhere:
// COROS authorizes through its own page, Stride only receives tokens.
type Tokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Expiry       time.Time `json:"expiry"`
	// ClientID and ClientSecret come from dynamic client registration and are bound to the tokens:
	// a refresh is only accepted by the server that issued them.
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	TokenURL     string `json:"token_url"`
	Region       string `json:"region"`
}

// Valid reports whether the access token can still be used at `now` (with a minute of slack).
func (t Tokens) Valid(now time.Time) bool {
	return t.AccessToken != "" && (t.Expiry.IsZero() || now.Add(time.Minute).Before(t.Expiry))
}

// PendingAuth is one in-flight authorization: the URL to send the user to, and what the callback
// needs to complete it. It is held in memory only — an interrupted sign-in simply starts over.
type PendingAuth struct {
	URL           string
	State         string
	Verifier      string
	ClientID      string
	ClientSecret  string
	TokenURL      string
	RedirectURL   string
	Region        string
	Resource      string
	Authorization string // authorization endpoint, kept for the tests and the log line
}

// Record is one activity as COROS lists it. Only the fields the importer needs are mapped here; the
// raw tool answer stays available to the caller through Raw for anything device-specific.
type Record struct {
	LabelID   string
	SportType int
	Sport     string
	Start     time.Time
	DurationS int
	DistanceM float64
	AvgHR     int
	ElevGainM float64
	Location  string
	Raw       string
}

// Wellness is one day of recovery data: HRV, sleep and resting heart rate.
type Wellness struct {
	Day         time.Time
	HRV         float64
	RestingHR   int
	SleepS      int
	SleepScore  int
	RecoveryPct int
	Raw         string
}

// Client talks to one COROS region. The HTTP client is injected so the tests run against httptest
// and never reach COROS.
type Client struct {
	HTTP *http.Client
	// Now is injectable for the expiry tests.
	Now func() time.Time

	// mu guards the sign-ins in flight; the whole package shares one client.
	mu       sync.Mutex
	pendings map[string]pending
}

// New returns a client with the given HTTP client (nil means http.DefaultClient).
func New(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{HTTP: httpClient, Now: time.Now}
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// regionURL resolves a region key to its MCP endpoint.
func regionURL(region string) (string, error) {
	if region == "" {
		region = "eu"
	}
	u, ok := Regions[region]
	if !ok {
		return "", ErrNoRegion
	}
	return u, nil
}

// Status is what the interface shows for one user.
type Status struct {
	State     string
	Region    string
	LastSync  time.Time
	ExpiresAt time.Time
}

// Available reports whether the tokens still authorise a call.
func (c *Client) Available(ctx context.Context, tokens Tokens) (Status, error) {
	if tokens.AccessToken == "" {
		return Status{State: StateDisconnected}, ErrNotConnected
	}
	if tokens.Valid(c.now()) {
		return Status{State: StateConnected, Region: tokens.Region, ExpiresAt: tokens.Expiry}, nil
	}
	if tokens.RefreshToken == "" {
		return Status{State: StateExpired, Region: tokens.Region, ExpiresAt: tokens.Expiry}, ErrExpired
	}
	refreshed, err := c.Refresh(ctx, tokens)
	if err != nil {
		return Status{State: StateExpired, Region: tokens.Region, ExpiresAt: tokens.Expiry}, errors.Join(ErrExpired, err)
	}
	_ = refreshed
	return Status{State: StateConnected, Region: tokens.Region, ExpiresAt: refreshed.Expiry}, nil
}
