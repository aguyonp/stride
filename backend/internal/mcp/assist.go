package mcp

import (
	"context"
	"encoding/json"
	"reflect"

	"stride/internal/analysis"
	"stride/internal/athlete"
	"stride/internal/domain"
	"stride/internal/view"
	"stride/internal/workout"

	"github.com/google/jsonschema-go/jsonschema"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerAssist adds the daily assistance tools (rehab, check-in, feedback, trends, reviews,
// equipment and guarded plan adjustments). Each handler is a thin adapter over the domain.
func (t *tools) registerAssist(srv *mcpsdk.Server) {
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "rehab_status",
		Description: t.l(`État utile à une décision de rééducation : santé, fraîcheur, récupération, douleurs, séances récentes, charge récente et cachée, prochaines séances, données manquantes. Agrège uniquement des données et calculs existants.`,
			`Rehab decision snapshot: health, freshness, recovery, pain, recent sessions, recent and hidden load, upcoming sessions and missing data. Aggregates existing data and calculations only.`)}, t.rehabStatus)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "equipment_list",
		Description: t.l(`Liste l'équipement suivi par Stride (chaussures, kilométrage, état archivé).`,
			`List the gear tracked by Stride (shoes, mileage, retired state).`)}, t.equipmentList)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "session_review",
		Description: t.l(`Compare une séance planifiée et son activité réalisée avec les métriques et écarts déjà calculés par Stride ; retourne les données manquantes et le feedback douleur.`,
			`Compare a planned session with its realized activity using Stride's existing metrics and deltas; returns missing data and pain feedback.`)}, t.sessionReview)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "trend",
		Description: t.l(`Série temporelle d'une métrique existante (VFC, sommeil, FC repos, Body Battery, charge, douleur, cadence, GCT, oscillation verticale, etc.) sur 7/28/90 jours ou une plage explicite, avec trous explicites.`,
			`Time series of an existing metric (HRV, sleep, resting HR, Body Battery, load, pain, cadence, GCT, vertical oscillation, etc.) over 7/28/90 days or an explicit range, with explicit gaps.`)}, t.trend)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "changes_since",
		Description: t.l(`Changements pertinents depuis un curseur opaque (activités, séances, check-ins, feedback, événements santé, douleurs, sync, alertes), ordonnés et paginés.`,
			`Relevant changes since an opaque cursor (activities, sessions, check-ins, feedback, health events, pain, sync, alerts), ordered and paginated.`)}, t.changesSince)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "weekly_review",
		Description: t.l(`Bilan structuré de la semaine (lundi-dimanche) à partir du planning, des vues quotidiennes, événements, douleurs et charges existants.`,
			`Structured weekly review (Monday-Sunday) from existing plan, daily views, events, pain and load.`)}, t.weeklyReview)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "checkin_log",
		Description: t.l(`Enregistre ou met à jour le check-in quotidien (moment, readiness, fatigue, sommeil ressenti, charge cachée, note) et les douleurs par zone suivie, de façon idempotente.`,
			`Record or update the daily check-in (moment, readiness, fatigue, perceived sleep, hidden load, note) and tracked-zone pain idempotently.`)}, t.checkinLog)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "session_feedback",
		Description: t.l(`Enregistre le feedback d'une séance planifiée et/ou réalisée : statut (vocabulaire done/partial/missed/extra, alias acceptés), douleurs effort/après-froid/J+1, RPE, chaussure, note. Une séance planifiée sans activité réalisée peut être clôturée en done/partial avec douleurs et note, sans créer d'activité artificielle. Réutilise la liaison planifié-réalisé existante.`,
			`Record feedback for a planned and/or realized session: status (done/partial/missed/extra vocabulary, aliases accepted), effort/cold/next-morning pain, RPE, shoe, note. A planned session without a realized activity can be closed as done/partial with pain and note, without creating an artificial activity. Reuses the existing planned-activity match.`)}, t.sessionFeedback)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "constraint_log",
		Description: t.l(`Enregistre une contrainte qui module l'entraînement (fatigue, douleur, maladie, indisponibilité, repos forcé) comme événement existant, avec contexte et protection contre les doublons.`,
			`Record a training constraint (fatigue, pain, illness, unavailability, forced rest) as an existing event, with context and duplicate protection.`)}, t.constraintLog)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "activity_equipment_set",
		Description: t.l(`Associe ou retire une chaussure existante d'une activité existante, avec les règles de kilométrage existantes.`,
			`Associate or remove an existing shoe on an existing activity, reusing existing mileage rules.`)}, t.activityEquipmentSet)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "plan_adjust_preview",
		Description: t.l(`Prévisualise des ajustements de séances (décaler, réduire, remplacer, modifier, supprimer) sans aucune écriture : avant/après, conflits et avertissements, jeton de validation.`,
			`Preview plan adjustments (shift, reduce, replace, update, delete) with no write: before/after, conflicts and warnings, confirmation token.`),
		InputSchema: planAdjustSchema()}, t.planAdjustPreview)
	mcpsdk.AddTool(srv, &mcpsdk.Tool{Name: "plan_adjust_apply",
		Description: t.l(`Applique exactement un ajustement prévisualisé après vérification que les séances n'ont pas changé depuis le preview ; transactionnel, avec clé d'idempotence optionnelle.`,
			`Apply exactly a previewed adjustment after checking that the sessions have not changed since the preview; transactional, with optional idempotency key.`)}, t.planAdjustApply)
}

// ---------- reads ----------

type rehabStatusIn struct {
	Date *string `json:"date,omitempty" jsonschema:"date in YYYY-MM-DD (default: today)"`
}

func (t *tools) rehabStatus(ctx context.Context, _ *mcpsdk.CallToolRequest, in rehabStatusIn) (*mcpsdk.CallToolResult, any, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, nil, err
	}
	date := ""
	if in.Date != nil {
		date = *in.Date
	}
	out, err := t.svc.RehabStatus(ctx, id, date)
	if err != nil {
		return nil, nil, err
	}
	return nil, out, nil
}

type equipmentListIn struct {
	IncludeRetired *bool   `json:"includeRetired,omitempty" jsonschema:"include archived shoes (default true)"`
	Type           *string `json:"type,omitempty" jsonschema:"shoe type: soft, tempo, carbon"`
}

func (t *tools) equipmentList(ctx context.Context, _ *mcpsdk.CallToolRequest, in equipmentListIn) (*mcpsdk.CallToolResult, view.EquipmentList, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, view.EquipmentList{}, err
	}
	shoeType := ""
	if in.Type != nil {
		shoeType = *in.Type
	}
	out, err := t.svc.EquipmentList(ctx, id, in.IncludeRetired, shoeType)
	if err != nil {
		return nil, view.EquipmentList{}, err
	}
	return nil, *out, nil
}

type sessionReviewIn struct {
	PlannedID  *int64 `json:"plannedId,omitempty" jsonschema:"internal id of the planned session"`
	ActivityID *int64 `json:"activityId,omitempty" jsonschema:"internal id of the realized activity"`
}

func (t *tools) sessionReview(ctx context.Context, _ *mcpsdk.CallToolRequest, in sessionReviewIn) (*mcpsdk.CallToolResult, any, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.SessionReview(ctx, id, in.PlannedID, in.ActivityID)
	if err != nil {
		return nil, nil, err
	}
	return nil, out, nil
}

type trendIn struct {
	Metric string  `json:"metric" jsonschema:"metric: hrv, sleep_score, sleep_duration_s, resting_hr, body_battery, steps, stress, training_load, cadence, gct, vertical_oscillation, pain, pain_cold"`
	Days   *int    `json:"days,omitempty" jsonschema:"window in days: 7, 28 or 90 (default 28; ignored with from/to)"`
	From   *string `json:"from,omitempty" jsonschema:"explicit start date, YYYY-MM-DD"`
	To     *string `json:"to,omitempty" jsonschema:"explicit end date, YYYY-MM-DD (default: today)"`
}

func (t *tools) trend(ctx context.Context, _ *mcpsdk.CallToolRequest, in trendIn) (*mcpsdk.CallToolResult, view.TrendResult, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, view.TrendResult{}, err
	}
	from, to := "", ""
	if in.From != nil {
		from = *in.From
	}
	if in.To != nil {
		to = *in.To
	}
	out, err := t.svc.Trend(ctx, id, domain.TrendInput{Metric: in.Metric, Days: in.Days, From: from, To: to})
	if err != nil {
		return nil, view.TrendResult{}, err
	}
	return nil, *out, nil
}

type changesSinceIn struct {
	Cursor *string  `json:"cursor,omitempty" jsonschema:"opaque cursor returned by the previous call (default: last 7 days)"`
	Limit  *int     `json:"limit,omitempty" jsonschema:"page size, 1 to 200 (default 50)"`
	Kinds  []string `json:"kinds,omitempty" jsonschema:"optional kinds filter: activity, planned_session, checkin, session_feedback, health_event, pain, sync, alert"`
}

func (t *tools) changesSince(ctx context.Context, _ *mcpsdk.CallToolRequest, in changesSinceIn) (*mcpsdk.CallToolResult, any, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, nil, err
	}
	cursor := ""
	if in.Cursor != nil {
		cursor = *in.Cursor
	}
	limit := 0
	if in.Limit != nil {
		limit = *in.Limit
	}
	out, err := t.svc.ChangesSince(ctx, id, cursor, limit, in.Kinds)
	if err != nil {
		return nil, nil, err
	}
	return nil, out, nil
}

type weeklyReviewIn struct {
	Date *string `json:"date,omitempty" jsonschema:"any date in the requested Monday-Sunday week, YYYY-MM-DD (default: today)"`
}

func (t *tools) weeklyReview(ctx context.Context, _ *mcpsdk.CallToolRequest, in weeklyReviewIn) (*mcpsdk.CallToolResult, any, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, nil, err
	}
	date := ""
	if in.Date != nil {
		date = *in.Date
	}
	out, err := t.svc.WeeklyReview(ctx, id, date)
	if err != nil {
		return nil, nil, err
	}
	return nil, out, nil
}

// ---------- writes ----------

type checkinPainIn struct {
	Zone             string   `json:"zone" jsonschema:"tracked anatomical zone (e.g. knee_pfps, achilles, ...)"`
	Side             *string  `json:"side,omitempty" jsonschema:"left, right or both"`
	PainScore        float64  `json:"painScore" jsonschema:"pain 0 to 10 (half points allowed)"`
	ColdNextDayScore *float64 `json:"coldNextDayScore,omitempty" jsonschema:"next-day cold pain 0 to 10"`
}

type checkinLogIn struct {
	Date              *string         `json:"date,omitempty" jsonschema:"date YYYY-MM-DD (default: today)"`
	Moment            *string         `json:"moment,omitempty" jsonschema:"morning, evening or an explicit RFC3339 timestamp"`
	TrainingReadiness *float64        `json:"trainingReadiness,omitempty" jsonschema:"readiness 0 to 100"`
	ReadinessStatus   *string         `json:"readinessStatus,omitempty" jsonschema:"readiness status label"`
	Fatigue           *float64        `json:"fatigue,omitempty" jsonschema:"perceived fatigue 0 to 10"`
	SleepQuality      *float64        `json:"sleepQuality,omitempty" jsonschema:"perceived sleep quality 0 to 10"`
	HiddenLoad        []string        `json:"hiddenLoad,omitempty" jsonschema:"hidden load contexts: unrecorded_bike, manual_work, squatting, prolonged_sitting, heavy_walking, other"`
	Note              *string         `json:"note,omitempty" jsonschema:"free note, up to 2000 characters"`
	Pains             []checkinPainIn `json:"pains,omitempty" jsonschema:"tracked-zone pain readings; same date+zone updated idempotently"`
}

func (t *tools) checkinLog(ctx context.Context, _ *mcpsdk.CallToolRequest, in checkinLogIn) (*mcpsdk.CallToolResult, view.CheckinLogResult, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, view.CheckinLogResult{}, err
	}
	date := ""
	if in.Date != nil {
		date = *in.Date
	}
	moment := ""
	if in.Moment != nil {
		moment = *in.Moment
	}
	pains := make([]domain.CheckinPain, 0, len(in.Pains))
	for _, p := range in.Pains {
		cp := domain.CheckinPain{Zone: analysis.BodyZone(p.Zone), ColdNextDayScore: p.ColdNextDayScore, PainScore: p.PainScore}
		if p.Side != nil {
			side := analysis.BodySide(*p.Side)
			cp.Side = &side
		}
		pains = append(pains, cp)
	}
	out, err := t.svc.CheckinLog(ctx, id, domain.CheckinLogInput{Date: date, Moment: moment, TrainingReadiness: in.TrainingReadiness,
		ReadinessStatus: in.ReadinessStatus, Fatigue: in.Fatigue, SleepQuality: in.SleepQuality, HiddenLoad: in.HiddenLoad, Note: in.Note, Pains: pains})
	if err != nil {
		return nil, view.CheckinLogResult{}, err
	}
	return nil, *out, nil
}

type sessionFeedbackIn struct {
	PlannedID       *int64   `json:"plannedId,omitempty" jsonschema:"internal id of the planned session"`
	ActivityID      *int64   `json:"activityId,omitempty" jsonschema:"internal id of the realized activity"`
	Status          *string  `json:"status,omitempty" jsonschema:"done/completed/terminee, modified, partial/shortened/stopped, missed/not_done, extra"`
	PainDuring      *float64 `json:"painDuring,omitempty" jsonschema:"max pain during effort 0 to 10"`
	PainCold        *float64 `json:"painCold,omitempty" jsonschema:"cold pain 0 to 10"`
	PainNextMorning *float64 `json:"painNextMorning,omitempty" jsonschema:"next-morning pain 0 to 10"`
	RPE             *float64 `json:"rpe,omitempty" jsonschema:"RPE 1 to 10"`
	ShoeID          *int64   `json:"shoeId,omitempty" jsonschema:"internal id of the shoe used"`
	Tags            []string `json:"tags,omitempty" jsonschema:"existing activity note tags (max 20)"`
	Note            *string  `json:"note,omitempty" jsonschema:"free feedback note, up to 4000 characters"`
}

func (t *tools) sessionFeedback(ctx context.Context, _ *mcpsdk.CallToolRequest, in sessionFeedbackIn) (*mcpsdk.CallToolResult, any, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.SessionFeedback(ctx, id, domain.SessionFeedbackInput{PlannedID: in.PlannedID, ActivityID: in.ActivityID,
		Status: in.Status, PainDuring: in.PainDuring, PainCold: in.PainCold, PainNextMorning: in.PainNextMorning, RPE: in.RPE,
		ShoeID: in.ShoeID, Tags: in.Tags, Note: in.Note})
	if err != nil {
		return nil, nil, err
	}
	return nil, out, nil
}

type constraintLogIn struct {
	ID        *int64  `json:"id,omitempty" jsonschema:"existing event id to update (omit to create)"`
	Kind      *string `json:"kind,omitempty" jsonschema:"fatigue, pain, illness, unavailable or forced_rest (required to create)"`
	StartDate *string `json:"startDate,omitempty" jsonschema:"start date, YYYY-MM-DD (required to create)"`
	EndDate   *string `json:"endDate,omitempty" jsonschema:"end date, YYYY-MM-DD (default: startDate)"`
	Severity  *int    `json:"severity,omitempty" jsonschema:"severity 1 to 3 (default 2)"`
	Context   *string `json:"context,omitempty" jsonschema:"work, travel, home_office, physically_heavy_day, unavailable or other"`
	Note      *string `json:"note,omitempty" jsonschema:"free note, up to 1000 characters"`
}

func (t *tools) constraintLog(ctx context.Context, _ *mcpsdk.CallToolRequest, in constraintLogIn) (*mcpsdk.CallToolResult, athlete.CalendarEvent, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, athlete.CalendarEvent{}, err
	}
	ctxv := ""
	if in.Context != nil {
		ctxv = *in.Context
	}
	end := ""
	if in.EndDate != nil {
		end = *in.EndDate
	}
	kind, start := "", ""
	if in.Kind != nil {
		kind = *in.Kind
	}
	if in.StartDate != nil {
		start = *in.StartDate
	}
	out, err := t.svc.ConstraintLog(ctx, id, domain.ConstraintLogInput{ID: in.ID, Kind: kind, StartDate: start, EndDate: end,
		Severity: in.Severity, Context: ctxv, Note: in.Note})
	if err != nil {
		return nil, athlete.CalendarEvent{}, err
	}
	return nil, out, nil
}

type activityEquipmentSetIn struct {
	ActivityID int64  `json:"activityId" jsonschema:"internal id of the activity"`
	ShoeID     *int64 `json:"shoeId,omitempty" jsonschema:"internal id of the shoe to associate"`
	Remove     *bool  `json:"remove,omitempty" jsonschema:"true to remove the associated shoe (do not pass shoeId)"`
}

func (t *tools) activityEquipmentSet(ctx context.Context, _ *mcpsdk.CallToolRequest, in activityEquipmentSetIn) (*mcpsdk.CallToolResult, view.ActivityEquipmentResult, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, view.ActivityEquipmentResult{}, err
	}
	remove := in.Remove != nil && *in.Remove
	if remove && in.ShoeID != nil {
		return nil, view.ActivityEquipmentResult{}, &domain.BadRequestError{Msg: "Indiquez soit shoeId, soit remove=true."}
	}
	if !remove && in.ShoeID == nil {
		return nil, view.ActivityEquipmentResult{}, &domain.BadRequestError{Msg: "shoeId requis (ou remove=true)."}
	}
	var shoe *int64
	if !remove {
		shoe = in.ShoeID
	}
	out, err := t.svc.ActivityEquipmentSet(ctx, id, in.ActivityID, shoe)
	if err != nil {
		return nil, view.ActivityEquipmentResult{}, err
	}
	return nil, *out, nil
}

// ---------- plan adjustments ----------

type planAdjustOpIn struct {
	Type                  string          `json:"type" jsonschema:"shift, reduce, replace, update or delete"`
	PlannedID             int64           `json:"plannedId" jsonschema:"internal id of the planned session"`
	Days                  *int            `json:"days,omitempty" jsonschema:"shift: number of days, -365 to 365 (not 0)"`
	ToDate                *string         `json:"toDate,omitempty" jsonschema:"shift: destination date YYYY-MM-DD"`
	Percent               *float64        `json:"percent,omitempty" jsonschema:"reduce: percentage 1 to 50"`
	Date                  *string         `json:"date,omitempty" jsonschema:"update/replace: date YYYY-MM-DD"`
	Sport                 *string         `json:"sport,omitempty" jsonschema:"update/replace: sport"`
	Title                 *string         `json:"title,omitempty" jsonschema:"update/replace: title"`
	TargetDurationS       *float64        `json:"targetDurationS,omitempty" jsonschema:"update/replace: target duration in seconds"`
	TargetDistanceM       *float64        `json:"targetDistanceM,omitempty" jsonschema:"update/replace: target distance in metres"`
	TargetPaceMinSecPerKm *float64        `json:"targetPaceMinSecPerKm,omitempty" jsonschema:"update/replace: min pace in s/km"`
	TargetPaceMaxSecPerKm *float64        `json:"targetPaceMaxSecPerKm,omitempty" jsonschema:"update/replace: max pace in s/km"`
	TargetCadenceSpm      *float64        `json:"targetCadenceSpm,omitempty" jsonschema:"update/replace: cadence in spm"`
	Instructions          *string         `json:"instructions,omitempty" jsonschema:"update/replace: contextual guidance"`
	Steps                 *[]workout.Step `json:"steps,omitempty" jsonschema:"update/replace: structured workout steps (see the step fields of this schema)"`
}

type planAdjustPreviewIn struct {
	Operations []planAdjustOpIn `json:"operations" jsonschema:"1 to 20 operations, at most one per planned session"`
}

func (in planAdjustPreviewIn) toDomain() []domain.PlanAdjustOp {
	ops := make([]domain.PlanAdjustOp, 0, len(in.Operations))
	for _, o := range in.Operations {
		fields := map[string]any{}
		if o.Date != nil {
			fields["date"] = *o.Date
		}
		if o.Sport != nil {
			fields["sport"] = *o.Sport
		}
		if o.Title != nil {
			fields["title"] = *o.Title
		}
		if o.TargetDurationS != nil {
			fields["targetDurationS"] = *o.TargetDurationS
		}
		if o.TargetDistanceM != nil {
			fields["targetDistanceM"] = *o.TargetDistanceM
		}
		if o.TargetPaceMinSecPerKm != nil {
			fields["targetPaceMinSecPerKm"] = *o.TargetPaceMinSecPerKm
		}
		if o.TargetPaceMaxSecPerKm != nil {
			fields["targetPaceMaxSecPerKm"] = *o.TargetPaceMaxSecPerKm
		}
		if o.TargetCadenceSpm != nil {
			fields["targetCadenceSpm"] = *o.TargetCadenceSpm
		}
		if o.Instructions != nil {
			fields["instructions"] = *o.Instructions
		}
		if o.Steps != nil {
			fields["steps"] = *o.Steps
		}
		var raw json.RawMessage
		if len(fields) > 0 {
			raw, _ = json.Marshal(fields)
		}
		ops = append(ops, domain.PlanAdjustOp{Type: o.Type, PlannedID: o.PlannedID, Days: o.Days, ToDate: o.ToDate, Percent: o.Percent, Fields: raw})
	}
	return ops
}

func (t *tools) planAdjustPreview(ctx context.Context, _ *mcpsdk.CallToolRequest, in planAdjustPreviewIn) (*mcpsdk.CallToolResult, any, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, nil, err
	}
	body, err := json.Marshal(map[string]any{"operations": in.toDomain()})
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.PreviewPlanAdjust(ctx, id, body)
	if err != nil {
		return nil, nil, err
	}
	return nil, out, nil
}

type planAdjustApplyIn struct {
	PreviewToken   string  `json:"previewToken" jsonschema:"token returned by plan_adjust_preview"`
	IdempotencyKey *string `json:"idempotencyKey,omitempty" jsonschema:"optional key to replay the same apply safely"`
}

func (t *tools) planAdjustApply(ctx context.Context, _ *mcpsdk.CallToolRequest, in planAdjustApplyIn) (*mcpsdk.CallToolResult, any, error) {
	id, err := uid(ctx)
	if err != nil {
		return nil, nil, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.ApplyPlanAdjust(ctx, id, body)
	if err != nil {
		return nil, nil, err
	}
	return nil, out, nil
}

// planAdjustSchema points the nested operations[].steps property at the recursive step definition.
func planAdjustSchema() *jsonschema.Schema {
	s, err := jsonschema.ForType(reflect.TypeFor[planAdjustPreviewIn](), &jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{reflect.TypeFor[workout.Step](): {Type: "object"}},
	})
	if err != nil {
		panic("mcp: schéma plan_adjust_preview : " + err.Error())
	}
	var steps *jsonschema.Schema
	var walk func(*jsonschema.Schema)
	seen := map[*jsonschema.Schema]bool{}
	walk = func(x *jsonschema.Schema) {
		if x == nil || seen[x] || steps != nil {
			return
		}
		seen[x] = true
		if p := x.Properties["steps"]; p != nil {
			steps = p
			return
		}
		for _, p := range x.Properties {
			walk(p)
		}
		walk(x.Items)
	}
	walk(s)
	if steps == nil {
		panic("mcp: schéma plan_adjust_preview : champ « steps » absent")
	}
	s.Defs = map[string]*jsonschema.Schema{"step": stepSchema()}
	steps.Items = &jsonschema.Schema{Ref: "#/$defs/step"}
	return s
}
