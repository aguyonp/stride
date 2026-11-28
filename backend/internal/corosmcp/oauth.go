package corosmcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Discovery is the subset of the COROS authorization-server metadata this gateway uses.
type Discovery struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RegistrationEndpoint  string `json:"registration_endpoint"`
}

// protectedResource is the RFC 9728 document COROS serves next to its MCP endpoint.
type protectedResource struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
}

// OpenOptions are what the caller decides: where the browser goes back to, and which region.
type OpenOptions struct {
	// RedirectURL is Stride's callback, e.g. https://stride.example/api/coros/callback.
	RedirectURL string
	// Region is one of the keys of Regions ("eu" by default).
	Region string
}

// Authorize performs discovery, registers Stride as a public client (dynamic client registration,
// PKCE S256) and returns the URL the user must open. Nothing is persisted here: the pending state
// lives in memory for the duration of the sign-in.
func (c *Client) Authorize(ctx context.Context, opts OpenOptions) (PendingAuth, error) {
	endpoint, err := regionURL(opts.Region)
	if err != nil {
		return PendingAuth{}, err
	}
	if opts.RedirectURL == "" {
		return PendingAuth{}, fmt.Errorf("%w: redirect URL missing", ErrUnavailable)
	}
	if opts.Region == "" {
		opts.Region = "eu"
	}

	disco, resource, err := c.discover(ctx, endpoint)
	if err != nil {
		return PendingAuth{}, err
	}

	verifier, challenge, err := pkce()
	if err != nil {
		return PendingAuth{}, err
	}
	state, err := randomString(24)
	if err != nil {
		return PendingAuth{}, err
	}

	clientID, clientSecret, err := c.register(ctx, disco, opts.RedirectURL)
	if err != nil {
		return PendingAuth{}, err
	}

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", opts.RedirectURL)
	q.Set("scope", strings.Join(defaultScopes, " "))
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("resource", resource)

	return PendingAuth{
		URL:           disco.AuthorizationEndpoint + "?" + q.Encode(),
		State:         state,
		Verifier:      verifier,
		ClientID:      clientID,
		ClientSecret:  clientSecret,
		TokenURL:      disco.TokenEndpoint,
		RedirectURL:   opts.RedirectURL,
		Region:        opts.Region,
		Resource:      resource,
		Authorization: disco.AuthorizationEndpoint,
	}, nil
}

// discover walks the two well-known documents COROS publishes: the resource metadata next to the
// MCP endpoint (which names the authorization server) and that server's own metadata.
func (c *Client) discover(ctx context.Context, endpoint string) (Discovery, string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return Discovery{}, "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	origin := u.Scheme + "://" + u.Host

	var res protectedResource
	// The resource path is part of the well-known URL when the server follows RFC 9728 strictly;
	// COROS answers at the origin, so both are tried.
	candidates := []string{
		origin + "/.well-known/oauth-protected-resource" + strings.TrimSuffix(u.Path, "/"),
		origin + "/.well-known/oauth-protected-resource",
	}
	var lastErr error
	for _, candidate := range candidates {
		if err := c.getJSON(ctx, candidate, &res); err != nil {
			lastErr = err
			continue
		}
		if len(res.AuthorizationServers) > 0 {
			break
		}
	}
	if len(res.AuthorizationServers) == 0 {
		return Discovery{}, "", fmt.Errorf("%w: %v", ErrUnavailable, lastErr)
	}

	as := strings.TrimSuffix(res.AuthorizationServers[0], "/")
	var disco Discovery
	if err := c.getJSON(ctx, as+"/.well-known/oauth-authorization-server", &disco); err != nil {
		return Discovery{}, "", err
	}
	if disco.AuthorizationEndpoint == "" || disco.TokenEndpoint == "" {
		return Discovery{}, "", fmt.Errorf("%w: authorization server metadata incomplete", ErrUnavailable)
	}
	resource := res.Resource
	if resource == "" {
		resource = origin
	}
	return disco, resource, nil
}

// register creates a public client (RFC 7591). COROS requires no application: this is how every MCP
// client identifies itself.
func (c *Client) register(ctx context.Context, disco Discovery, redirect string) (string, string, error) {
	if disco.RegistrationEndpoint == "" {
		return "", "", fmt.Errorf("%w: no registration endpoint", ErrUnavailable)
	}
	body := map[string]any{
		"client_name":                "Stride",
		"redirect_uris":              []string{redirect},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"scope":                      strings.Join(defaultScopes, " "),
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, disco.RegistrationEndpoint, strings.NewReader(string(payload)))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return "", "", fmt.Errorf("%w: registration HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	var out struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.ClientID == "" {
		return "", "", fmt.Errorf("%w: registration answer unreadable", ErrUnavailable)
	}
	return out.ClientID, out.ClientSecret, nil
}

// Exchange turns the authorization code into tokens.
func (c *Client) Exchange(ctx context.Context, pending PendingAuth, code string) (Tokens, error) {
	if code == "" {
		return Tokens{}, ErrDenied
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", pending.RedirectURL)
	form.Set("client_id", pending.ClientID)
	form.Set("code_verifier", pending.Verifier)
	form.Set("resource", pending.Resource)

	tokens, err := c.tokenRequest(ctx, pending.TokenURL, form, pending.ClientID, pending.ClientSecret)
	if err != nil {
		return Tokens{}, err
	}
	tokens.Region = pending.Region
	return tokens, nil
}

// Refresh renews an expired access token. COROS refresh tokens live 180 days; a refusal means the
// user has to authorize again (ErrExpired).
func (c *Client) Refresh(ctx context.Context, tokens Tokens) (Tokens, error) {
	if tokens.RefreshToken == "" {
		return Tokens{}, ErrExpired
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", tokens.RefreshToken)
	form.Set("client_id", tokens.ClientID)

	refreshed, err := c.tokenRequest(ctx, tokens.TokenURL, form, tokens.ClientID, tokens.ClientSecret)
	if err != nil {
		return Tokens{}, errors.Join(ErrExpired, err)
	}
	refreshed.Region = tokens.Region
	// A refresh answer may omit the refresh token: keep the previous one.
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = tokens.RefreshToken
	}
	return refreshed, nil
}

func (c *Client) tokenRequest(ctx context.Context, endpoint string, form url.Values, clientID, clientSecret string) (Tokens, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Tokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if clientSecret != "" {
		req.SetBasicAuth(url.QueryEscape(clientID), url.QueryEscape(clientSecret))
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Tokens{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
		// invalid_grant: the code was reused or expired, the refresh token was revoked.
		var oauthErr struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &oauthErr)
		if oauthErr.Error == "invalid_grant" || oauthErr.Error == "invalid_client" {
			return Tokens{}, ErrExpired
		}
		return Tokens{}, ErrDenied
	}
	if resp.StatusCode/100 != 2 {
		return Tokens{}, fmt.Errorf("%w: token HTTP %d", ErrUnavailable, resp.StatusCode)
	}

	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		TokenType    string `json:"token_type"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		return Tokens{}, fmt.Errorf("%w: token answer unreadable", ErrUnavailable)
	}
	tokens := Tokens{
		AccessToken:  out.AccessToken,
		RefreshToken: out.RefreshToken,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		TokenURL:     endpoint,
	}
	if out.ExpiresIn > 0 {
		tokens.Expiry = c.now().Add(time.Duration(out.ExpiresIn) * time.Second)
	}
	return tokens, nil
}

func (c *Client) getJSON(ctx context.Context, target string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%w: HTTP %d on %s", ErrUnavailable, resp.StatusCode, target)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return nil
}

// pkce returns a verifier and its S256 challenge.
func pkce() (string, string, error) {
	verifier, err := randomString(48)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

func randomString(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
