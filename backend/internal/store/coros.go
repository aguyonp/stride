package store

import (
	"context"
	"database/sql"
	"time"
)

// COROS MCP tokens (SPEC §25, issue #154). They live in their own `provider_connections` row, so a
// decommission is « delete the row » and a Garmin connection is never touched.
func (s *Store) CorosTokens(ctx context.Context, userID int64) ([]byte, error) {
	var blob []byte
	err := s.R.QueryRowContext(ctx, `SELECT token_enc FROM provider_connections WHERE user_id = ? AND provider = 'coros'`, userID).Scan(&blob)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return blob, nil
}

// SaveCorosTokens upserts the sealed blob; the presence of the row is the user switch.
func (s *Store) SaveCorosTokens(ctx context.Context, userID int64, sealed []byte, account string, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO provider_connections (user_id, provider, status, display_name, token_enc, created_at, updated_at)
		VALUES (?, 'coros', 'ok', ?, ?, ?, ?)
		ON CONFLICT(user_id, provider) DO UPDATE SET status = 'ok', display_name = excluded.display_name,
			token_enc = excluded.token_enc, last_error = NULL, last_error_at = NULL, updated_at = excluded.updated_at`,
		userID, account, sealed, now.Unix(), now.Unix())
	return err
}

// TouchCoros records a successful sync without rewriting the tokens.
func (s *Store) TouchCoros(ctx context.Context, userID int64, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE provider_connections SET updated_at = ?, last_error = NULL, last_error_at = NULL WHERE user_id = ? AND provider = 'coros'`, now.Unix(), userID)
	return err
}

// CorosNote stores the last failure, so the interface can explain a silent sync.
func (s *Store) CorosNote(ctx context.Context, userID int64, message string, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE provider_connections SET last_error = ?, last_error_at = ? WHERE user_id = ? AND provider = 'coros'`, message, now.Unix(), userID)
	return err
}

// DeleteCorosTokens removes the row: the account is disconnected and its tokens are gone.
func (s *Store) DeleteCorosTokens(ctx context.Context, userID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM provider_connections WHERE user_id = ? AND provider = 'coros'`, userID)
	return err
}

// CorosRow reports the connected account, when it last synced and the last failure. `ok` is false
// when nothing is stored.
func (s *Store) CorosRow(ctx context.Context, userID int64) (account string, syncedAt time.Time, lastError string, ok bool) {
	var display sql.NullString
	var updated, errored sql.NullInt64
	var errText sql.NullString
	err := s.R.QueryRowContext(ctx, `SELECT display_name, updated_at, last_error_at, last_error FROM provider_connections WHERE user_id = ? AND provider = 'coros'`, userID).
		Scan(&display, &updated, &errored, &errText)
	if err != nil {
		return "", time.Time{}, "", false
	}
	if updated.Valid {
		syncedAt = time.Unix(updated.Int64, 0)
	}
	if errText.Valid {
		lastError = errText.String
	}
	return display.String, syncedAt, lastError, true
}
