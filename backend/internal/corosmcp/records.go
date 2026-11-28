package corosmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Reading COROS is deliberately tolerant. The MCP tools document their answers as prose (a table of
// activities, a paragraph of recovery values) and may add structured content; both are accepted,
// because the exact shape can only be confirmed on a real account (issue #154). Anything that does
// not parse is reported, never silently dropped: the caller shows « 0 jour lu » rather than a
// convincing empty screen.

// ActivityFile is one activity file COROS offers for download.
type ActivityFile struct {
	URL     string
	LabelID string
	Start   time.Time
}

// urlPattern finds the signed download links COROS returns, in text as well as in JSON.
var urlPattern = regexp.MustCompile(`https://[^\s"'<>\\)]+`)

// ActivityFiles asks COROS for the FIT files of a date window. FIT is the source of truth for an
// activity: it goes straight to the existing importer, so nothing depends on parsing a prose table.
func (c *Client) ActivityFiles(ctx context.Context, tokens Tokens, from, to time.Time) ([]ActivityFile, error) {
	text, structured, err := c.Call(ctx, tokens, "queryActivityFitFileDownloadUrls", map[string]any{
		"startDate": from.Format("20060102"),
		"endDate":   to.Format("20060102"),
	})
	if err != nil {
		return nil, err
	}
	files := filesFrom(structured, text)
	if len(files) == 0 {
		// The other tool returns the files themselves; a client that cannot read blobs still gets
		// the same identifiers, and its answer is scanned for links as well.
		text, structured, err = c.Call(ctx, tokens, "downloadActivityFitFiles", map[string]any{
			"startDate": from.Format("20060102"),
			"endDate":   to.Format("20060102"),
			"limit":     10,
		})
		if err != nil {
			return nil, err
		}
		files = filesFrom(structured, text)
	}
	return files, nil
}

// filesFrom extracts the links of an answer, structured first, then from the text.
func filesFrom(structured json.RawMessage, text string) []ActivityFile {
	seen := map[string]bool{}
	var out []ActivityFile
	push := func(u, label string, start time.Time) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, ActivityFile{URL: u, LabelID: label, Start: start})
	}

	if len(structured) > 0 {
		var walk func(v any)
		walk = func(v any) {
			switch node := v.(type) {
			case map[string]any:
				label, _ := node["labelId"].(string)
				if label == "" {
					label, _ = node["labelID"].(string)
				}
				start := parseStart(node["startTime"])
				for key, value := range node {
					if s, ok := value.(string); ok && urlPattern.MatchString(s) && strings.Contains(key, "url") {
						push(urlPattern.FindString(s), label, start)
					}
				}
				for _, value := range node {
					walk(value)
				}
			case []any:
				for _, item := range node {
					walk(item)
				}
			}
		}
		var decoded any
		if err := json.Unmarshal(structured, &decoded); err == nil {
			walk(decoded)
		}
	}

	for _, link := range urlPattern.FindAllString(text, -1) {
		clean := strings.TrimRight(link, ".,)")
		if strings.Contains(clean, ".fit") || strings.Contains(clean, "fit") {
			push(clean, "", time.Time{})
		}
	}
	return out
}

// parseStart reads the timestamps COROS uses (unix seconds, or an ISO day).
func parseStart(v any) time.Time {
	switch value := v.(type) {
	case float64:
		return time.Unix(int64(value), 0).UTC()
	case string:
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02", "20060102"} {
			if t, err := time.Parse(layout, value); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}

// dayPatterns locate a date in a text answer: « 2026-10-03 », « 2026/10/03 » or « 20261003 ».
var dayPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`),
	regexp.MustCompile(`\b(\d{4})/(\d{2})/(\d{2})\b`),
}

// numberAfter returns the first number following one of the labels, on the same line or the next
// value of a « Label: value » pair.
func numberAfter(text string, labels ...string) (float64, bool) {
	for _, label := range labels {
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(label) + `[^0-9\-]{0,24}(-?\d+(?:[.,]\d+)?)`)
		if m := re.FindStringSubmatch(text); len(m) == 2 {
			if v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64); err == nil {
				return v, true
			}
		}
	}
	return 0, false
}

// dateOf returns the day a block of text belongs to.
func dateOf(block string) (time.Time, bool) {
	for _, re := range dayPatterns {
		if m := re.FindStringSubmatch(block); len(m) == 4 {
			if t, err := time.Parse("2006-01-02", m[1]+"-"+m[2]+"-"+m[3]); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// splitDays cuts a text answer into « one day » blocks: a line carrying a date starts a block, the
// following lines belong to it.
func splitDays(text string) []struct {
	Day   time.Time
	Lines []string
} {
	var blocks []struct {
		Day   time.Time
		Lines []string
	}
	for _, line := range strings.Split(text, "\n") {
		if day, ok := dateOf(line); ok {
			blocks = append(blocks, struct {
				Day   time.Time
				Lines []string
			}{Day: day, Lines: []string{line}})
			continue
		}
		if len(blocks) > 0 {
			blocks[len(blocks)-1].Lines = append(blocks[len(blocks)-1].Lines, line)
		}
	}
	return blocks
}

// Account asks COROS for the profile name, used to label the connection. Any failure is silent:
// the interface then shows « COROS » instead of a name.
func (c *Client) Account(ctx context.Context, tokens Tokens) (string, error) {
	text, structured, err := c.Call(ctx, tokens, "queryUserInfo", nil)
	if err != nil {
		return "", err
	}
	if len(structured) > 0 {
		var decoded map[string]any
		if err := json.Unmarshal(structured, &decoded); err == nil {
			for _, key := range []string{"name", "nickname", "nickName", "userName"} {
				if value, ok := decoded[key].(string); ok && value != "" {
					return value, nil
				}
			}
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if value, ok := numberAfter(line, "unused"); ok { // keep the import used without a bad match
			_ = value
		}
		if idx := strings.Index(strings.ToLower(line), "name:"); idx >= 0 {
			if name := strings.TrimSpace(line[idx+len("name:"):]); name != "" {
				return name, nil
			}
		}
	}
	return "", nil
}

// Wellness reads the recovery tools and merges them by day. A tool that fails does not lose the
// others: the caller gets what was read plus the list of failures.
func (c *Client) Wellness(ctx context.Context, tokens Tokens, from, to time.Time) ([]Wellness, []error) {
	var errs []error
	args := map[string]any{"startDate": from.Format("20060102"), "endDate": to.Format("20060102")}

	type tool struct {
		name   string
		labels []string
		apply  func(*Wellness, float64)
	}
	tools := []tool{
		{"querySleepHrv", []string{"HRV", "hrv"}, func(w *Wellness, v float64) { w.HRV = v }},
		{"queryRestingHeartRate", []string{"Resting heart rate", "Resting HR", "RHR", "repos"}, func(w *Wellness, v float64) { w.RestingHR = int(v) }},
	}

	byDay := map[string]*Wellness{}
	touch := func(day time.Time) *Wellness {
		key := day.Format("2006-01-02")
		if w, ok := byDay[key]; ok {
			return w
		}
		w := &Wellness{Day: day}
		byDay[key] = w
		return w
	}

	for _, t := range tools {
		text, _, err := c.Call(ctx, tokens, t.name, args)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.name, err))
			continue
		}
		for _, block := range splitDays(text) {
			joined := strings.Join(block.Lines, "\n")
			value, ok := numberAfter(joined, t.labels...)
			if !ok {
				continue
			}
			w := touch(block.Day)
			w.Raw = strings.TrimSpace(joined)
			t.apply(w, value)
		}
	}

	// Sleep and recovery scores come from the daily health tool, which groups several metrics.
	if text, _, err := c.Call(ctx, tokens, "queryDailyHealthData", args); err != nil {
		errs = append(errs, fmt.Errorf("queryDailyHealthData: %w", err))
	} else {
		for _, block := range splitDays(text) {
			joined := strings.Join(block.Lines, "\n")
			w := touch(block.Day)
			w.Raw = strings.TrimSpace(joined)
			if v, ok := numberAfter(joined, "Sleep score", "Score de sommeil"); ok {
				w.SleepScore = int(v)
			}
			if v, ok := numberAfter(joined, "Recovery", "Récupération", "Recovery rate"); ok {
				w.RecoveryPct = int(v)
			}
			if v, ok := numberAfter(joined, "Sleep duration", "Durée de sommeil", "Sleep time"); ok {
				w.SleepS = int(v * 60) // documented in minutes
			}
			if w.HRV == 0 && w.RestingHR == 0 && w.SleepScore == 0 && w.SleepS == 0 {
				delete(byDay, block.Day.Format("2006-01-02"))
			}
		}
	}

	out := make([]Wellness, 0, len(byDay))
	for _, w := range byDay {
		out = append(out, *w)
	}
	sortWellness(out)
	return out, errs
}

func sortWellness(rows []Wellness) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && rows[j].Day.Before(rows[j-1].Day); j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
	}
}
