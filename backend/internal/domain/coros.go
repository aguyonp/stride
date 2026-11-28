package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"stride/internal/corosmcp"
)

// COROS through its official MCP server (SPEC §25, issue #154).
//
// No partnership and no application: COROS's MCP endpoint authorizes any client that implements
// OAuth 2.0, which is what `internal/corosmcp` does. This file is the seam between that gateway and
// Stride: it keeps the tokens sealed, turns a sync into imports, and answers the interface.
//
// Activities arrive as **FIT files**, reusing the importer every other source already feeds: the
// COROS tools document their list as prose, so nothing here parses a table. Recovery data is not
// wired yet — the next tranche of #154, once a real account can confirm the shapes.

const (
	corosProvider = "coros"
	// corosMaxFile caps one download: the importer refuses anything bigger anyway.
	corosMaxFile = MaxImportBytes
	// corosDays is the default window of a first sync.
	corosDays = 30
)

// CorosStatus is what the settings card shows. `State` is a stable code the interface localizes.
type CorosStatus struct {
	State     string     `json:"state"`
	Account   string     `json:"account,omitempty"`
	LastSync  *time.Time `json:"lastSync,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	LastError string     `json:"lastError,omitempty"`
	Available bool       `json:"available"`
}

// CorosSyncResult reports one synchronisation, so the interface can say what happened.
type CorosSyncResult struct {
	Imported int      `json:"imported"`
	Files    int      `json:"files"`
	Failures []string `json:"failures,omitempty"`
	Message  string   `json:"message"`
}

// SetCoros installs the gateway (§25). Called once at boot; nil leaves the feature absent.
func (s *Services) SetCoros(client *corosmcp.Client) { s.coros = client }

// CorosAvailable reports whether the gateway is installed.
func (s *Services) CorosAvailable() bool { return s.coros != nil }

// corosTokens loads and decrypts the stored tokens.
func (s *Services) corosTokens(ctx context.Context, uid int64) (*corosmcp.Tokens, error) {
	blob, err := s.deps.Store.CorosTokens(ctx, uid)
	if err != nil {
		return nil, err
	}
	if len(blob) == 0 {
		return nil, corosmcp.ErrNotConnected
	}
	plain, err := s.open(corosProvider, uid, "token", blob)
	if err != nil {
		return nil, err
	}
	var tokens corosmcp.Tokens
	if err := json.Unmarshal([]byte(plain), &tokens); err != nil {
		// An unreadable blob is a disconnected account, not an error for the user.
		return nil, corosmcp.ErrNotConnected
	}
	return &tokens, nil
}

// saveCoros seals the tokens. Nothing else about the account is stored: no password, no e-mail.
func (s *Services) saveCoros(ctx context.Context, uid int64, tokens corosmcp.Tokens, account string) error {
	raw, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	sealed, err := s.seal(corosProvider, uid, "token", string(raw))
	if err != nil {
		return err
	}
	return s.deps.Store.SaveCorosTokens(ctx, uid, sealed, account, s.now())
}

// CorosStatus answers the state of the account without any network call: an access token that has
// expired is reported as `expired` and the interface offers « Reconnecter ».
func (s *Services) CorosStatus(ctx context.Context, uid int64) CorosStatus {
	st := CorosStatus{State: corosmcp.StateDisconnected, Available: s.CorosAvailable()}
	if !st.Available {
		return st
	}
	account, syncedAt, lastError, ok := s.deps.Store.CorosRow(ctx, uid)
	if !ok {
		return st
	}
	st.Account = account
	st.LastError = lastError
	if !syncedAt.IsZero() {
		st.LastSync = &syncedAt
	}
	tokens, err := s.corosTokens(ctx, uid)
	if err != nil {
		return st
	}
	if tokens.Valid(s.now()) {
		st.State = corosmcp.StateConnected
	} else {
		st.State = corosmcp.StateExpired
	}
	if !tokens.Expiry.IsZero() {
		st.ExpiresAt = &tokens.Expiry
	}
	return st
}

// CorosBegin returns the COROS authorization URL. The pending state lives in the gateway's memory:
// an interrupted sign-in leaves nothing behind.
func (s *Services) CorosBegin(ctx context.Context, uid int64) (string, error) {
	if s.coros == nil {
		return "", corosmcp.ErrNotConnected
	}
	return s.coros.Begin(ctx, corosmcp.OpenOptions{
		RedirectURL: s.deps.Env.PublicURL + "/api/integrations/coros/callback",
		Region:      "eu",
	})
}

// CorosComplete exchanges the callback code and stores the tokens.
func (s *Services) CorosComplete(ctx context.Context, uid int64, state, code string) error {
	if s.coros == nil {
		return corosmcp.ErrNotConnected
	}
	tokens, err := s.coros.Complete(ctx, state, code)
	if err != nil {
		return err
	}
	account := "COROS"
	if name, err := s.coros.Account(ctx, tokens); err == nil && name != "" {
		account = name
	}
	return s.saveCoros(ctx, uid, tokens, account)
}

// CorosSync downloads the FIT files of the window and imports them. A file that fails does not stop
// the others; the result names each failure.
func (s *Services) CorosSync(ctx context.Context, uid int64, days int) (CorosSyncResult, error) {
	var result CorosSyncResult
	if s.coros == nil {
		return result, corosmcp.ErrNotConnected
	}
	if days <= 0 {
		days = corosDays
	}
	tokens, err := s.corosTokens(ctx, uid)
	if err != nil {
		return result, err
	}
	if !tokens.Valid(s.now()) {
		refreshed, err := s.coros.Refresh(ctx, *tokens)
		if err != nil {
			_ = s.deps.Store.CorosNote(ctx, uid, "session COROS expirée", s.now())
			return result, corosmcp.ErrExpired
		}
		if err := s.saveCoros(ctx, uid, refreshed, ""); err != nil {
			return result, err
		}
		tokens = &refreshed
	}

	to := s.now()
	from := to.AddDate(0, 0, -days)
	files, err := s.coros.ActivityFiles(ctx, *tokens, from, to)
	if err != nil {
		_ = s.deps.Store.CorosNote(ctx, uid, corosMessage(err), s.now())
		return result, err
	}
	result.Files = len(files)
	for _, file := range files {
		data, err := s.fetchCorosFile(ctx, file.URL)
		if err != nil {
			result.Failures = append(result.Failures, fmt.Sprintf("fichier %s : %v", shortName(file.URL), err))
			continue
		}
		name := "coros-" + file.Start.Format("2006-01-02") + ".fit"
		if file.Start.IsZero() {
			name = "coros-" + shortName(file.LabelID) + ".fit"
		}
		if _, err := s.ImportFile(ctx, uid, name, data, false); err != nil {
			result.Failures = append(result.Failures, fmt.Sprintf("%s : %v", name, err))
			continue
		}
		result.Imported++
	}
	_ = s.deps.Store.TouchCoros(ctx, uid, s.now())

	switch {
	case result.Files == 0:
		result.Message = "aucune activité COROS sur la période"
	case result.Imported == 0:
		result.Message = "aucune activité importée"
	default:
		result.Message = fmt.Sprintf("%d activité(s) importée(s)", result.Imported)
	}
	return result, nil
}

// CorosDisconnect forgets the account: the row and its sealed tokens are deleted.
func (s *Services) CorosDisconnect(ctx context.Context, uid int64) error {
	return s.deps.Store.DeleteCorosTokens(ctx, uid)
}

// fetchCorosFile downloads one FIT file, capped and with a deadline: a signed link from COROS is a
// plain HTTPS GET.
func (s *Services) fetchCorosFile(ctx context.Context, link string) ([]byte, error) {
	if !strings.HasPrefix(link, "https://") {
		return nil, errors.New("lien COROS refusé")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, corosMaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > corosMaxFile {
		return nil, errors.New("fichier trop volumineux")
	}
	return data, nil
}

// corosMessage turns a gateway failure into the sentence stored for the interface.
func corosMessage(err error) string {
	switch {
	case errors.Is(err, corosmcp.ErrExpired):
		return "session COROS expirée"
	case errors.Is(err, corosmcp.ErrUnavailable):
		return "service COROS injoignable"
	default:
		return "synchronisation COROS impossible"
	}
}

func shortName(s string) string {
	if i := strings.LastIndexAny(s, "/?"); i >= 0 && i+1 < len(s) {
		s = s[i+1:]
	}
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}
