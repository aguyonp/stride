package mcp_test

import (
	"context"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPPlatformSyncTool(t *testing.T) {
	h := newHarness(t)
	token := h.genToken(2)
	cs := h.connect(t, token, "")
	defer cs.Close()

	fixed := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC) // 08:00 Paris
	h.dom.Now = func() time.Time { return fixed }

	ctx := context.Background()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, tl := range tools.Tools {
		if tl.Name != "platform_sync" {
			continue
		}
		found = true
		schema := mustMap(t, tl.InputSchema)
		props, _ := schema["properties"].(map[string]any)
		if _, ok := props["force"]; !ok {
			t.Fatalf("platform_sync schema lacks force: %v", schema)
		}
	}
	if !found {
		t.Fatal("platform_sync missing from list-tools")
	}

	call := func(args any) map[string]any {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "platform_sync", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("platform_sync IsError: %v", res.Content)
		}
		return mustMap(t, res.StructuredContent)
	}

	// No provider connected: explicit error, no false freshness.
	out := call(struct{}{})
	if out["status"] != "error" || out["recoveryDate"] != "2026-12-17" {
		t.Fatalf("no provider: %v", out)
	}
	fr, _ := out["freshness"].(map[string]any)
	if fr["source"] != "platform_sync" {
		t.Fatalf("freshness: %v", out)
	}

	// Seed a connected provider without any network call: only SyncStatus is exercised here.
	// The real sync orchestration is covered by domainapi's platform sync tests.
	if _, err := h.st.DB.Exec(`INSERT INTO provider_connections (user_id, provider, status, secret_enc, last_sync_at, created_at, updated_at)
		VALUES (2, 'garmin', 'ok', X'01', ?, 1, 1)`, fixed.Add(-10*time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	out = call(struct{}{})
	if out["status"] != "already_fresh" || out["nextAllowedSyncAt"] != "2026-12-17T08:05:00+01:00" {
		t.Fatalf("already_fresh: %v", out)
	}
	fr, _ = out["freshness"].(map[string]any)
	if fr["updatedAt"] != "2026-12-17T07:50:00+01:00" || fr["previousUpdatedAt"] != fr["updatedAt"] {
		t.Fatalf("already_fresh freshness: %v", out)
	}

	// force inside the 5-minute hard window: rate_limited with the exact next allowed time.
	if _, err := h.st.DB.Exec(`UPDATE provider_connections SET last_sync_at = ? WHERE user_id = 2 AND provider = 'garmin'`,
		fixed.Add(-2*time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	out = call(map[string]any{"force": true})
	if out["status"] != "rate_limited" || out["nextAllowedSyncAt"] != "2026-12-17T08:03:00+01:00" {
		t.Fatalf("rate_limited: %v", out)
	}
}
