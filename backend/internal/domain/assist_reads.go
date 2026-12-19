package domain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"stride/internal/analysis"
	"stride/internal/athlete"
	"stride/internal/view"
)

func ptrF64(v float64) *float64 { return &v }

func mergeUnique(in []string, add ...string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in)+len(add))
	for _, s := range append(append([]string{}, in...), add...) {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func dateSpan(from, to string) ([]string, error) {
	if !athlete.ValidDate(from) || !athlete.ValidDate(to) {
		return nil, badRequest("Dates attendues au format AAAA-MM-JJ.")
	}
	if to < from {
		return nil, badRequest("to doit être ≥ from.")
	}
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return nil, badRequest("Date invalide.")
	}
	end, err := time.Parse("2006-01-02", to)
	if err != nil {
		return nil, badRequest("Date invalide.")
	}
	days := int(end.Sub(start).Hours()/24) + 1
	if days > 366 {
		return nil, badRequest("Plage maximale de 366 jours pour une tendance.")
	}
	out := make([]string, 0, days)
	for i := 0; i < days; i++ {
		out = append(out, start.AddDate(0, 0, i).Format("2006-01-02"))
	}
	return out, nil
}

// RehabStatus aggregates existing recovery, pain, load, check-in and plan data for a rehab decision.
func (s *Services) RehabStatus(ctx context.Context, uid int64, date string) (*view.RehabStatus, error) {
	p, err := s.profile(ctx, uid)
	if err != nil {
		return nil, err
	}
	if date == "" {
		date = s.today(p)
	}
	if !athlete.ValidDate(date) {
		return nil, badRequest("Date invalide (format AAAA-MM-JJ attendu).")
	}
	dv, err := s.DayView(ctx, uid, date)
	if err != nil {
		return nil, err
	}
	hs, err := s.HealthStatus(ctx, uid)
	if err != nil {
		return nil, err
	}
	bm, err := s.BodyMap(ctx, uid, 30, "")
	if err != nil {
		return nil, err
	}
	out := &view.RehabStatus{
		Date: date, GeneratedAt: s.now().Format(time.RFC3339), Freshness: dv.Freshness,
		Health:   view.RehabHealth{Mode: hs.Mode, Zones: hs.Zones, FocusArea: hs.FocusArea, UpdatedAt: hs.UpdatedAt},
		Recovery: dv.Recovery, Readiness: dv.Readiness, Alerts: nonNilAlerts(dv.Alerts),
		Checkin: dv.Checkin, BodyZones: bm.Zones, RecentPain: []analysis.BodyStressEntry{},
		RecentSessions: []view.RehabSession{}, HiddenLoad: []view.HiddenLoadDay{},
		TodayPlanned: dv.Planned, Missing: []string{},
	}
	if out.Checkin == nil {
		out.Missing = append(out.Missing, "daily_checkin: no check-in for date")
	}
	if dv.Recovery == nil {
		out.Missing = append(out.Missing, "recovery: no wellness/recovery data for date")
	}
	if len(hs.Zones) == 0 {
		out.Missing = append(out.Missing, "health: no tracked zone")
	}
	if len(bm.Entries) == 0 {
		out.Missing = append(out.Missing, "pain: no body-stress entry in the last 30 days")
	}
	// Recent pain entries (newest first, bounded).
	for i := len(bm.Entries) - 1; i >= 0 && len(out.RecentPain) < 20; i-- {
		out.RecentPain = append(out.RecentPain, bm.Entries[i])
	}
	// Last 14 days sessions with notes and pain feedback.
	since := analysis.DateAdd(date, -13)
	rows, err := s.activitiesBetween(ctx, uid, since, date)
	if err != nil {
		return nil, err
	}
	if len(rows) > 8 {
		rows = rows[len(rows)-8:]
	}
	sums, err := s.summaries(ctx, uid, rows)
	if err != nil {
		return nil, err
	}
	aids := make([]int64, 0, len(rows))
	for _, r := range rows {
		aids = append(aids, r.ID)
	}
	notes, err := s.repo().Notes(ctx, uid, aids)
	if err != nil {
		return nil, err
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		rs := view.RehabSession{Activity: sums[i], Notes: notes[r.ID], Load: r.Load}
		out.RecentSessions = append(out.RecentSessions, rs)
	}
	if len(out.RecentSessions) == 0 {
		out.Missing = append(out.Missing, "sessions: no activity in the last 14 days")
	}
	// Recent load from the existing load-ratio computation.
	loadRows, err := s.activitiesBetween(ctx, uid, analysis.DateAdd(date, -27), date)
	if err != nil {
		return nil, err
	}
	loads, _ := loadsOf(loadRows)
	total := 0.0
	knownLoad := false
	for _, l := range loads {
		if l.Date >= analysis.DateAdd(date, -6) && l.Date <= date {
			total += l.Load
			knownLoad = true
		}
	}
	out.RecentLoad = view.RehabLoad{WindowDays: 7, LoadRatio: analysis.ComputeLoadRatio(loads, date, "", p.Thresholds.LoadRatioMax)}
	if knownLoad {
		v := round2(total)
		out.RecentLoad.TotalLoad = &v
	}
	// Hidden load recorded in recent check-ins.
	ci, err := s.repo().Checkins(ctx, uid, since, date)
	if err != nil {
		return nil, err
	}
	dates := make([]string, 0, len(ci))
	for d := range ci {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	for _, d := range dates {
		c := ci[d]
		if len(c.HiddenLoad) > 0 {
			out.HiddenLoad = append(out.HiddenLoad, view.HiddenLoadDay{Date: d, Contexts: c.HiddenLoad, Note: c.Note})
		}
	}
	// Next planned session(s) from the existing upcoming helper.
	up, err := s.upcoming(ctx, uid, date, 3)
	if err != nil {
		return nil, err
	}
	out.NextPlanned = up
	if len(out.TodayPlanned) == 0 && len(out.NextPlanned) == 0 {
		out.Missing = append(out.Missing, "planning: no planned session today or upcoming")
	}
	return out, nil
}

func nonNilAlerts(a []analysis.Alert) []analysis.Alert {
	if a == nil {
		return []analysis.Alert{}
	}
	return a
}

func metricFloat(v *float64, unit string) view.ReviewMetric {
	m := view.ReviewMetric{Unit: unit}
	if v != nil {
		x := *v
		m.Actual = &x
		m.Status = "missing_actual"
	}
	return m
}

func safePct(planned, actual *float64) *float64 {
	if planned == nil || actual == nil || *planned == 0 {
		return nil
	}
	v := round2((*actual - *planned) / *planned * 100)
	return &v
}

func absDelta(planned, actual *float64) *float64 {
	if planned == nil || actual == nil {
		return nil
	}
	v := round2(*actual - *planned)
	return &v
}

// SessionReview compares a planned session and the realized activity using existing metrics.
func (s *Services) SessionReview(ctx context.Context, uid int64, plannedID, activityID *int64) (*view.SessionReview, error) {
	if plannedID == nil && activityID == nil {
		return nil, badRequest("plannedId ou activityId requis.")
	}
	var planned *athlete.PlannedSession
	var aid *int64
	if plannedID != nil {
		ps, err := s.plannedWithMatch(ctx, uid, *plannedID)
		if err != nil {
			return nil, repoErr(err)
		}
		planned = &ps
		if ps.Match != nil && ps.Match.ActivityID != nil {
			aid = ps.Match.ActivityID
		}
	}
	if activityID != nil {
		aid = activityID
		if planned != nil && (planned.Match == nil || planned.Match.ActivityID == nil || *planned.Match.ActivityID != *activityID) {
			return nil, &ConflictError{Msg: "activityId ne correspond pas à la séance planifiée selon la liaison existante."}
		}
	}
	if aid == nil {
		// No realized activity: still return the planned session and explicit gaps.
		date := ""
		if planned != nil {
			date = planned.Date
		}
		out := &view.SessionReview{Date: date, Planned: planned, Metrics: []view.ReviewMetric{}, Missing: []string{"activity: no realized activity matched"}}
		if planned != nil {
			if planned.Match != nil {
				out.Match = planned.Match
			}
			if notes := planned.FeedbackNotes(); !notes.IsEmpty() {
				out.Feedback = &view.ReviewFeedback{Notes: notes, Pains: []analysis.BodyStressEntry{}}
			}
			if planned.TargetDurationS != nil {
				out.Metrics = append(out.Metrics, view.ReviewMetric{Name: "duration_s", Unit: "s", Planned: planned.TargetDurationS, Status: "missing_actual"})
			}
			if planned.TargetDistanceM != nil {
				out.Metrics = append(out.Metrics, view.ReviewMetric{Name: "distance_m", Unit: "m", Planned: planned.TargetDistanceM, Status: "missing_actual"})
			}
			if planned.TargetCadenceSpm != nil {
				out.Metrics = append(out.Metrics, view.ReviewMetric{Name: "cadence_spm", Unit: "spm", Planned: planned.TargetCadenceSpm, Status: "missing_actual"})
			}
		}
		return out, nil
	}
	av, err := s.ActivityView(ctx, uid, *aid)
	if err != nil {
		return nil, err
	}
	if planned == nil {
		planned = av.PlannedToday
		if planned == nil {
			list, err := s.Plan(ctx, uid, av.Activity.Date, av.Activity.Date)
			if err == nil {
				for i := range list {
					if list[i].Match != nil && list[i].Match.ActivityID != nil && *list[i].Match.ActivityID == av.Activity.ID {
						planned = &list[i]
						break
					}
				}
			}
		}
	}
	out := &view.SessionReview{Date: av.Activity.Date, Planned: planned, Activity: &av.Activity.ActivitySummary, Match: av.Plan, Metrics: []view.ReviewMetric{},
		Freshness: av.Freshness, Missing: []string{}}
	if planned == nil {
		out.Missing = append(out.Missing, "planned: no planned session matched to activity")
	} else if av.Plan == nil {
		out.Match = planned.Match
	}
	metrics := []view.ReviewMetric{}
	add := func(name, unit string, plannedV, actualV, low, high *float64) {
		m := view.ReviewMetric{Name: name, Unit: unit, Planned: plannedV, Actual: actualV,
			DeltaAbs: absDelta(plannedV, actualV), DeltaPct: safePct(plannedV, actualV)}
		switch {
		case actualV == nil:
			m.Status = "missing_actual"
		case plannedV == nil && low == nil && high == nil:
			m.Status = "no_planned_target"
		case low != nil && *actualV < *low:
			m.Status = "below"
		case high != nil && *actualV > *high:
			m.Status = "above"
		default:
			m.Status = "in_target"
		}
		metrics = append(metrics, m)
	}
	var pDur, pDist, pPace, pCad *float64
	var lowPace, highPace *float64
	if planned != nil {
		pDur, pDist, pPace, pCad = planned.TargetDurationS, planned.TargetDistanceM, nil, planned.TargetCadenceSpm
		lowPace, highPace = planned.TargetPaceMinSecPerKm, planned.TargetPaceMaxSecPerKm
		if lowPace != nil && highPace != nil && *lowPace > *highPace {
			lowPace, highPace = highPace, lowPace
		}
		if lowPace != nil && highPace != nil {
			v := round2((*lowPace + *highPace) / 2)
			pPace = &v
		} else if lowPace != nil {
			pPace = lowPace
		} else if highPace != nil {
			pPace = highPace
		}
	}
	add("duration_s", "s", pDur, av.Activity.DurationS, nil, nil)
	add("distance_m", "m", pDist, av.Activity.DistanceM, nil, nil)
	add("pace_s_per_km", "s/km", pPace, av.Activity.AvgPaceSecPerKm, lowPace, highPace)
	add("avg_hr_bpm", "bpm", nil, av.Activity.AvgHR, nil, nil)
	add("max_hr_bpm", "bpm", nil, av.Activity.MaxHR, nil, nil)
	add("cadence_spm", "spm", pCad, av.Activity.AvgCadenceSpm, nil, nil)
	add("gct_ms", "ms", nil, av.Biomechanics.GroundContactTimeMs, nil, nil)
	add("vertical_oscillation_cm", "cm", nil, av.Biomechanics.VerticalOscillationCm, nil, nil)
	add("elev_loss_m", "m", nil, av.Activity.ElevLossM, nil, nil)
	add("training_load", "", nil, av.Activity.TrainingLoad, nil, nil)
	out.Metrics = metrics
	for _, m := range metrics {
		if m.Status == "missing_actual" {
			out.Missing = append(out.Missing, m.Name+": actual value missing")
		}
	}
	// Feedback pain linked to the activity.
	pains := []analysis.BodyStressEntry{}
	if all, err := s.bodyStressSince(ctx, uid, av.Activity.Date); err == nil {
		for _, e := range all {
			if e.ActivityID != nil && *e.ActivityID == av.Activity.ID {
				pains = append(pains, e)
			}
		}
	}
	if !av.Notes.IsEmpty() || len(pains) > 0 {
		out.Feedback = &view.ReviewFeedback{Notes: av.Notes, Pains: pains}
	} else {
		out.Missing = append(out.Missing, "feedback: no session feedback")
	}
	if len(out.Missing) == 0 {
		out.Missing = []string{}
	}
	return out, nil
}

// TrendInput selects an existing series and a bounded date window.
type TrendInput struct {
	Metric string `json:"metric"`
	Days   *int   `json:"days,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
}

var trendMetrics = map[string]string{
	"hrv": "ms", "sleep_score": "score", "sleep_duration_s": "s", "resting_hr": "bpm",
	"body_battery": "", "steps": "count", "stress": "", "training_load": "",
	"cadence": "spm", "gct": "ms", "vertical_oscillation": "cm", "pain": "", "pain_cold": "",
}

// Trend aggregates existing daily/activity series without interpolation.
func (s *Services) Trend(ctx context.Context, uid int64, in TrendInput) (*view.TrendResult, error) {
	metric := strings.TrimSpace(in.Metric)
	unit, ok := trendMetrics[metric]
	if !ok {
		return nil, badRequest("Métrique inconnue (hrv, sleep_score, sleep_duration_s, resting_hr, body_battery, steps, stress, training_load, cadence, gct, vertical_oscillation, pain, pain_cold).")
	}
	p, err := s.profile(ctx, uid)
	if err != nil {
		return nil, err
	}
	to := strings.TrimSpace(in.To)
	if to == "" {
		to = s.today(p)
	}
	from := strings.TrimSpace(in.From)
	if from == "" {
		days := 28
		if in.Days != nil {
			days = *in.Days
		}
		if days != 7 && days != 28 && days != 90 {
			return nil, badRequest("days doit valoir 7, 28 ou 90 (ou utilisez from/to).")
		}
		from = analysis.DateAdd(to, -(days - 1))
	}
	dates, err := dateSpan(from, to)
	if err != nil {
		return nil, err
	}
	values := map[string]*float64{}
	var aux map[string]int64
	switch metric {
	case "hrv", "sleep_score", "sleep_duration_s", "resting_hr", "body_battery", "steps", "stress":
		fr := &fresh{}
		wr := s.wellness(ctx, uid, p, from, to, nil, fr, false)
		for _, d := range dates {
			w := wr.w
			w.Date = d
			rc := analysis.BuildRecovery(w)
			if rc == nil {
				continue
			}
			var v *float64
			switch metric {
			case "hrv":
				if rc.HRV != nil {
					v = rc.HRV.LastNightAvgMs
				}
			case "sleep_score":
				if rc.Sleep != nil {
					v = rc.Sleep.Score
				}
			case "sleep_duration_s":
				if rc.Sleep != nil {
					v = rc.Sleep.DurationS
				}
			case "resting_hr":
				if rc.RestingHR != nil {
					v = rc.RestingHR.Bpm
				}
			case "body_battery":
				if rc.BodyBattery != nil {
					v = rc.BodyBattery.Max
				}
			case "steps":
				if st, _ := w.StepsOn(d); st != nil {
					v = rounding(st)
				}
			case "stress":
				v = w.StressOn(d)
			}
			if v != nil {
				values[d] = v
			}
		}
	case "training_load", "cadence", "gct", "vertical_oscillation":
		rows, err := s.activitiesBetween(ctx, uid, from, to)
		if err != nil {
			return nil, err
		}
		aux = map[string]int64{}
		if metric == "vertical_oscillation" {
			for _, r := range rows {
				if !r.isRunning() {
					continue
				}
				av, err := s.ActivityView(ctx, uid, r.ID)
				if err != nil {
					continue
				}
				if av.Biomechanics.VerticalOscillationCm == nil {
					continue
				}
				weight := analysis.PF0(r.DurationS)
				if weight <= 0 {
					weight = 1
				}
				acc := 0.0
				if prev := values[r.LocalDate]; prev != nil {
					acc = *prev * float64(aux[r.LocalDate])
				}
				aux[r.LocalDate]++
				v := round2((acc + *av.Biomechanics.VerticalOscillationCm*weight) / float64(aux[r.LocalDate]))
				values[r.LocalDate] = &v
			}
		} else {
			sums := map[string]float64{}
			weights := map[string]float64{}
			for _, r := range rows {
				switch metric {
				case "training_load":
					if r.Load != nil {
						sums[r.LocalDate] += *r.Load
						aux[r.LocalDate]++
					}
				case "cadence":
					if r.isRunning() && r.AvgCadence != nil {
						w := analysis.PF0(r.DurationS)
						if w <= 0 {
							w = 1
						}
						sums[r.LocalDate] += *r.AvgCadence * w
						weights[r.LocalDate] += w
					}
				case "gct":
					if r.isRunning() && r.AvgGCT != nil {
						w := analysis.PF0(r.DurationS)
						if w <= 0 {
							w = 1
						}
						sums[r.LocalDate] += *r.AvgGCT * w
						weights[r.LocalDate] += w
					}
				}
			}
			for d := range sums {
				if metric == "training_load" {
					v := round2(sums[d])
					values[d] = &v
				} else if weights[d] > 0 {
					v := round2(sums[d] / weights[d])
					values[d] = &v
				}
			}
		}
	case "pain", "pain_cold":
		entries, err := s.bodyStressSince(ctx, uid, from)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.Date < from || e.Date > to {
				continue
			}
			var v *float64
			if metric == "pain" {
				x := e.PainScore
				v = &x
			} else {
				v = e.ColdNextDayScore
			}
			if v == nil {
				continue
			}
			if cur := values[e.Date]; cur == nil || *v > *cur {
				cp := *v
				values[e.Date] = &cp
			}
		}
	}
	res := &view.TrendResult{Metric: metric, Unit: unit, From: from, To: to, Points: []view.TrendPoint{}, MissingDates: []string{}}
	truncated := false
	// Bound output to the most recent 366 points (the date span is already capped).
	if len(dates) > 366 {
		dates = dates[len(dates)-366:]
		truncated = true
	}
	var sum float64
	for _, d := range dates {
		v := values[d]
		if v == nil {
			res.MissingDates = append(res.MissingDates, d)
			continue
		}
		cp := *v
		res.Points = append(res.Points, view.TrendPoint{Date: d, Value: &cp})
		sum += cp
		if res.Summary.Min == nil || cp < *res.Summary.Min {
			x := cp
			res.Summary.Min = &x
		}
		if res.Summary.Max == nil || cp > *res.Summary.Max {
			x := cp
			res.Summary.Max = &x
		}
		if res.Summary.First == nil {
			x := cp
			res.Summary.First = &x
		}
		last := cp
		res.Summary.Last = &last
	}
	res.Truncated = truncated
	res.Summary.Points = len(res.Points)
	res.MissingDays = len(res.MissingDates)
	if len(res.Points) > 0 {
		mean := round2(sum / float64(len(res.Points)))
		res.Summary.Mean = &mean
		if res.Summary.First != nil && res.Summary.Last != nil {
			ch := round2(*res.Summary.Last - *res.Summary.First)
			res.Summary.ChangeAbs = &ch
			if *res.Summary.First != 0 {
				pct := round2((*res.Summary.Last - *res.Summary.First) / math.Abs(*res.Summary.First) * 100)
				res.Summary.ChangePct = &pct
			}
		}
	}
	return res, nil
}

func rounding(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := round2(*p)
	return &v
}

// ChangesSince reads existing timestamps across Stride tables with an opaque cursor.
func (s *Services) ChangesSince(ctx context.Context, uid int64, cursor string, limit int, kinds []string) (*view.ChangesSinceResult, error) {
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 200 {
		return nil, badRequest("limit doit être compris entre 1 et 200.")
	}
	allowed := map[string]bool{"activity": true, "planned_session": true, "checkin": true, "session_feedback": true,
		"health_event": true, "pain": true, "sync": true, "alert": true}
	filter := map[string]bool{}
	for _, k := range kinds {
		if !allowed[k] {
			return nil, badRequest("Type de changement inconnu: %s.", k)
		}
		filter[k] = true
	}
	cur := changeCursor{At: s.now().Unix() - 7*86400}
	if strings.TrimSpace(cursor) != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return nil, badRequest("Curseur invalide.")
		}
		if err := json.Unmarshal(raw, &cur); err != nil {
			return nil, badRequest("Curseur invalide.")
		}
	}
	events := []view.ChangeEvent{}
	addEvent := func(e view.ChangeEvent) {
		if filter[""] || len(filter) == 0 || filter[e.Kind] {
			events = append(events, e)
		}
	}
	since := cur.At
	if since < 0 {
		since = 0
	}
	// activities
	if rows, err := s.rdb().QueryContext(ctx, `SELECT id, local_date, name, type, sport, created_at, updated_at
		FROM activities WHERE user_id = ? AND updated_at >= ? ORDER BY updated_at, id LIMIT 1000`, uid, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, created, updated int64
			var date, name, typ, sport string
			if err := rows.Scan(&id, &date, &name, &typ, &sport, &created, &updated); err != nil {
				return nil, err
			}
			action := "updated"
			if created == updated {
				action = "created"
			}
			d := date
			addEvent(view.ChangeEvent{At: rfcTime(updated), Kind: "activity", ID: strconv.FormatInt(id, 10), Action: action, Date: &d,
				Title: name, Detail: sport, Data: map[string]any{"activityId": id, "type": typ}})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	// planned sessions
	if rows, err := s.rdb().QueryContext(ctx, `SELECT id, date, sport, title, created_at, updated_at, feedback_status, feedback_note
		FROM planned_sessions WHERE user_id = ? AND updated_at >= ? ORDER BY updated_at, id LIMIT 1000`, uid, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, created, updated int64
			var date, sport, title, fs, fn string
			if err := rows.Scan(&id, &date, &sport, &title, &created, &updated, &fs, &fn); err != nil {
				return nil, err
			}
			action := "updated"
			if created == updated {
				action = "created"
			}
			d := date
			addEvent(view.ChangeEvent{At: rfcTime(updated), Kind: "planned_session", ID: strconv.FormatInt(id, 10), Action: action, Date: &d,
				Title: title, Detail: sport, Data: map[string]any{"plannedId": id, "sport": sport, "feedbackStatus": fs, "feedbackNote": fn}})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	// check-ins
	if rows, err := s.rdb().QueryContext(ctx, `SELECT date, note, moment, fatigue, sleep_quality, hidden_load, updated_at
		FROM daily_checkins WHERE user_id = ? AND updated_at >= ? ORDER BY updated_at, date LIMIT 1000`, uid, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var date, note, moment, hidden string
			var fatigue, sleep sqlNullFloat
			var updated int64
			_ = fatigue
			_ = sleep
			_ = hidden
			if err := rows.Scan(&date, &note, &moment, &fatigue, &sleep, &hidden, &updated); err != nil {
				return nil, err
			}
			d := date
			addEvent(view.ChangeEvent{At: rfcTime(updated), Kind: "checkin", ID: date, Action: "saved", Date: &d,
				Title: "Check-in", Detail: moment, Data: map[string]any{"note": note, "hiddenLoad": hidden}})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	// activity notes / feedback
	if rows, err := s.rdb().QueryContext(ctx, `SELECT activity_id, feedback_status, note, updated_at FROM activity_notes
		WHERE user_id = ? AND updated_at >= ? ORDER BY updated_at, activity_id LIMIT 1000`, uid, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var aid, updated int64
			var st, note string
			if err := rows.Scan(&aid, &st, &note, &updated); err != nil {
				return nil, err
			}
			addEvent(view.ChangeEvent{At: rfcTime(updated), Kind: "session_feedback", ID: strconv.FormatInt(aid, 10), Action: "saved",
				Title: "Session feedback", Detail: st, Data: map[string]any{"activityId": aid, "status": st, "note": note}})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	// calendar events
	if rows, err := s.rdb().QueryContext(ctx, `SELECT id, kind, start_date, end_date, severity, context, note, updated_at
		FROM calendar_events WHERE user_id = ? AND updated_at >= ? ORDER BY updated_at, id LIMIT 1000`, uid, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, sev, updated int64
			var kind, start, end, ctxv, note string
			if err := rows.Scan(&id, &kind, &start, &end, &sev, &ctxv, &note, &updated); err != nil {
				return nil, err
			}
			d := start
			addEvent(view.ChangeEvent{At: rfcTime(updated), Kind: "health_event", ID: strconv.FormatInt(id, 10), Action: "saved", Date: &d,
				Title: kind, Detail: note, Data: map[string]any{"eventId": id, "endDate": end, "severity": sev, "context": ctxv}})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	// body stress entries
	if rows, err := s.rdb().QueryContext(ctx, `SELECT id, date, zone, pain_score, cold_next_day_score, activity_id, updated_at
		FROM body_stress_entries WHERE user_id = ? AND updated_at >= ? ORDER BY updated_at, id LIMIT 1000`, uid, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, updated int64
			var date, zone string
			var pain float64
			var cold sqlNullFloat
			var aid sqlNullInt
			if err := rows.Scan(&id, &date, &zone, &pain, &cold, &aid, &updated); err != nil {
				return nil, err
			}
			d := date
			addEvent(view.ChangeEvent{At: rfcTime(updated), Kind: "pain", ID: strconv.FormatInt(id, 10), Action: "saved", Date: &d,
				Title: zone, Data: map[string]any{"painScore": pain, "coldNextDayScore": cold.Ptr(), "activityId": aid.Ptr()}})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	// alerts/notifications
	if rows, err := s.rdb().QueryContext(ctx, `SELECT id, kind, level, title, detail, created_at FROM inbox_entries
		WHERE user_id = ? AND created_at >= ? ORDER BY created_at, id LIMIT 1000`, uid, since); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, created int64
			var kind, level, title, detail string
			if err := rows.Scan(&id, &kind, &level, &title, &detail, &created); err != nil {
				return nil, err
			}
			addEvent(view.ChangeEvent{At: rfcTime(created), Kind: "alert", ID: strconv.FormatInt(id, 10), Action: "created",
				Title: title, Detail: detail, Data: map[string]any{"inboxKind": kind, "level": level}})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	// provider sync successes/failures (latest state per provider)
	if rows, err := s.rdb().QueryContext(ctx, `SELECT provider, last_sync_at, last_error_at, last_error
		FROM provider_connections WHERE user_id = ?`, uid); err == nil {
		defer rows.Close()
		for rows.Next() {
			var provider string
			var lastSync, lastErr sqlNullInt
			var lastError sqlNullString
			if err := rows.Scan(&provider, &lastSync, &lastErr, &lastError); err != nil {
				return nil, err
			}
			if lastSync.Valid && lastSync.Int64 >= since {
				addEvent(view.ChangeEvent{At: rfcTime(lastSync.Int64), Kind: "sync", ID: provider, Action: "success",
					Title: provider, Data: map[string]any{"provider": provider, "status": "ok"}})
			}
			if lastErr.Valid && lastErr.Int64 >= since {
				addEvent(view.ChangeEvent{At: rfcTime(lastErr.Int64), Kind: "sync", ID: provider, Action: "error",
					Title: provider, Detail: lastError.String, Data: map[string]any{"provider": provider, "status": "error"}})
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	// Keep only events strictly after the cursor's (At, Kind, ID) tuple.
	filtered := events[:0]
	for _, e := range events {
		at, _ := time.Parse(time.RFC3339, e.At)
		if at.Unix() < cur.At {
			continue
		}
		if at.Unix() == cur.At {
			if e.Kind < cur.Kind || (e.Kind == cur.Kind && compareID(e.ID, cur.ID) <= 0) {
				continue
			}
		}
		filtered = append(filtered, e)
	}
	events = filtered
	sort.Slice(events, func(i, j int) bool {
		ai, _ := time.Parse(time.RFC3339, events[i].At)
		aj, _ := time.Parse(time.RFC3339, events[j].At)
		if ai.Unix() != aj.Unix() {
			return ai.Unix() < aj.Unix()
		}
		if events[i].Kind != events[j].Kind {
			return events[i].Kind < events[j].Kind
		}
		return compareID(events[i].ID, events[j].ID) < 0
	})
	hasMore := len(events) > limit
	if hasMore {
		events = events[:limit]
	}
	res := &view.ChangesSinceResult{Cursor: cursor, Limit: limit, Events: events, NextCursor: cursor}
	if len(events) > 0 {
		last := events[len(events)-1]
		at, _ := time.Parse(time.RFC3339, last.At)
		nc, _ := json.Marshal(changeCursor{At: at.Unix(), Kind: last.Kind, ID: last.ID})
		res.NextCursor = base64.RawURLEncoding.EncodeToString(nc)
	}
	res.HasMore = hasMore
	return res, nil
}

type changeCursor struct {
	At   int64  `json:"t"`
	Kind string `json:"k"`
	ID   string `json:"i"`
}

func rfcTime(ts int64) string { return time.Unix(ts, 0).UTC().Format(time.RFC3339) }

func compareID(a, b string) int {
	ai, ea := strconv.ParseInt(a, 10, 64)
	bi, eb := strconv.ParseInt(b, 10, 64)
	if ea == nil && eb == nil {
		switch {
		case ai < bi:
			return -1
		case ai > bi:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(a, b)
}

// WeeklyReview aggregates the existing week plan, daily views, events and pain entries.
func (s *Services) WeeklyReview(ctx context.Context, uid int64, date string) (*view.WeeklyReview, error) {
	p, err := s.profile(ctx, uid)
	if err != nil {
		return nil, err
	}
	if date == "" {
		date = s.today(p)
	}
	if !athlete.ValidDate(date) {
		return nil, badRequest("Date invalide (format AAAA-MM-JJ attendu).")
	}
	ws := weekStart(date)
	we := analysis.DateAdd(ws, 6)
	wp, err := s.WeekPlan(ctx, uid, date)
	if err != nil {
		return nil, err
	}
	out := &view.WeeklyReview{WeekStart: ws, WeekEnd: we, GeneratedAt: s.now().Format(time.RFC3339), Totals: wp.Totals,
		Days: []view.WeeklyReviewDay{}, Events: []athlete.CalendarEvent{}, Pain: []analysis.BodyStressEntry{}, Missing: []string{}, Warnings: []string{}}
	rows, err := s.activitiesBetween(ctx, uid, ws, we)
	if err != nil {
		return nil, err
	}
	_, loadsByDay := loadsOf(rows)
	events, err := s.Events(ctx, uid, ws, we)
	if err != nil {
		return nil, err
	}
	out.Events = events
	painAll, err := s.bodyStressSince(ctx, uid, ws)
	if err != nil {
		return nil, err
	}
	for _, e := range painAll {
		if e.Date >= ws && e.Date <= we {
			out.Pain = append(out.Pain, e)
		}
	}
	for _, d := range analysis.DateRange(ws, we) {
		dv, err := s.DayView(ctx, uid, d)
		if err != nil {
			return nil, err
		}
		wd := view.WeeklyReviewDay{Date: d, Planned: []athlete.PlannedSession{}, Done: []view.ActivitySummary{},
			Checkin: dv.Checkin, Recovery: dv.Recovery, Alerts: nonNilAlerts(dv.Alerts), HiddenLoad: []string{}}
		for _, day := range wp.Days {
			if day.Date == d {
				wd.Planned, wd.Done = day.Planned, day.Done
				break
			}
		}
		if l, ok := loadsByDay[d]; ok {
			v := round2(l)
			wd.Load = &v
			if out.Load == nil {
				z := 0.0
				out.Load = &z
			}
			*out.Load = round2(*out.Load + v)
		}
		if wd.Checkin != nil {
			wd.HiddenLoad = wd.Checkin.HiddenLoad
		}
		if wd.Recovery != nil {
			out.RecoveryDays++
		} else {
			out.Missing = append(out.Missing, d+": no recovery data")
		}
		if wd.Checkin == nil && wd.Recovery == nil {
			out.Missing = append(out.Missing, d+": no check-in")
		}
		for _, ps := range wd.Planned {
			if ps.Sport == "rest" {
				continue
			}
			out.Planned++
			status := ""
			if ps.FeedbackStatus != "" {
				status = ps.FeedbackStatus
			} else if ps.Match != nil {
				status = ps.Match.Status
			}
			switch status {
			case "done", "extra":
				out.Done++
			case "partial":
				out.Partial++
			case "missed":
				out.Missed++
			}
		}
		out.Days = append(out.Days, wd)
	}
	lr, err := s.loadRatio(ctx, uid, p, we)
	if err != nil {
		return nil, err
	}
	out.LoadRatio = lr
	if out.Load == nil {
		out.Missing = append(out.Missing, "load: no training load in week")
	}
	if len(out.Pain) == 0 {
		out.Missing = append(out.Missing, "pain: no body-stress entry in week")
	}
	if len(out.Events) == 0 {
		out.Missing = append(out.Missing, "constraints: no health event in week")
	}
	return out, nil
}

// tiny SQL nullable helpers kept local to this adapter (avoid exposing database/sql in signatures).
type sqlNullFloat struct {
	Valid bool
	v     float64
}

func (n *sqlNullFloat) Scan(v any) error {
	if v == nil {
		n.Valid = false
		return nil
	}
	switch x := v.(type) {
	case float64:
		n.v, n.Valid = x, true
	case int64:
		n.v, n.Valid = float64(x), true
	default:
		return errors.New("unsupported nullable float")
	}
	return nil
}
func (n sqlNullFloat) Ptr() *float64 {
	if !n.Valid {
		return nil
	}
	v := n.v
	return &v
}

type sqlNullInt struct {
	Valid bool
	Int64 int64
}

func (n *sqlNullInt) Scan(v any) error {
	if v == nil {
		n.Valid = false
		return nil
	}
	x, ok := v.(int64)
	if !ok {
		return errors.New("unsupported nullable int")
	}
	n.Int64, n.Valid = x, true
	return nil
}
func (n sqlNullInt) Ptr() *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

type sqlNullString struct {
	Valid  bool
	String string
}

func (n *sqlNullString) Scan(v any) error {
	if v == nil {
		n.Valid = false
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return errors.New("unsupported nullable string")
	}
	n.String, n.Valid = s, true
	return nil
}
