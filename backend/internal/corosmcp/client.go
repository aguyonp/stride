package corosmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// pendingTTL is how long an unfinished sign-in stays valid. COROS has no notion of it; this mirrors
// the Garmin bridge: an abandoned sign-in simply starts over.
const pendingTTL = 10 * time.Minute

// pending is what the callback needs, kept in memory only (never written, never logged).
type pending struct {
	auth    PendingAuth
	expires time.Time
}

// Begin performs the authorization steps and returns the URL the user must open. The pending state
// is remembered for `pendingTTL`, keyed by its `state` parameter.
func (c *Client) Begin(ctx context.Context, opts OpenOptions) (string, error) {
	auth, err := c.Authorize(ctx, opts)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	if c.pendings == nil {
		c.pendings = map[string]pending{}
	}
	now := c.now()
	for key, p := range c.pendings { // prune expired entries on every begin
		if now.After(p.expires) {
			delete(c.pendings, key)
		}
	}
	c.pendings[auth.State] = pending{auth: auth, expires: now.Add(pendingTTL)}
	c.mu.Unlock()
	return auth.URL, nil
}

// Complete exchanges the callback code. A state that is unknown or expired is a refusal: a replayed
// callback must not be able to authorise anything.
func (c *Client) Complete(ctx context.Context, state, code string) (Tokens, error) {
	c.mu.Lock()
	p, ok := c.pendings[state]
	delete(c.pendings, state) // one-shot, whatever happens next
	c.mu.Unlock()
	if !ok || c.now().After(p.expires) {
		return Tokens{}, ErrDenied
	}
	return c.Exchange(ctx, p.auth, code)
}

// Call runs one MCP tool and returns its text answer (COROS documents most tools as text) together
// with the structured content when the server provides it.
func (c *Client) Call(ctx context.Context, tokens Tokens, tool string, args map[string]any) (string, json.RawMessage, error) {
	if tokens.AccessToken == "" {
		return "", nil, ErrNotConnected
	}
	endpoint, err := regionURL(tokens.Region)
	if err != nil {
		return "", nil, err
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "stride", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   endpoint,
		HTTPClient: c.bearer(tokens.AccessToken),
	}, nil)
	if err != nil {
		return "", nil, normalize(err)
	}
	defer session.Close()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", nil, normalize(err)
	}
	if result.IsError {
		var reason strings.Builder
		for _, content := range result.Content {
			if t, ok := content.(*mcp.TextContent); ok {
				reason.WriteString(t.Text)
			}
		}
		return "", nil, fmt.Errorf("%w: %s: %s", ErrUnavailable, tool, strings.TrimSpace(reason.String()))
	}
	var text strings.Builder
	for _, content := range result.Content {
		if t, ok := content.(*mcp.TextContent); ok && t.Text != "" {
			if text.Len() > 0 {
				text.WriteString("\n")
			}
			text.WriteString(t.Text)
		}
	}
	var structured json.RawMessage
	if result.StructuredContent != nil {
		if raw, err := json.Marshal(result.StructuredContent); err == nil {
			structured = raw
		}
	}
	if text.Len() == 0 && len(structured) == 0 {
		return "", nil, fmt.Errorf("%w: empty answer from %s", ErrUnavailable, tool)
	}
	return text.String(), structured, nil
}

// bearer returns an HTTP client that signs every request with the access token. The MCP transport
// follows redirects only within the same origin, so the token cannot leak to a third party.
func (c *Client) bearer(token string) *http.Client {
	base := c.HTTP
	if base == nil {
		base = http.DefaultClient
	}
	clone := *base
	transport := base.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	clone.Transport = bearerTransport{base: transport, token: token}
	return &clone
}

type bearerTransport struct {
	base  http.RoundTripper
	token string
}

func (t bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(clone)
}

// normalize turns a transport failure into a stable error: an expired token must read as such, not
// as "COROS is down".
func normalize(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized") || strings.Contains(msg, "invalid_token") {
		return errors.Join(ErrExpired, err)
	}
	return errors.Join(ErrUnavailable, err)
}
