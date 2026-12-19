package domain

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"stride/internal/analysis"
	"stride/internal/athlete"
	"stride/internal/view"
	"stride/internal/workout"
)

// PlanAdjustOp is one operation of a previewed plan adjustment. Fields carries the standard
// plan_create/plan_update fields for update/replace operations.
type PlanAdjustOp struct {
	Type      string          `json:"type"`
	PlannedID int64           `json:"plannedId"`
	Days      *int            `json:"days,omitempty"`
	ToDate    *string         `json:"toDate,omitempty"`
	Percent   *float64        `json:"percent,omitempty"`
	Fields    json.RawMessage `json:"fields,omitempty"`
}

type planAdjustInput struct {
	Operations     []PlanAdjustOp `json:"operations"`
	IdempotencyKey *string        `json:"idempotencyKey,omitempty"`
}

type planAdjustToken struct {
	UID       int64             `json:"uid"`
	ExpiresAt int64             `json:"exp"`
	Ops       []PlanAdjustOp    `json:"ops"`
	Base      map[string]string `json:"base"`
}

const planAdjustTTL = 15 * time.Minute

func validatePlanAdjustOps(ops []PlanAdjustOp) error {
	if len(ops) == 0 || len(ops) > 20 {
		return badRequest("1 à 20 opérations attendues.")
	}
	seen := map[int64]bool{}
	for _, op := range ops {
		if op.PlannedID <= 0 {
			return badRequest("plannedId requis pour chaque opération.")
		}
		if seen[op.PlannedID] {
			return badRequest("Une seule opération par séance (plannedId %d en double).", op.PlannedID)
		}
		seen[op.PlannedID] = true
		switch op.Type {
		case "shift":
			if (op.Days == nil) == (op.ToDate == nil) {
				return badRequest("shift: indiquez soit days, soit toDate.")
			}
			if op.Days != nil && (*op.Days == 0 || *op.Days < -365 || *op.Days > 365) {
				return badRequest("shift: days doit être compris entre -365 et 365 (hors 0).")
			}
			if op.ToDate != nil && !athlete.ValidDate(*op.ToDate) {
				return badRequest("shift: toDate attendue au format AAAA-MM-JJ.")
			}
		case "delete":
		case "update", "replace":
			if len(op.Fields) == 0 || string(op.Fields) == "null" || strings.TrimSpace(string(op.Fields)) == "{}" {
				return badRequest("%s: fields requis.", op.Type)
			}
		case "reduce":
			if op.Percent == nil || *op.Percent <= 0 || *op.Percent > 50 {
				return badRequest("reduce: percent doit être compris entre 0 et 50 (exclu 0).")
			}
		default:
			return badRequest("type d'opération inconnu (%s).", op.Type)
		}
	}
	return nil
}

func plannedSnapshotHash(ctx context.Context, db *sql.DB, uid, id int64, ps *athlete.PlannedSession) (string, error) {
	var updatedAt int64
	err := db.QueryRowContext(ctx, `SELECT updated_at FROM planned_sessions WHERE user_id = ? AND id = ?`, uid, id).Scan(&updatedAt)
	if err == sql.ErrNoRows {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(ps)
	h := sha256.Sum256(append([]byte(fmt.Sprintf("%d|", updatedAt)), raw...))
	return hex.EncodeToString(h[:]), nil
}

func applyPlanAdjustOp(ps athlete.PlannedSession, op PlanAdjustOp) (athlete.PlannedSession, error) {
	out := ps
	switch op.Type {
	case "shift":
		switch {
		case op.Days != nil:
			out.Date = analysis.DateAdd(out.Date, *op.Days)
		case op.ToDate != nil:
			out.Date = *op.ToDate
		}
	case "delete":
		return out, nil
	case "update":
		if err := patch(&out, op.Fields, athlete.PlanFields, athlete.PlanReadOnly); err != nil {
			return out, err
		}
		if err := out.Normalize(); err != nil {
			return out, validation(err)
		}
	case "replace":
		fresh := athlete.PlannedSession{ID: ps.ID, FeedbackStatus: ps.FeedbackStatus, FeedbackNote: ps.FeedbackNote,
			FeedbackPainDuring: ps.FeedbackPainDuring, FeedbackPainCold: ps.FeedbackPainCold, FeedbackPainNextMorning: ps.FeedbackPainNextMorning}
		if err := patch(&fresh, op.Fields, athlete.PlanFields, athlete.PlanReadOnly); err != nil {
			return out, err
		}
		fresh.ID = ps.ID
		if err := fresh.Normalize(); err != nil {
			return out, validation(err)
		}
		out = fresh
	case "reduce":
		k := 1 - *op.Percent/100
		if out.TargetDurationS != nil {
			out.TargetDurationS = f64(math.Round(*out.TargetDurationS * k))
		} else if d := workout.TotalDurationS(out.Steps, 360); d > 0 {
			out.TargetDurationS = f64(math.Round(d * k))
		}
		if out.TargetDistanceM != nil {
			out.TargetDistanceM = f64(math.Round(*out.TargetDistanceM * k))
		}
		out.Steps = scaleSteps(out.Steps, k)
		note := fmt.Sprintf("Séance réduite de %d %%.", int(*op.Percent+0.5))
		out.Instructions = strings.TrimSpace(note + " " + out.Instructions)
		if len([]rune(out.Instructions)) > 2000 {
			out.Instructions = string([]rune(out.Instructions)[:2000])
		}
		if err := out.Normalize(); err != nil {
			return out, validation(err)
		}
	}
	return out, nil
}

// PreviewPlanAdjust computes the exact changes without writing anything and returns a sealed token.
func (s *Services) PreviewPlanAdjust(ctx context.Context, uid int64, body []byte) (*view.PlanAdjustPreview, error) {
	var in planAdjustInput
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, badRequest("Corps JSON invalide.")
	}
	if err := validatePlanAdjustOps(in.Operations); err != nil {
		return nil, err
	}
	base := map[string]string{}
	changes := []view.PlanAdjustChange{}
	conflicts := []string{}
	warnings := []string{}
	proposedDates := map[string][]int64{}
	for _, op := range in.Operations {
		cur, err := s.repo().Planned(ctx, uid, op.PlannedID)
		if err != nil {
			return nil, repoErr(err)
		}
		hash, err := plannedSnapshotHash(ctx, s.db(), uid, op.PlannedID, &cur)
		if err != nil {
			return nil, err
		}
		base[fmt.Sprintf("%d", op.PlannedID)] = hash
		before := cur
		if matched, err := s.plannedWithMatch(ctx, uid, op.PlannedID); err == nil {
			if matched.Match != nil && (matched.Match.Status == "done" || matched.Match.Status == "partial") {
				warnings = append(warnings, fmt.Sprintf("séance %d déjà réalisée (%s)", op.PlannedID, matched.Match.Status))
			}
		}
		after, err := applyPlanAdjustOp(cur, op)
		if err != nil {
			return nil, err
		}
		var afterPtr *athlete.PlannedSession
		if op.Type != "delete" {
			afterPtr = &after
			proposedDates[after.Date] = append(proposedDates[after.Date], op.PlannedID)
		}
		ch := view.PlanAdjustChange{Type: op.Type, PlannedID: op.PlannedID, Before: &before, After: afterPtr}
		switch op.Type {
		case "delete":
			ch.Summary = fmt.Sprintf("Suppression de la séance %d (%s)", op.PlannedID, before.Date)
		case "shift":
			ch.Summary = fmt.Sprintf("Déplacement de la séance %d : %s → %s", op.PlannedID, before.Date, after.Date)
		case "reduce":
			ch.Summary = fmt.Sprintf("Réduction de la séance %d de %g %%", op.PlannedID, *op.Percent)
		default:
			ch.Summary = fmt.Sprintf("%s de la séance %d (%s)", map[string]string{"update": "Modification", "replace": "Remplacement"}[op.Type], op.PlannedID, before.Date)
		}
		changes = append(changes, ch)
	}
	for d, ids := range proposedDates {
		existing, err := s.repo().Plan(ctx, uid, d, d)
		if err != nil {
			continue
		}
		for _, ps := range existing {
			if ps.Sport == "rest" {
				continue
			}
			already := false
			for _, id := range ids {
				if id == ps.ID {
					already = true
				}
			}
			if !already {
				conflicts = append(conflicts, fmt.Sprintf("la date %s contient déjà la séance %d", d, ps.ID))
			}
		}
	}
	token := planAdjustToken{UID: uid, ExpiresAt: s.now().Add(planAdjustTTL).Unix(), Ops: in.Operations, Base: base}
	rawToken, _ := json.Marshal(token)
	sealed, err := s.deps.Sealer.Seal(rawToken, fmt.Sprintf("plan-adjust:%d", uid))
	if err != nil {
		return nil, err
	}
	out := &view.PlanAdjustPreview{PreviewToken: base64.RawURLEncoding.EncodeToString(sealed),
		ExpiresAt: time.Unix(token.ExpiresAt, 0).Format(time.RFC3339), Changes: changes, Conflicts: conflicts,
		Warnings: mergeUnique(warnings), Summary: fmt.Sprintf("%d opération(s) prévisualisée(s), aucune écriture effectuée.", len(changes))}
	if len(changes) == 0 {
		out.Summary = "Aucune modification."
	}
	return out, nil
}

// ApplyPlanAdjust applies exactly the previewed operations after checking the base snapshots.
func (s *Services) ApplyPlanAdjust(ctx context.Context, uid int64, body []byte) (*view.PlanAdjustApply, error) {
	var in planAdjustInput
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, badRequest("Corps JSON invalide.")
	}
	if strings.TrimSpace(string(body)) == "" {
		return nil, badRequest("previewToken requis.")
	}
	var tokenStr string
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(body, &raw)
	if v, ok := raw["previewToken"]; ok {
		_ = json.Unmarshal(v, &tokenStr)
	}
	if tokenStr == "" {
		return nil, badRequest("previewToken requis.")
	}
	if in.IdempotencyKey != nil && strings.TrimSpace(*in.IdempotencyKey) != "" {
		if cached, ok := s.cacheGet(ctx, userKey(uid, "plan_adjust_apply", strings.TrimSpace(*in.IdempotencyKey))); ok {
			var prev view.PlanAdjustApply
			if json.Unmarshal(cached, &prev) == nil {
				prev.Idempotent = true
				return &prev, nil
			}
		}
	}
	sealed, err := base64.RawURLEncoding.DecodeString(tokenStr)
	if err != nil {
		return nil, badRequest("previewToken invalide.")
	}
	plain, err := s.deps.Sealer.Open(sealed, fmt.Sprintf("plan-adjust:%d", uid))
	if err != nil {
		return nil, &ConflictError{Msg: "previewToken invalide ou expiré, relancez le preview."}
	}
	var token planAdjustToken
	if err := json.Unmarshal(plain, &token); err != nil || token.UID != uid {
		return nil, &ConflictError{Msg: "previewToken invalide ou expiré, relancez le preview."}
	}
	if token.ExpiresAt < s.now().Unix() {
		return nil, &ConflictError{Msg: "previewToken expiré, relancez le preview."}
	}
	// Verify the exact base snapshots before writing.
	finals := map[int64]athlete.PlannedSession{}
	deletes := map[int64]bool{}
	changes := []view.PlanAdjustChange{}
	for _, op := range token.Ops {
		cur, err := s.repo().Planned(ctx, uid, op.PlannedID)
		if err != nil {
			return nil, &ConflictError{Msg: fmt.Sprintf("la séance %d a changé ou disparu depuis le preview.", op.PlannedID)}
		}
		hash, err := plannedSnapshotHash(ctx, s.db(), uid, op.PlannedID, &cur)
		if err != nil {
			return nil, err
		}
		if hash != token.Base[fmt.Sprintf("%d", op.PlannedID)] {
			return nil, &ConflictError{Msg: fmt.Sprintf("la séance %d a changé depuis le preview, relancez le preview.", op.PlannedID)}
		}
		after, err := applyPlanAdjustOp(cur, op)
		if err != nil {
			return nil, err
		}
		before := cur
		var afterPtr *athlete.PlannedSession
		if op.Type == "delete" {
			deletes[op.PlannedID] = true
		} else {
			finals[op.PlannedID] = after
			afterPtr = &after
		}
		changes = append(changes, view.PlanAdjustChange{Type: op.Type, PlannedID: op.PlannedID, Before: &before, After: afterPtr})
	}
	err = s.deps.Store.Tx(ctx, func(tx *sql.Tx) error {
		r := athlete.Repo{DB: tx, Now: s.Now}
		for _, op := range token.Ops {
			switch op.Type {
			case "delete":
				if err := r.DeletePlanned(ctx, uid, op.PlannedID); err != nil {
					return repoErr(err)
				}
			default:
				ps := finals[op.PlannedID]
				if err := r.UpdatePlanned(ctx, uid, &ps); err != nil {
					return validation(repoErr(err))
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := &view.PlanAdjustApply{Applied: true, Changes: changes, DeletedIDs: []int64{}, Sessions: []athlete.PlannedSession{}, AppliedAt: s.now().Format(time.RFC3339)}
	for id := range deletes {
		out.DeletedIDs = append(out.DeletedIDs, id)
	}
	for _, op := range token.Ops {
		if op.Type == "delete" {
			continue
		}
		ps, err := s.plannedWithMatch(ctx, uid, op.PlannedID)
		if err != nil {
			return nil, err
		}
		out.Sessions = append(out.Sessions, ps)
	}
	out.Summary = fmt.Sprintf("%d opération(s) appliquée(s).", len(changes))
	if in.IdempotencyKey != nil && strings.TrimSpace(*in.IdempotencyKey) != "" {
		if rawOut, err := json.Marshal(out); err == nil {
			s.cacheSet(ctx, userKey(uid, "plan_adjust_apply", strings.TrimSpace(*in.IdempotencyKey)), rawOut, 24*time.Hour)
		}
	}
	return out, nil
}
