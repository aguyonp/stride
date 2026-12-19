package domain

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"stride/internal/analysis"
	"stride/internal/athlete"
	"stride/internal/view"
)

// CheckinPain is one tracked-zone pain reading recorded with a daily check-in.
type CheckinPain struct {
	Zone             analysis.BodyZone  `json:"zone"`
	Side             *analysis.BodySide `json:"side,omitempty"`
	PainScore        float64            `json:"painScore"`
	ColdNextDayScore *float64           `json:"coldNextDayScore,omitempty"`
}

type CheckinLogInput struct {
	Date              string        `json:"date,omitempty"`
	Moment            string        `json:"moment,omitempty"`
	TrainingReadiness *float64      `json:"trainingReadiness,omitempty"`
	ReadinessStatus   *string       `json:"readinessStatus,omitempty"`
	Fatigue           *float64      `json:"fatigue,omitempty"`
	SleepQuality      *float64      `json:"sleepQuality,omitempty"`
	HiddenLoad        []string      `json:"hiddenLoad,omitempty"`
	Note              *string       `json:"note,omitempty"`
	Pains             []CheckinPain `json:"pains,omitempty"`
}

// CheckinLog records one idempotent daily check-in and upserts its tracked-zone pain entries.
func (s *Services) CheckinLog(ctx context.Context, uid int64, in CheckinLogInput) (*view.CheckinLogResult, error) {
	p, err := s.profile(ctx, uid)
	if err != nil {
		return nil, err
	}
	date := strings.TrimSpace(in.Date)
	if date == "" {
		date = s.today(p)
	}
	if !athlete.ValidDate(date) {
		return nil, badRequest("Date invalide (format AAAA-MM-JJ attendu).")
	}
	body := map[string]any{}
	if in.Moment != "" {
		body["moment"] = in.Moment
	}
	if in.TrainingReadiness != nil {
		body["trainingReadiness"] = in.TrainingReadiness
	}
	if in.ReadinessStatus != nil {
		body["readinessStatus"] = in.ReadinessStatus
	}
	if in.Fatigue != nil {
		body["fatigue"] = in.Fatigue
	}
	if in.SleepQuality != nil {
		body["sleepQuality"] = in.SleepQuality
	}
	if in.HiddenLoad != nil {
		body["hiddenLoad"] = in.HiddenLoad
	}
	if in.Note != nil {
		body["note"] = *in.Note
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	checkin, err := s.PutCheckin(ctx, uid, date, raw)
	if err != nil {
		return nil, err
	}
	for _, pain := range in.Pains {
		if err := s.upsertCheckinPain(ctx, uid, date, pain); err != nil {
			return nil, err
		}
	}
	all, err := s.bodyStressSince(ctx, uid, date)
	if err != nil {
		return nil, err
	}
	pains := []analysis.BodyStressEntry{}
	for _, e := range all {
		if e.Date == date && e.ActivityID == nil {
			pains = append(pains, e)
		}
	}
	return &view.CheckinLogResult{Checkin: checkin, Pains: pains,
		Provenance: "daily_checkins + body_stress_entries (check-in idiopathic pain entries)"}, nil
}

func (s *Services) upsertCheckinPain(ctx context.Context, uid int64, date string, pain CheckinPain) error {
	if pain.Zone == "" {
		return badRequest("Zone anatomique requise pour chaque douleur.")
	}
	var id int64
	err := s.db().QueryRowContext(ctx, `SELECT id FROM body_stress_entries
		WHERE user_id = ? AND date = ? AND zone = ? AND activity_id IS NULL ORDER BY id DESC LIMIT 1`,
		uid, date, string(pain.Zone)).Scan(&id)
	in := analysis.BodyStressInput{Date: date, Zone: pain.Zone, Side: pain.Side, PainScore: pain.PainScore, ColdNextDayScore: pain.ColdNextDayScore}
	if errors.Is(err, sql.ErrNoRows) {
		_, err = s.CreateBodyStressEntry(ctx, uid, in)
		return err
	}
	if err != nil {
		return err
	}
	_, err = s.PatchBodyStressEntry(ctx, uid, id, in)
	return err
}

type SessionFeedbackInput struct {
	PlannedID       *int64   `json:"plannedId,omitempty"`
	ActivityID      *int64   `json:"activityId,omitempty"`
	Status          *string  `json:"status,omitempty"`
	PainDuring      *float64 `json:"painDuring,omitempty"`
	PainCold        *float64 `json:"painCold,omitempty"`
	PainNextMorning *float64 `json:"painNextMorning,omitempty"`
	RPE             *float64 `json:"rpe,omitempty"`
	ShoeID          *int64   `json:"shoeId,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	Note            *string  `json:"note,omitempty"`
}

var feedbackStatusAlias = map[string]string{
	"done": "done", "completed": "done", "complete": "done", "terminee": "done", "terminée": "done", "modified": "done", "modifiee": "done", "modifiée": "done",
	"partial": "partial", "shortened": "partial", "ecourtee": "partial", "écourtée": "partial", "stopped": "partial", "arretee": "partial", "arrêtée": "partial",
	"missed": "missed", "not_done": "missed", "non_realisee": "missed", "non réalisée": "missed", "skipped": "missed",
	"extra": "extra",
}

func normalizeFeedbackStatus(v string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(v))
	if key == "" {
		return "", nil
	}
	if mapped, ok := feedbackStatusAlias[key]; ok {
		return mapped, nil
	}
	if oneOfStr(key, athlete.FeedbackStatuses) {
		return key, nil
	}
	return "", badRequest("Statut de séance invalide (done, partial, missed, extra ; alias acceptés).")
}

// SessionFeedback stores feedback for a realized activity and/or a planned session using the
// existing notes/pain/shoe models and Stride's existing planned ↔ activity match.
func (s *Services) SessionFeedback(ctx context.Context, uid int64, in SessionFeedbackInput) (*view.SessionFeedbackResult, error) {
	if in.PlannedID == nil && in.ActivityID == nil {
		return nil, badRequest("plannedId ou activityId requis.")
	}
	var planned *athlete.PlannedSession
	var aid *int64
	if in.PlannedID != nil {
		ps, err := s.plannedWithMatch(ctx, uid, *in.PlannedID)
		if err != nil {
			return nil, repoErr(err)
		}
		planned = &ps
		if ps.Match != nil && ps.Match.ActivityID != nil {
			aid = ps.Match.ActivityID
		}
	}
	if in.ActivityID != nil {
		a, err := s.activity(ctx, uid, *in.ActivityID)
		if err != nil {
			return nil, repoErr(err)
		}
		if planned != nil && (planned.Match == nil || planned.Match.ActivityID == nil || *planned.Match.ActivityID != a.ID) {
			return nil, &ConflictError{Msg: "activityId ne correspond pas à la séance planifiée selon la liaison existante."}
		}
		// Do not guess a planned session: reuse Stride's existing match on the activity date.
		if planned == nil {
			list, err := s.Plan(ctx, uid, a.LocalDate, a.LocalDate)
			if err != nil {
				return nil, err
			}
			for i := range list {
				if list[i].Match != nil && list[i].Match.ActivityID != nil && *list[i].Match.ActivityID == a.ID {
					planned = &list[i]
					break
				}
			}
		}
		aid = &a.ID
	}
	var requested string
	if in.Status != nil {
		var err error
		requested, err = normalizeFeedbackStatus(*in.Status)
		if err != nil {
			return nil, err
		}
	}
	if aid == nil {
		// Planned session without a realized activity: feedback lives on planned_sessions, never on a fake activity.
		if planned == nil {
			return nil, ErrNotFound
		}
		if in.RPE != nil || in.ShoeID != nil || len(in.Tags) > 0 {
			return nil, badRequest("rpe, shoeId et tags nécessitent activityId.")
		}
		status := requested
		if status == "" {
			if planned.FeedbackStatus != "" {
				status = planned.FeedbackStatus
			} else if planned.Match != nil {
				status = planned.Match.Status
			}
		}
		if status == "" {
			status = "missed"
		}
		note := planned.FeedbackNote
		if in.Note != nil {
			note = *in.Note
		}
		painDuring, painCold, painNextMorning := planned.FeedbackPainDuring, planned.FeedbackPainCold, planned.FeedbackPainNextMorning
		if in.PainDuring != nil {
			painDuring = in.PainDuring
		}
		if in.PainCold != nil {
			painCold = in.PainCold
		}
		if in.PainNextMorning != nil {
			painNextMorning = in.PainNextMorning
		}
		storedStatus := feedbackStoredStatus(status)
		notes := athlete.ActivityNotes{PainDuring: painDuring, PainCold: painCold, PainNextMorning: painNextMorning, Note: note, FeedbackStatus: storedStatus}
		if err := notes.Normalize(); err != nil {
			return nil, badRequest("%s", err.Error())
		}
		if err := s.repo().SetPlannedFeedback(ctx, uid, planned.ID, storedStatus, notes.Note, notes.PainDuring, notes.PainCold, notes.PainNextMorning); err != nil {
			return nil, err
		}
		ps, err := s.plannedWithMatch(ctx, uid, planned.ID)
		if err != nil {
			return nil, err
		}
		if ps.FeedbackStatus != "" {
			status = ps.FeedbackStatus
		}
		return &view.SessionFeedbackResult{Planned: &ps, Notes: ps.FeedbackNotes(), Status: status,
			Provenance: "planned_sessions.feedback_status/feedback_note/feedback_pain_during/feedback_pain_cold/feedback_pain_next_morning"}, nil
	}
	// Realized activity: reuse PutNotes + tracked-zone pain mapping.
	body := map[string]any{}
	if in.PainDuring != nil {
		body["painDuring"] = in.PainDuring
	}
	if in.PainCold != nil {
		body["painCold"] = in.PainCold
	}
	if in.PainNextMorning != nil {
		body["painNextMorning"] = in.PainNextMorning
	}
	if in.RPE != nil {
		body["rpe"] = in.RPE
	}
	if in.ShoeID != nil {
		body["shoeId"] = in.ShoeID
	}
	if in.Tags != nil {
		body["tags"] = in.Tags
	}
	if in.Note != nil {
		body["note"] = *in.Note
	}
	if requested != "" {
		body["feedbackStatus"] = requested
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	notes, err := s.PutNotes(ctx, uid, *aid, raw)
	if err != nil {
		return nil, err
	}
	status := requested
	if status == "" {
		status = notes.FeedbackStatus
	}
	if status == "" && planned != nil && planned.Match != nil {
		status = planned.Match.Status
	}
	if status == "" {
		status = "done"
	}
	if planned != nil {
		if err := s.repo().SetPlannedFeedback(ctx, uid, planned.ID, feedbackStoredStatus(status), "", nil, nil, nil); err != nil {
			return nil, err
		}
		ps, err := s.plannedWithMatch(ctx, uid, planned.ID)
		if err != nil {
			return nil, err
		}
		planned = &ps
	}
	a, err := s.activity(ctx, uid, *aid)
	if err != nil {
		return nil, err
	}
	sums, err := s.summaries(ctx, uid, []*activityRow{a})
	if err != nil {
		return nil, err
	}
	var summary *view.ActivitySummary
	if len(sums) > 0 {
		summary = &sums[0]
	}
	all, err := s.bodyStressSince(ctx, uid, a.LocalDate)
	if err != nil {
		return nil, err
	}
	pains := []analysis.BodyStressEntry{}
	for _, e := range all {
		if e.ActivityID != nil && *e.ActivityID == a.ID {
			pains = append(pains, e)
		}
	}
	return &view.SessionFeedbackResult{ActivityID: aid, Planned: planned, Activity: summary, Notes: notes, Status: status,
		Match: plannedMatch(planned), Pains: pains, Provenance: "activity_notes + body_stress_entries + existing plan match"}, nil
}

func feedbackStoredStatus(status string) string {
	if oneOfStr(status, athlete.FeedbackStatuses) {
		return status
	}
	return ""
}

func plannedMatch(ps *athlete.PlannedSession) *athlete.PlanMatch {
	if ps == nil {
		return nil
	}
	return ps.Match
}

// ActivityEquipmentSet associates or removes an existing shoe on an activity.
func (s *Services) ActivityEquipmentSet(ctx context.Context, uid, aid int64, shoeID *int64) (*view.ActivityEquipmentResult, error) {
	if _, err := s.activity(ctx, uid, aid); err != nil {
		return nil, repoErr(err)
	}
	var body []byte
	if shoeID == nil {
		body = []byte(`{"shoeId":null}`)
	} else {
		body, _ = json.Marshal(map[string]any{"shoeId": *shoeID})
	}
	notes, err := s.PutNotes(ctx, uid, aid, body)
	if err != nil {
		return nil, err
	}
	res := &view.ActivityEquipmentResult{ActivityID: aid, Notes: notes, Removed: notes.ShoeID == nil}
	if notes.ShoeID != nil {
		sh, err := s.repo().Shoe(ctx, uid, *notes.ShoeID)
		if err != nil {
			return nil, err
		}
		res.Shoe = &sh
	}
	return res, nil
}

func (s *Services) EquipmentList(ctx context.Context, uid int64, includeRetired *bool, shoeType string) (*view.EquipmentList, error) {
	if shoeType != "" && !oneOfStr(shoeType, athlete.ShoeTypes) {
		return nil, badRequest("Type de chaussure inconnu (%s).", strings.Join(athlete.ShoeTypes, ", "))
	}
	shoes, err := s.Shoes(ctx, uid)
	if err != nil {
		return nil, err
	}
	keepRetired := true
	if includeRetired != nil {
		keepRetired = *includeRetired
	}
	items := []athlete.Shoe{}
	for _, sh := range shoes {
		if !keepRetired && sh.Retired {
			continue
		}
		if shoeType != "" && sh.Type != shoeType {
			continue
		}
		items = append(items, sh)
	}
	return &view.EquipmentList{Items: items}, nil
}

type ConstraintLogInput struct {
	ID        *int64  `json:"id,omitempty"`
	Kind      string  `json:"kind"`
	StartDate string  `json:"startDate"`
	EndDate   string  `json:"endDate,omitempty"`
	Severity  *int    `json:"severity,omitempty"`
	Context   string  `json:"context,omitempty"`
	Note      *string `json:"note,omitempty"`
}

// ConstraintLog records a constraint as an existing calendar event, avoiding exact duplicates.
func (s *Services) ConstraintLog(ctx context.Context, uid int64, in ConstraintLogInput) (athlete.CalendarEvent, error) {
	if in.ID != nil {
		body := map[string]any{}
		if in.Kind != "" {
			body["kind"] = in.Kind
		}
		if in.StartDate != "" {
			body["startDate"] = in.StartDate
		}
		if in.EndDate != "" {
			body["endDate"] = in.EndDate
		}
		if in.Severity != nil {
			body["severity"] = *in.Severity
		}
		if in.Context != "" {
			body["context"] = in.Context
		}
		if in.Note != nil {
			body["note"] = *in.Note
		}
		raw, _ := json.Marshal(body)
		return s.PatchEvent(ctx, uid, *in.ID, raw)
	}
	if !oneOfStr(in.Kind, athlete.EventKinds) {
		return athlete.CalendarEvent{}, badRequest("Type de contrainte inconnu (%s).", strings.Join(athlete.EventKinds, ", "))
	}
	if !athlete.ValidDate(in.StartDate) {
		return athlete.CalendarEvent{}, badRequest("startDate attendue au format AAAA-MM-JJ.")
	}
	end := in.EndDate
	if end == "" {
		end = in.StartDate
	}
	if !athlete.ValidDate(end) {
		return athlete.CalendarEvent{}, badRequest("endDate attendue au format AAAA-MM-JJ.")
	}
	sev := 2
	if in.Severity != nil {
		sev = *in.Severity
	}
	note := ""
	if in.Note != nil {
		note = strings.TrimSpace(*in.Note)
	}
	existing, err := s.Events(ctx, uid, in.StartDate, end)
	if err != nil {
		return athlete.CalendarEvent{}, err
	}
	for _, e := range existing {
		if e.Kind == in.Kind && e.StartDate == in.StartDate && e.EndDate == end && e.Severity == sev && e.Context == in.Context && e.Note == note {
			return e, nil
		}
	}
	body := map[string]any{"kind": in.Kind, "startDate": in.StartDate, "endDate": end, "severity": sev, "note": note}
	if in.Context != "" {
		body["context"] = in.Context
	}
	raw, _ := json.Marshal(body)
	return s.CreateEvent(ctx, uid, raw)
}
