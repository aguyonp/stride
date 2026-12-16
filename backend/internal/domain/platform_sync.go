package domain

import (
	"context"
	"errors"
	"fmt"
	"time"

	"stride/internal/frfmt"
	"stride/internal/queue"
	"stride/internal/view"
)

const (
	platformSyncFreshFor = 15 * time.Minute
	platformSyncHardMin  = 5 * time.Minute
	platformSyncWait     = 25 * time.Second
)

var (
	errPlatformSyncPending = errors.New("platform sync still running")
	errPlatformSyncFailed  = errors.New("platform sync failed")
)

// PlatformSync exposes the platform's own full sync (the same orchestration as POST /api/sync)
// to MCP callers, waits for its outcome and reports proven freshness. It never runs a separate
// Garmin-only path and never reports "synced" before the shared sync job has completed.
func (s *Services) PlatformSync(ctx context.Context, uid int64, force bool) (*view.PlatformSyncResult, error) {
	p, err := s.profile(ctx, uid)
	if err != nil {
		return nil, err
	}
	loc := s.location(p)
	lang := s.lang(ctx, p)
	started := s.now()
	before, err := s.SyncStatus(ctx, uid)
	if err != nil {
		return nil, err
	}
	previous := before.LastSyncAt
	if before.Providers.Garmin == nil && before.Providers.Strava == nil {
		return s.platformSyncResult(lang, "error", started, before, before, platformMsg(lang, "no_provider"), loc, s.today(p)), nil
	}
	if !before.Running && before.CooldownUntil != nil {
		return s.platformSyncResult(lang, "rate_limited", started, before, before, platformMsg(lang, "rate_limited"), loc, s.today(p)), nil
	}
	lastAt := parsePlatformTime(previous)
	now := s.now()
	if !lastAt.IsZero() && !before.Running {
		if force {
			if now.Before(lastAt.Add(platformSyncHardMin)) {
				return s.platformSyncResult(lang, "rate_limited", started, before, before, platformMsg(lang, "rate_limited"), loc, s.today(p)), nil
			}
		} else if now.Before(lastAt.Add(platformSyncFreshFor)) {
			return s.platformSyncResult(lang, "already_fresh", started, before, before, platformMsg(lang, "already_fresh"), loc, s.today(p)), nil
		}
	}

	// Same entry point as the web app: POST /api/sync. It enqueues the shared sync.provider job
	// (or returns the already-running job), so locks, provider limits and downstream work are
	// exactly those of the platform.
	st, err := s.Sync(ctx, uid)
	if err != nil {
		return nil, err
	}
	if st.JobID == nil || !st.Running {
		return s.platformSyncResult(lang, "error", started, before, st, platformMsg(lang, "not_started"), loc, s.today(p)), nil
	}

	waitErr := s.waitPlatformSyncJob(ctx, uid, *st.JobID)
	if waitErr != nil && !errors.Is(waitErr, errPlatformSyncPending) && !errors.Is(waitErr, errPlatformSyncFailed) {
		return nil, waitErr
	}
	after, err := s.SyncStatus(ctx, uid)
	if err != nil {
		return nil, err
	}
	status := platformSyncStatus(waitErr == nil, errors.Is(waitErr, errPlatformSyncFailed), errors.Is(waitErr, errPlatformSyncPending), before, after)
	msg := platformMsg(lang, status)
	if errors.Is(waitErr, errPlatformSyncPending) {
		msg = platformMsg(lang, "pending")
	}
	return s.platformSyncResult(lang, status, started, before, after, msg, loc, s.today(p)), nil
}

func (s *Services) waitPlatformSyncJob(ctx context.Context, uid int64, jobID string) error {
	timer := time.NewTimer(platformSyncWait)
	defer timer.Stop()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		js, err := s.queue.GetJob(ctx, uid, jobID)
		if err == nil {
			switch js.State {
			case queue.StateCompleted:
				return nil
			case queue.StateFailed:
				return errPlatformSyncFailed
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errPlatformSyncPending
		case <-ticker.C:
		}
	}
}

func platformSyncStatus(completed, failed, pending bool, before, after *view.SyncStatus) string {
	if pending {
		return "error"
	}
	changed, anyErr := false, false
	for _, pair := range [][2]*view.ProviderSync{
		{before.Providers.Garmin, after.Providers.Garmin},
		{before.Providers.Strava, after.Providers.Strava},
	} {
		if pair[1] == nil {
			continue
		}
		if pair[1].Error != nil {
			anyErr = true
		}
		if pair[0] == nil || !samePlatformTime(pair[0].LastSyncAt, pair[1].LastSyncAt) {
			changed = true
		}
	}
	if failed || anyErr {
		if changed {
			return "partial"
		}
		return "error"
	}
	if completed {
		return "synced"
	}
	return "error"
}

func (s *Services) platformSyncResult(lang frfmt.Lang, status string, started time.Time, before, after *view.SyncStatus, msg string, loc *time.Location, today string) *view.PlatformSyncResult {
	finished := s.now()
	prev := localPlatformTime(before.LastSyncAt, loc)
	updated := localPlatformTime(after.LastSyncAt, loc)
	sources := make([]view.PlatformSyncSource, 0, 2)
	for _, p := range []struct {
		name       string
		before, in *view.ProviderSync
	}{
		{"garmin", before.Providers.Garmin, after.Providers.Garmin},
		{"strava", before.Providers.Strava, after.Providers.Strava},
	} {
		if p.in == nil {
			continue
		}
		src := view.PlatformSyncSource{Name: p.name, UpdatedAt: localPlatformTimePtr(p.in.LastSyncAt, loc)}
		switch {
		case p.in.Error != nil:
			src.Status = "error"
			src.Error = p.in.Error
		case p.before == nil || !samePlatformTime(p.before.LastSyncAt, p.in.LastSyncAt):
			src.Status = "synced"
		default:
			src.Status = "unchanged"
		}
		sources = append(sources, src)
	}
	last := parsePlatformTime(after.LastSyncAt)
	if last.IsZero() {
		last = parsePlatformTime(before.LastSyncAt)
	}
	var next *string
	shift := platformSyncFreshFor
	switch status {
	case "rate_limited":
		shift = platformSyncHardMin
		if c := parsePlatformTime(before.CooldownUntil); !c.IsZero() {
			last, shift = c, 0
		}
	case "error":
		shift = 0
	}
	if !last.IsZero() && shift > 0 {
		n := last.Add(shift).In(loc).Format(time.RFC3339)
		next = &n
	}
	return &view.PlatformSyncResult{
		Status:     status,
		StartedAt:  started.In(loc).Format(time.RFC3339),
		FinishedAt: finished.In(loc).Format(time.RFC3339),
		Freshness: view.PlatformSyncFresh{
			Source:            "platform_sync",
			UpdatedAt:         updated,
			PreviousUpdatedAt: prev,
		},
		RecoveryDate:      today,
		Sources:           sources,
		NextAllowedSyncAt: next,
		Message:           msg,
	}
}

func platformMsg(lang frfmt.Lang, key string) string {
	fr := lang == frfmt.FR
	switch key {
	case "no_provider":
		if fr {
			return "Aucune source connectée : impossible de vérifier la fraîcheur des données."
		}
		return "No provider connected: cannot verify data freshness."
	case "already_fresh":
		if fr {
			return "Les données de la plateforme sont déjà fraîches."
		}
		return "Platform data is already fresh."
	case "rate_limited":
		if fr {
			return "Synchronisation trop récente : réessayez après nextAllowedSyncAt."
		}
		return "Sync is too recent: retry after nextAllowedSyncAt."
	case "not_started":
		if fr {
			return "La synchronisation complète n'a pas pu démarrer."
		}
		return "The platform sync could not start."
	case "pending":
		if fr {
			return "Synchronisation encore en cours : relancez platform_sync pour rejoindre son résultat."
		}
		return "Sync still running: call platform_sync again to join its result."
	case "partial":
		if fr {
			return "Synchronisation partielle : au moins une source a échoué."
		}
		return "Partial sync: at least one source failed."
	case "error":
		if fr {
			return "Synchronisation complète impossible : aucune source n'a été mise à jour."
		}
		return "Platform sync failed: no source was updated."
	case "synced":
		if fr {
			return "Synchronisation complète de la plateforme terminée."
		}
		return "Platform full sync complete."
	}
	return fmt.Sprintf("platform_sync: %s", key)
}

func parsePlatformTime(v *string) time.Time {
	if v == nil || *v == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, *v)
	if err != nil {
		return time.Time{}
	}
	return t
}

func localPlatformTime(v *string, loc *time.Location) string {
	t := parsePlatformTime(v)
	if t.IsZero() {
		return ""
	}
	return t.In(loc).Format(time.RFC3339)
}

func localPlatformTimePtr(v *string, loc *time.Location) *string {
	s := localPlatformTime(v, loc)
	if s == "" {
		return nil
	}
	return &s
}

func samePlatformTime(a, b *string) bool {
	ta, tb := parsePlatformTime(a), parsePlatformTime(b)
	if ta.IsZero() && tb.IsZero() {
		return true
	}
	return ta.Equal(tb)
}
