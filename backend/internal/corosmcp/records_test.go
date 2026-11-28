package corosmcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// toolAnswer is what a fake COROS tool returns: the documented prose, structured content, or an
// error (a refused call).
type toolAnswer struct {
	text       string
	structured any
	fail       bool
}

// fakeCOROS mounts one MCP server whose tools answer the given map. Tools that are not listed
// answer an empty text, like a COROS tool with nothing to report.
func fakeCOROS(t *testing.T, answers map[string]toolAnswer) {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "coros-fake", Version: "1"}, nil)
	for name, answer := range answers {
		name, answer := name, answer
		mcp.AddTool(server, &mcp.Tool{Name: name, Description: "fake"},
			func(ctx context.Context, _ *mcp.CallToolRequest, _ map[string]any) (*mcp.CallToolResult, any, error) {
				if answer.fail {
					return nil, nil, errors.New("refused")
				}
				result := &mcp.CallToolResult{}
				if answer.text != "" {
					result.Content = []mcp.Content{&mcp.TextContent{Text: answer.text}}
				}
				if answer.structured != nil {
					result.StructuredContent = answer.structured
				}
				return result, nil, nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	withRegion(t, srv.URL+"/mcp")
}

func TestActivityFilesReadsLinksFromTheTextAnswer(t *testing.T) {
	fakeCOROS(t, map[string]toolAnswer{
		"queryActivityFitFileDownloadUrls": {text: "FIT files — 2026-10-03\n1. Sport(9807) — 2026-10-03\n   Download: https://files.coros.com/a.fit?token=x\n2. Sport(9807) — 2026-10-04\n   Download: https://files.coros.com/b.fit?token=y"},
	})

	client := New(http.DefaultClient)
	files, err := client.ActivityFiles(context.Background(), Tokens{AccessToken: "tok", Region: "eu"}, time.Now().AddDate(0, 0, -7), time.Now())
	if err != nil {
		t.Fatalf("activity files: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %d, want 2 (%+v)", len(files), files)
	}
	if files[0].URL != "https://files.coros.com/a.fit?token=x" {
		t.Errorf("first URL = %q", files[0].URL)
	}
}

func TestActivityFilesFallsBackToTheDownloadTool(t *testing.T) {
	fakeCOROS(t, map[string]toolAnswer{
		"queryActivityFitFileDownloadUrls": {text: "No file available."},
		"downloadActivityFitFiles": {structured: map[string]any{
			"files": []any{map[string]any{"labelId": "abc", "url": "https://files.coros.com/c.fit", "startTime": float64(1759500000)}},
		}},
	})

	files, err := New(http.DefaultClient).ActivityFiles(context.Background(), Tokens{AccessToken: "tok", Region: "eu"}, time.Now().AddDate(0, 0, -30), time.Now())
	if err != nil {
		t.Fatalf("activity files: %v", err)
	}
	if len(files) != 1 || files[0].LabelID != "abc" || files[0].URL == "" {
		t.Fatalf("structured answer not read: %+v", files)
	}
	if files[0].Start.IsZero() {
		t.Errorf("start time not read from the structured content")
	}
}

func TestWellnessMergesTheToolsByDay(t *testing.T) {
	fakeCOROS(t, map[string]toolAnswer{
		"querySleepHrv":         {text: "Sleep HRV\n2026-10-02\nHRV: 68 ms\nSleep score: 82\n\n2026-10-03\nHRV: 71 ms\nSleep score: 79"},
		"queryRestingHeartRate": {text: "Resting heart rate\n2026-10-02 — Resting heart rate: 47 bpm\n2026-10-03 — Resting heart rate: 49 bpm"},
		"queryDailyHealthData":  {text: "Daily health\n2026-10-03\nSleep duration: 452 min\nRecovery rate: 76 %"},
	})

	rows, errs := New(http.DefaultClient).Wellness(context.Background(), Tokens{AccessToken: "tok", Region: "eu"}, time.Now().AddDate(0, 0, -7), time.Now())
	if len(errs) > 0 {
		t.Fatalf("unexpected failures: %v", errs)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (%+v)", len(rows), rows)
	}
	// Sorted by day, oldest first, and each tool landed on its own day.
	first, second := rows[0], rows[1]
	if first.Day.Format("2006-01-02") != "2026-10-02" || second.Day.Format("2006-01-02") != "2026-10-03" {
		t.Fatalf("days = %s, %s", first.Day, second.Day)
	}
	if first.HRV != 68 || first.RestingHR != 47 {
		t.Errorf("first day = %+v", first)
	}
	if second.HRV != 71 || second.RestingHR != 49 {
		t.Errorf("second day = %+v", second)
	}
	if second.SleepS != 452*60 || second.RecoveryPct != 76 {
		t.Errorf("daily health not merged into the second day: %+v", second)
	}
}

func TestWellnessKeepsWhatItReadWhenAToolFails(t *testing.T) {
	fakeCOROS(t, map[string]toolAnswer{
		"querySleepHrv":         {text: "2026-10-03\nHRV: 70 ms"},
		"queryRestingHeartRate": {fail: true},
		"queryDailyHealthData":  {text: "2026-10-03\nSleep score: 80"},
	})

	rows, errs := New(http.DefaultClient).Wellness(context.Background(), Tokens{AccessToken: "tok", Region: "eu"}, time.Now().AddDate(0, 0, -7), time.Now())
	if len(errs) != 1 {
		t.Fatalf("errs = %v, want one failure", errs)
	}
	if len(rows) != 1 || rows[0].HRV != 70 || rows[0].SleepScore != 80 {
		t.Fatalf("partial answer not kept: %+v", rows)
	}
}
