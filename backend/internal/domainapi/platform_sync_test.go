package domainapi_test

import (
	"context"
	"errors"
	"testing"
	"time"
)

func countSyncJobs(t *testing.T, e *env2) int {
	t.Helper()
	var n int
	if err := e.st.DB.QueryRow(`SELECT COUNT(*) FROM async_jobs WHERE user_id = 1 AND kind = 'sync.provider'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPlatformSyncFullLifecycle(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if err := e.svc.OnUserCreated(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()

	// Move the clock forward so the refreshed cache timestamp is provably newer than the
	// initial sync, then make the last platform sync older than the 15-minute window.
	clock := time.Now().Add(time.Minute)
	e.svc.Now = func() time.Time { return clock }
	stale := clock.Add(-20 * time.Minute).Unix()
	if _, err := e.st.DB.Exec(`UPDATE provider_connections SET last_sync_at = ? WHERE user_id = 1 AND provider = 'garmin'`, stale); err != nil {
		t.Fatal(err)
	}
	beforeJobs := countSyncJobs(t, e)
	res, err := e.svc.PlatformSync(ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "synced" {
		t.Fatalf("status = %q, want synced: %+v", res.Status, res)
	}
	today := clock.In(paris).Format("2006-01-02")
	if res.RecoveryDate != today {
		t.Fatalf("recoveryDate = %q, want %q", res.RecoveryDate, today)
	}
	if res.Freshness.Source != "platform_sync" {
		t.Fatalf("freshness source = %q", res.Freshness.Source)
	}
	prev := time.Unix(stale, 0).In(paris).Format(time.RFC3339)
	if res.Freshness.PreviousUpdatedAt != prev {
		t.Fatalf("previousUpdatedAt = %q, want %q", res.Freshness.PreviousUpdatedAt, prev)
	}
	if res.Freshness.UpdatedAt == "" || res.Freshness.UpdatedAt == prev {
		t.Fatalf("updatedAt did not advance: %+v", res.Freshness)
	}
	if res.NextAllowedSyncAt == nil {
		t.Fatal("nextAllowedSyncAt missing after a real sync")
	}
	if got := countSyncJobs(t, e); got != beforeJobs+1 {
		t.Fatalf("sync jobs = %d, want %d", got, beforeJobs+1)
	}

	// Immediate second call: already_fresh and no new platform sync job.
	again, err := e.svc.PlatformSync(ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != "already_fresh" || again.Freshness.UpdatedAt != res.Freshness.UpdatedAt {
		t.Fatalf("second call = %+v", again)
	}
	if got := countSyncJobs(t, e); got != beforeJobs+1 {
		t.Fatalf("second call enqueued a sync: %d jobs", got)
	}

	// force inside the hard 5-minute minimum: rate_limited with nextAllowedSyncAt.
	forced, err := e.svc.PlatformSync(ctx, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	if forced.Status != "rate_limited" || forced.NextAllowedSyncAt == nil {
		t.Fatalf("force inside hard window = %+v", forced)
	}

	// The day read right after a successful sync returns that same day.
	day, err := e.svc.DayView(ctx, 1, res.RecoveryDate)
	if err != nil {
		t.Fatal(err)
	}
	if day.Date != res.RecoveryDate {
		t.Fatalf("day view date = %q, want %q", day.Date, res.RecoveryDate)
	}
	// The global sync must also refresh the day's cached wellness so day.freshness.updatedAt
	// follows the sync instead of staying on the previous cache entry.
	syncAt, _ := time.Parse(time.RFC3339, res.Freshness.UpdatedAt)
	dayAt, err := time.Parse(time.RFC3339, day.Freshness.UpdatedAt)
	if err != nil {
		t.Fatalf("day freshness timestamp %q: %v", day.Freshness.UpdatedAt, err)
	}
	if !dayAt.Equal(syncAt) {
		t.Fatalf("day freshness = %s (%s), want sync time %s", day.Freshness.UpdatedAt, day.Freshness.Source, res.Freshness.UpdatedAt)
	}
}

func TestPlatformSyncSourceFailure(t *testing.T) {
	t.Run("single failing source is an explicit error", func(t *testing.T) {
		e := setup(t)
		ctx := context.Background()
		if err := e.svc.OnUserCreated(ctx, 1, true); err != nil {
			t.Fatal(err)
		}
		e.svc.Wait()
		if _, err := e.st.DB.Exec(`UPDATE provider_connections SET last_sync_at = ? WHERE user_id = 1 AND provider = 'garmin'`, time.Now().Add(-20*time.Minute).Unix()); err != nil {
			t.Fatal(err)
		}
		e.fx.failList.Store(true)
		res, err := e.svc.PlatformSync(ctx, 1, false)
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != "error" {
			t.Fatalf("status = %q, want error: %+v", res.Status, res)
		}
		if len(res.Sources) != 1 || res.Sources[0].Name != "garmin" || res.Sources[0].Status != "error" || res.Sources[0].Error == nil {
			t.Fatalf("sources = %+v", res.Sources)
		}
		// No source advanced: freshness stays exactly where it was.
		if res.Freshness.UpdatedAt != res.Freshness.PreviousUpdatedAt {
			t.Fatalf("false freshness on error: %+v", res.Freshness)
		}
	})

	t.Run("one source failing while another succeeds is partial", func(t *testing.T) {
		e := setup(t)
		ctx := context.Background()
		if err := e.svc.OnUserCreated(ctx, 1, true); err != nil {
			t.Fatal(err)
		}
		e.svc.Wait()
		connectStrava(t, e, 1)
		e.svc.Wait()

		e.fs.listErr = errors.New("strava upstream failure")
		if _, err := e.st.DB.Exec(`UPDATE provider_connections SET last_sync_at = ? WHERE user_id = 1`, time.Now().Add(-20*time.Minute).Unix()); err != nil {
			t.Fatal(err)
		}
		future := time.Now().Add(20 * time.Minute)
		e.svc.Now = func() time.Time { return future }
		res, err := e.svc.PlatformSync(ctx, 1, false)
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != "partial" {
			t.Fatalf("status = %q, want partial: %+v", res.Status, res)
		}
		byName := map[string]string{}
		for _, s := range res.Sources {
			byName[s.Name] = s.Status
		}
		if byName["garmin"] != "synced" || byName["strava"] != "error" {
			t.Fatalf("sources = %+v", res.Sources)
		}
		if res.Freshness.UpdatedAt == res.Freshness.PreviousUpdatedAt {
			t.Fatalf("freshness did not advance for the successful source: %+v", res.Freshness)
		}
	})
}
