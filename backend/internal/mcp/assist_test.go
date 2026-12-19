package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"stride/internal/analysis"
	"stride/internal/domain"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type assistCaller struct {
	h   *harn
	cs  *mcpsdk.ClientSession
	ctx context.Context
}

func newAssistCaller(t *testing.T, user int) *assistCaller {
	t.Helper()
	h := newHarness(t)
	tok := h.genToken(user)
	cs := h.connect(t, tok, "")
	t.Cleanup(func() { cs.Close() })
	return &assistCaller{h: h, cs: cs, ctx: context.Background()}
}

func (a *assistCaller) call(name string, args any) map[string]any {
	a.h.t.Helper()
	res, err := a.cs.CallTool(a.ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		a.h.t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		b, _ := json.Marshal(res.Content)
		a.h.t.Fatalf("%s error: %s", name, b)
	}
	return mustMap(a.h.t, res.StructuredContent)
}

func (a *assistCaller) callErr(name string, args any) string {
	a.h.t.Helper()
	res, err := a.cs.CallTool(a.ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		a.h.t.Fatalf("%s protocol error: %v", name, err)
	}
	if !res.IsError {
		a.h.t.Fatalf("%s expected an error, got %+v", name, res.StructuredContent)
	}
	b, _ := json.Marshal(res.Content)
	return string(b)
}

func TestMCPAssistEndToEnd(t *testing.T) {
	a := newAssistCaller(t, 2)
	ctx := a.ctx
	uid := int64(2)
	today := time.Now().In(paris).Format("2006-01-02")
	future := time.Now().In(paris).AddDate(0, 0, 3).Format("2006-01-02")
	future2 := time.Now().In(paris).AddDate(0, 0, 4).Format("2006-01-02")

	// Existing health model: one tracked left knee zone, reused by feedback/pain mapping.
	if _, err := a.h.dom.PutHealthStatus(ctx, uid, domain.HealthStatusInput{Mode: domain.HealthTracking,
		Zones: []analysis.HealthZone{{Zone: analysis.ZoneKneePFPS, Side: analysis.SideLeft}}}); err != nil {
		t.Fatal(err)
	}
	sh, err := a.h.dom.CreateShoe(ctx, uid, []byte(`{"name":"Pegasus 41","type":"soft"}`))
	if err != nil {
		t.Fatal(err)
	}
	act, err := a.h.dom.CreateManualActivity(ctx, uid, []byte(fmt.Sprintf(`{"date":%q,"startTime":"08:00","sport":"run","title":"Footing test","distanceM":6000,"durationS":2100,"avgHR":142,"maxHR":160,"avgCadenceSpm":176,"elevLossM":35}`, today)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.h.st.DB.Exec(`UPDATE activities SET training_load = 55 WHERE id = ?`, act.ID); err != nil {
		t.Fatal(err)
	}

	// equipment_list and activity_equipment_set are idempotent and reuse shoe ownership.
	if m := a.call("equipment_list", map[string]any{}); len(m["items"].([]any)) != 1 {
		t.Fatalf("equipment_list: %v", m)
	}
	eq := a.call("activity_equipment_set", map[string]any{"activityId": act.ID, "shoeId": sh.ID})
	if eq["removed"] != false || eq["notes"].(map[string]any)["shoeId"] != float64(sh.ID) {
		t.Fatalf("activity_equipment_set: %v", eq)
	}
	eq2 := a.call("activity_equipment_set", map[string]any{"activityId": act.ID, "shoeId": sh.ID})
	if eq2["notes"].(map[string]any)["shoeId"] != float64(sh.ID) {
		t.Fatalf("activity_equipment_set idempotent: %v", eq2)
	}

	// plan_create then session_feedback reuses notes/pains/shoe and existing match.
	plan := a.call("plan_create", map[string]any{"date": today, "sport": "run", "title": "Footing planifié",
		"targetDurationS": 2400, "targetDistanceM": 7000, "targetCadenceSpm": 180, "instructions": "garde-fou: douleur <= 2"})
	planID := int64(plan["id"].(float64))
	fbArgs := map[string]any{"plannedId": planID, "activityId": act.ID, "status": "shortened", "painDuring": 4, "painNextMorning": 2,
		"rpe": 6, "shoeId": sh.ID, "note": "arrêté un peu avant", "tags": []string{"test"}}
	fb := a.call("session_feedback", fbArgs)
	if fb["status"] != "partial" || fb["notes"].(map[string]any)["feedbackStatus"] != "partial" {
		t.Fatalf("session_feedback: %v", fb)
	}
	// Idempotence: same call updates the same notes and body entries.
	fb2 := a.call("session_feedback", fbArgs)
	if fb2["status"] != "partial" || fb2["notes"].(map[string]any)["note"] != "arrêté un peu avant" {
		t.Fatalf("session_feedback idempotent: %v", fb2)
	}
	var bodyCount int
	if err := a.h.st.DB.QueryRow(`SELECT COUNT(*) FROM body_stress_entries WHERE user_id=? AND activity_id=?`, uid, act.ID).Scan(&bodyCount); err != nil || bodyCount != 1 {
		t.Fatalf("body entries after feedback: count=%d err=%v", bodyCount, err)
	}

	// session_review compares planned vs realized and includes feedback.
	rev := a.call("session_review", map[string]any{"plannedId": planID, "activityId": act.ID})
	if rev["metrics"].([]any) == nil || rev["feedback"].(map[string]any)["notes"].(map[string]any)["painDuring"] != float64(4) {
		t.Fatalf("session_review: %v", rev)
	}
	if len(rev["missing"].([]any)) == 0 {
		t.Fatalf("session_review should expose missing actual metrics: %v", rev["missing"])
	}

	// checkin_log: idempotent daily check-in + upsert of the tracked-zone pain.
	ciArgs := map[string]any{"date": today, "moment": "evening", "fatigue": 5, "sleepQuality": 7,
		"hiddenLoad": []string{"prolonged_sitting", "squatting"}, "note": "genou gauche calme",
		"pains": []map[string]any{{"zone": "knee_pfps", "side": "left", "painScore": 3, "coldNextDayScore": 2}}}
	ci := a.call("checkin_log", ciArgs)
	if ci["checkin"].(map[string]any)["moment"] != "evening" || len(ci["pains"].([]any)) != 1 {
		t.Fatalf("checkin_log: %v", ci)
	}
	ciArgs["note"] = "genou gauche calme, mise à jour"
	ciArgs["pains"] = []map[string]any{{"zone": "knee_pfps", "side": "left", "painScore": 4}}
	ci2 := a.call("checkin_log", ciArgs)
	if ci2["checkin"].(map[string]any)["note"] != "genou gauche calme, mise à jour" || len(ci2["pains"].([]any)) != 1 {
		t.Fatalf("checkin_log idempotent: %v", ci2)
	}
	if ci2["pains"].([]any)[0].(map[string]any)["painScore"] != float64(4) {
		t.Fatalf("checkin_log pain update: %v", ci2["pains"])
	}
	// The check-in is visible through the existing day tool.
	day := a.call("day", map[string]any{"date": today})
	if day["checkin"].(map[string]any)["note"] != "genou gauche calme, mise à jour" {
		t.Fatalf("day after checkin: %v", day["checkin"])
	}

	// constraint_log reuses calendar events and avoids exact duplicates.
	coArgs := map[string]any{"kind": "unavailable", "startDate": future, "endDate": future, "severity": 2,
		"context": "travel", "note": "voyage"}
	co1 := a.call("constraint_log", coArgs)
	co2 := a.call("constraint_log", coArgs)
	if co1["id"] != co2["id"] || co1["context"] != "travel" {
		t.Fatalf("constraint_log duplicate protection: %v / %v", co1, co2)
	}
	upd := a.call("constraint_log", map[string]any{"id": co1["id"], "note": "voyage reporté"})
	if upd["note"] != "voyage reporté" {
		t.Fatalf("constraint_log update: %v", upd)
	}

	// rehab_status aggregates health, pain, load, hidden load and planning.
	rs := a.call("rehab_status", map[string]any{"date": today})
	if rs["health"].(map[string]any)["mode"] != domain.HealthTracking || len(rs["recentSessions"].([]any)) != 1 {
		t.Fatalf("rehab_status: %v", rs)
	}
	if len(rs["hiddenLoad"].([]any)) != 1 || rs["recentLoad"].(map[string]any)["totalLoad"] == nil {
		t.Fatalf("rehab_status aggregates: %v", rs)
	}

	// trend: explicit gaps, no interpolation, pain series updated by check-in/feedback.
	tr := a.call("trend", map[string]any{"metric": "pain", "from": today, "to": future})
	if len(tr["points"].([]any)) != 1 || len(tr["missingDates"].([]any)) != 3 {
		t.Fatalf("trend: %v", tr)
	}
	_ = a.callErr("trend", map[string]any{"metric": "not-a-metric", "days": 7})

	// changes_since returns chronological events with opaque paginated cursors.
	ch := a.call("changes_since", map[string]any{"limit": 2})
	evs := ch["events"].([]any)
	if len(evs) != 2 || ch["hasMore"] != true || ch["nextCursor"] == "" {
		t.Fatalf("changes_since first page: %v", ch)
	}
	ch2 := a.call("changes_since", map[string]any{"limit": 200, "cursor": ch["nextCursor"]})
	if len(ch2["events"].([]any)) == 0 {
		t.Fatalf("changes_since next page: %v", ch2)
	}
	seen := map[string]bool{}
	for _, e := range append(evs, ch2["events"].([]any)...) {
		m := e.(map[string]any)
		key := fmt.Sprintf("%v|%v|%v", m["at"], m["kind"], m["id"])
		if seen[key] {
			t.Fatalf("changes_since duplicate %s", key)
		}
		seen[key] = true
	}
	filtered := a.call("changes_since", map[string]any{"limit": 200, "kinds": []string{"checkin"}})
	for _, e := range filtered["events"].([]any) {
		if e.(map[string]any)["kind"] != "checkin" {
			t.Fatalf("changes_since filter: %v", e)
		}
	}

	// weekly_review uses the existing week plan and daily views.
	wr := a.call("weekly_review", map[string]any{"date": today})
	if wr["weekStart"] == "" || len(wr["days"].([]any)) != 7 || wr["planned"].(float64) < 1 {
		t.Fatalf("weekly_review: %v", wr)
	}

	// plan_adjust_preview/apply: no write on preview, conflict protection and idempotency.
	p2 := a.call("plan_create", map[string]any{"date": future2, "sport": "run", "title": "Sortie à réduire", "targetDurationS": 3600, "targetDistanceM": 10000})
	p2ID := int64(p2["id"].(float64))
	prev := a.call("plan_adjust_preview", map[string]any{"operations": []map[string]any{
		{"type": "shift", "plannedId": planID, "days": 1},
		{"type": "reduce", "plannedId": p2ID, "percent": 25},
	}})
	tok, _ := prev["previewToken"].(string)
	if tok == "" || len(prev["changes"].([]any)) != 2 {
		t.Fatalf("plan_adjust_preview: %v", prev)
	}
	// Preview did not write.
	still := a.call("day", map[string]any{"date": today})
	found := false
	for _, p := range still["planned"].([]any) {
		if int64(p.(map[string]any)["id"].(float64)) == planID && p.(map[string]any)["date"] == today {
			found = true
		}
	}
	if !found {
		t.Fatalf("preview modified the plan")
	}
	ap := a.call("plan_adjust_apply", map[string]any{"previewToken": tok, "idempotencyKey": "apply-1"})
	if ap["applied"] != true || len(ap["sessions"].([]any)) != 2 {
		t.Fatalf("plan_adjust_apply: %v", ap)
	}
	ap2 := a.call("plan_adjust_apply", map[string]any{"previewToken": tok, "idempotencyKey": "apply-1"})
	if ap2["idempotent"] != true {
		t.Fatalf("plan_adjust_apply idempotency: %v", ap2)
	}
	// Replaying the same token without the idempotency key is rejected as a conflict.
	_ = a.callErr("plan_adjust_apply", map[string]any{"previewToken": tok, "idempotencyKey": "apply-2"})

	// Conflict when the session changes between preview and apply.
	prev2 := a.call("plan_adjust_preview", map[string]any{"operations": []map[string]any{
		{"type": "update", "plannedId": p2ID, "title": "Titre preview"},
	}})
	tok2 := prev2["previewToken"].(string)
	a.call("plan_update", map[string]any{"id": p2ID, "title": "Titre modifié entre-temps"})
	if msg := a.callErr("plan_adjust_apply", map[string]any{"previewToken": tok2}); msg == "" {
		t.Fatal("expected preview/apply conflict")
	}

	// Explicit errors: invalid date, unknown kind/id and malformed metric.
	_ = a.callErr("checkin_log", map[string]any{"date": "not-a-date"})
	_ = a.callErr("constraint_log", map[string]any{"kind": "unknown", "startDate": today})
	_ = a.callErr("session_review", map[string]any{"plannedId": 999999})
	_ = a.callErr("activity_equipment_set", map[string]any{"activityId": act.ID, "shoeId": 999999})

	// Isolation: another user's token cannot read or write user 2's data.
	b := &assistCaller{h: a.h, cs: a.h.connect(t, a.h.genToken(3), ""), ctx: context.Background()}
	t.Cleanup(func() { b.cs.Close() })
	_ = b.callErr("activity_equipment_set", map[string]any{"activityId": act.ID, "shoeId": sh.ID})
	_ = b.callErr("session_feedback", map[string]any{"activityId": act.ID, "status": "done"})
	_ = b.callErr("session_review", map[string]any{"activityId": act.ID})
	_ = b.callErr("plan_adjust_preview", map[string]any{"operations": []map[string]any{{"type": "delete", "plannedId": planID}}})
}

func TestMCPAssistConstraintContextExistingEventTool(t *testing.T) {
	a := newAssistCaller(t, 2)
	today := time.Now().In(paris).Format("2006-01-02")
	ev := a.call("event_create", map[string]any{"kind": "fatigue", "startDate": today, "context": "work", "note": "travaux"})
	if ev["context"] != "work" {
		t.Fatalf("event_create context: %v", ev)
	}
	ev2 := a.call("event_update", map[string]any{"id": ev["id"], "context": "travel"})
	if ev2["context"] != "travel" {
		t.Fatalf("event_update context: %v", ev2)
	}
}

func TestMCPPlannedSessionFeedbackWithoutActivity(t *testing.T) {
	a := newAssistCaller(t, 2)
	uid := int64(2)
	today := time.Now().In(paris).Format("2006-01-02")
	plan := a.call("plan_create", map[string]any{"date": today, "sport": "strength", "title": "Renfo SFP – Isométrie & Hanches", "targetDurationS": 900})
	id := int64(plan["id"].(float64))

	args := map[string]any{"plannedId": id, "status": "done", "painDuring": 0, "painCold": 0,
		"note": "Renfo terminé. Pont fessier unilatéral gauche dur, tremblements à la fin. Aucune douleur."}
	fb := a.call("session_feedback", args)
	notes, _ := fb["notes"].(map[string]any)
	planned, _ := fb["planned"].(map[string]any)
	if fb["status"] != "done" || notes["feedbackStatus"] != "done" || notes["painDuring"] != float64(0) ||
		notes["painCold"] != float64(0) || notes["note"] != args["note"] || planned["feedbackStatus"] != "done" ||
		planned["feedbackPainDuring"] != float64(0) || planned["feedbackPainCold"] != float64(0) {
		t.Fatalf("planned feedback without activity: %v", fb)
	}
	if m, _ := planned["match"].(map[string]any); m["status"] != "done" || m["activityId"] != nil {
		t.Fatalf("planned match after feedback: %v", planned["match"])
	}
	var acts, plans int
	if err := a.h.st.DB.QueryRow(`SELECT COUNT(*) FROM activities WHERE user_id=?`, uid).Scan(&acts); err != nil || acts != 0 {
		t.Fatalf("feedback must not create an artificial activity: count=%d err=%v", acts, err)
	}
	// Replaying the same feedback is idempotent and updates the same planned session.
	fb2 := a.call("session_feedback", args)
	if fb2["status"] != "done" || fb2["notes"].(map[string]any)["note"] != args["note"] {
		t.Fatalf("idempotent replay: %v", fb2)
	}
	if err := a.h.st.DB.QueryRow(`SELECT COUNT(*) FROM planned_sessions WHERE user_id=?`, uid).Scan(&plans); err != nil || plans != 1 {
		t.Fatalf("planned rows after replay: count=%d err=%v", plans, err)
	}

	// A later correction updates status and pain values in place.
	corr := a.call("session_feedback", map[string]any{"plannedId": id, "status": "partial", "painDuring": 1.5, "painCold": 2.5, "note": "Pont fessier gauche difficile, douleur légère à froid."})
	cn := corr["notes"].(map[string]any)
	cp := corr["planned"].(map[string]any)
	if corr["status"] != "partial" || cn["feedbackStatus"] != "partial" || cn["painDuring"] != 1.5 || cn["painCold"] != 2.5 ||
		cp["feedbackPainDuring"] != 1.5 || cp["feedbackPainCold"] != 2.5 || cp["match"].(map[string]any)["status"] != "partial" {
		t.Fatalf("planned feedback correction: %v", corr)
	}

	// session_review exposes the planned-only feedback.
	rev := a.call("session_review", map[string]any{"plannedId": id})
	rn, _ := rev["feedback"].(map[string]any)["notes"].(map[string]any)
	if rn["feedbackStatus"] != "partial" || rn["painDuring"] != 1.5 || rn["painCold"] != 2.5 || rn["note"] != "Pont fessier gauche difficile, douleur légère à froid." {
		t.Fatalf("session_review planned feedback: %v", rev)
	}

	// planning / day view expose the effective status and planned feedback values.
	day := a.call("day", map[string]any{"date": today})
	found := false
	for _, raw := range day["planned"].([]any) {
		p := raw.(map[string]any)
		if int64(p["id"].(float64)) != id {
			continue
		}
		found = true
		if p["feedbackStatus"] != "partial" || p["feedbackPainDuring"] != 1.5 || p["feedbackPainCold"] != 2.5 || p["match"].(map[string]any)["status"] != "partial" {
			t.Fatalf("day planned feedback readback: %v", p)
		}
	}
	if !found {
		t.Fatalf("planned session missing from day: %v", day["planned"])
	}

	// rehab_status keeps the planned session once with its feedback.
	rs := a.call("rehab_status", map[string]any{"date": today})
	seen := 0
	for _, raw := range rs["todayPlanned"].([]any) {
		p := raw.(map[string]any)
		if int64(p["id"].(float64)) != id {
			continue
		}
		seen++
		if p["feedbackStatus"] != "partial" || p["feedbackPainDuring"] != 1.5 || p["feedbackPainCold"] != 2.5 {
			t.Fatalf("rehab_status planned feedback: %v", p)
		}
	}
	if seen != 1 {
		t.Fatalf("rehab_status planned session seen %d times: %v", seen, rs["todayPlanned"])
	}

	// Weekly views count the planned session once and expose the same feedback.
	wr := a.call("weekly_review", map[string]any{"date": today})
	wrSeen := 0
	for _, rawDay := range wr["days"].([]any) {
		for _, raw := range rawDay.(map[string]any)["planned"].([]any) {
			p := raw.(map[string]any)
			if int64(p["id"].(float64)) != id {
				continue
			}
			wrSeen++
			if p["feedbackStatus"] != "partial" || p["feedbackPainDuring"] != 1.5 || p["feedbackPainCold"] != 2.5 || p["match"].(map[string]any)["status"] != "partial" {
				t.Fatalf("weekly_review planned feedback: %v", p)
			}
		}
	}
	if wrSeen != 1 || wr["done"].(float64)+wr["partial"].(float64) != 1 {
		t.Fatalf("weekly_review count: seen=%d done=%v partial=%v planned=%v", wrSeen, wr["done"], wr["partial"], wr["planned"])
	}

	// Invalid values and unknown ids fail without partial writes.
	if msg := a.callErr("session_feedback", map[string]any{"plannedId": id, "status": "done", "painDuring": 11}); !strings.Contains(msg, "painDuring") && !strings.Contains(msg, "douleur") {
		t.Fatalf("invalid pain error not explicit: %s", msg)
	}
	afterBad := a.call("session_review", map[string]any{"plannedId": id})
	if afterBad["feedback"].(map[string]any)["notes"].(map[string]any)["painDuring"] != 1.5 {
		t.Fatalf("invalid feedback partially wrote: %v", afterBad)
	}
	_ = a.callErr("session_feedback", map[string]any{"plannedId": int64(999999), "status": "done"})
	_ = a.callErr("session_feedback", map[string]any{"status": "done"})
}

func TestMCPPlannedFeedbackWithLinkedActivityKeepsMatch(t *testing.T) {
	a := newAssistCaller(t, 2)
	uid := int64(2)
	today := time.Now().In(paris).Format("2006-01-02")
	act, err := a.h.dom.CreateManualActivity(context.Background(), uid, []byte(fmt.Sprintf(`{"date":%q,"startTime":"08:00","sport":"run","title":"Footing lié","distanceM":3000,"durationS":1200}`, today)))
	if err != nil {
		t.Fatal(err)
	}
	plan := a.call("plan_create", map[string]any{"date": today, "sport": "run", "title": "Footing lié", "targetDurationS": 1200, "targetDistanceM": 3000})
	id := int64(plan["id"].(float64))
	_ = a.call("session_feedback", map[string]any{"plannedId": id, "activityId": act.ID, "status": "done", "painDuring": 2, "note": "les deux"})
	fb := a.call("session_feedback", map[string]any{"plannedId": id, "painDuring": 1.5, "note": "retour via planifié uniquement"})
	planned := fb["planned"].(map[string]any)
	match := planned["match"].(map[string]any)
	notes := fb["notes"].(map[string]any)
	if fb["activityId"] != float64(act.ID) || match["activityId"] != float64(act.ID) || match["status"] != "done" ||
		notes["painDuring"] != 1.5 || notes["note"] != "retour via planifié uniquement" {
		t.Fatalf("planned-only feedback on linked session lost the link or metrics: %v", fb)
	}
	if activity := fb["activity"].(map[string]any); activity["distanceM"] != float64(3000) || activity["durationS"] != float64(1200) {
		t.Fatalf("activity metrics changed: %v", activity)
	}
	var acts int
	if err := a.h.st.DB.QueryRow(`SELECT COUNT(*) FROM activities WHERE user_id=?`, uid).Scan(&acts); err != nil || acts != 1 {
		t.Fatalf("activities after linked feedback: count=%d err=%v", acts, err)
	}
}
