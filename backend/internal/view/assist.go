package view

import (
	"stride/internal/analysis"
	"stride/internal/athlete"
)

// CheckinLogResult is the outcome of the MCP checkin_log tool.
type CheckinLogResult struct {
	Checkin    athlete.DailyCheckin       `json:"checkin"`
	Pains      []analysis.BodyStressEntry `json:"pains"`
	Provenance string                     `json:"provenance"`
}

// SessionFeedbackResult is the outcome of the MCP session_feedback tool.
type SessionFeedbackResult struct {
	ActivityID *int64                     `json:"activityId"`
	Planned    *athlete.PlannedSession    `json:"planned,omitempty"`
	Activity   *ActivitySummary           `json:"activity,omitempty"`
	Notes      athlete.ActivityNotes      `json:"notes"`
	Status     string                     `json:"status"`
	Match      *athlete.PlanMatch         `json:"match,omitempty"`
	Pains      []analysis.BodyStressEntry `json:"pains,omitempty"`
	Provenance string                     `json:"provenance"`
}

type RehabSession struct {
	Activity ActivitySummary       `json:"activity"`
	Notes    athlete.ActivityNotes `json:"notes"`
	Load     *float64              `json:"load"`
}

type RehabLoad struct {
	WindowDays int                 `json:"windowDays"`
	TotalLoad  *float64            `json:"totalLoad"`
	LoadRatio  *analysis.LoadRatio `json:"loadRatio"`
}

type HiddenLoadDay struct {
	Date     string   `json:"date"`
	Contexts []string `json:"contexts"`
	Note     string   `json:"note,omitempty"`
}

type RehabStatus struct {
	Date           string                     `json:"date"`
	GeneratedAt    string                     `json:"generatedAt"`
	Freshness      Freshness                  `json:"freshness"`
	Health         RehabHealth                `json:"health"`
	Recovery       *analysis.RecoveryContext  `json:"recovery"`
	Readiness      analysis.ReadinessBanner   `json:"readiness"`
	Alerts         []analysis.Alert           `json:"alerts"`
	Checkin        *athlete.DailyCheckin      `json:"checkin"`
	BodyZones      []analysis.BodyZoneSummary `json:"bodyZones"`
	RecentPain     []analysis.BodyStressEntry `json:"recentPain"`
	RecentSessions []RehabSession             `json:"recentSessions"`
	RecentLoad     RehabLoad                  `json:"recentLoad"`
	HiddenLoad     []HiddenLoadDay            `json:"hiddenLoad"`
	TodayPlanned   []athlete.PlannedSession   `json:"todayPlanned"`
	NextPlanned    []athlete.PlannedSession   `json:"nextPlanned"`
	Missing        []string                   `json:"missing"`
}

type RehabHealth struct {
	Mode      string                `json:"mode"`
	Zones     []analysis.HealthZone `json:"zones"`
	FocusArea string                `json:"focusArea"`
	UpdatedAt *string               `json:"updatedAt"`
}

type ReviewMetric struct {
	Name     string   `json:"name"`
	Unit     string   `json:"unit"`
	Planned  *float64 `json:"planned"`
	Actual   *float64 `json:"actual"`
	DeltaAbs *float64 `json:"deltaAbs"`
	DeltaPct *float64 `json:"deltaPct"`
	Status   string   `json:"status"` // in_target | above | below | missing_actual | no_planned_target
}

type ReviewFeedback struct {
	Notes athlete.ActivityNotes      `json:"notes"`
	Pains []analysis.BodyStressEntry `json:"pains"`
}

type SessionReview struct {
	Date      string                  `json:"date"`
	Planned   *athlete.PlannedSession `json:"planned"`
	Activity  *ActivitySummary        `json:"activity"`
	Match     *athlete.PlanMatch      `json:"match"`
	Metrics   []ReviewMetric          `json:"metrics"`
	Feedback  *ReviewFeedback         `json:"feedback"`
	Missing   []string                `json:"missing"`
	Freshness Freshness               `json:"freshness"`
}

type TrendPoint struct {
	Date       string   `json:"date"`
	Value      *float64 `json:"value"`
	ActivityID *int64   `json:"activityId,omitempty"`
}

type TrendSummary struct {
	Points    int      `json:"points"`
	Mean      *float64 `json:"mean"`
	Min       *float64 `json:"min"`
	Max       *float64 `json:"max"`
	First     *float64 `json:"first"`
	Last      *float64 `json:"last"`
	ChangeAbs *float64 `json:"changeAbs"`
	ChangePct *float64 `json:"changePct"`
}

type TrendResult struct {
	Metric       string       `json:"metric"`
	Unit         string       `json:"unit"`
	From         string       `json:"from"`
	To           string       `json:"to"`
	Points       []TrendPoint `json:"points"`
	Summary      TrendSummary `json:"summary"`
	MissingDates []string     `json:"missingDates"`
	MissingDays  int          `json:"missingDays"`
	Truncated    bool         `json:"truncated"`
}

type ChangeEvent struct {
	At     string         `json:"at"`
	Kind   string         `json:"kind"`
	ID     string         `json:"id"`
	Action string         `json:"action"`
	Date   *string        `json:"date,omitempty"`
	Title  string         `json:"title,omitempty"`
	Detail string         `json:"detail,omitempty"`
	Data   map[string]any `json:"data,omitempty"`
}

type ChangesSinceResult struct {
	Cursor     string        `json:"cursor"`
	NextCursor string        `json:"nextCursor"`
	HasMore    bool          `json:"hasMore"`
	Limit      int           `json:"limit"`
	Events     []ChangeEvent `json:"events"`
}

type WeeklyReviewDay struct {
	Date       string                    `json:"date"`
	Planned    []athlete.PlannedSession  `json:"planned"`
	Done       []ActivitySummary         `json:"done"`
	Checkin    *athlete.DailyCheckin     `json:"checkin"`
	Recovery   *analysis.RecoveryContext `json:"recovery"`
	Alerts     []analysis.Alert          `json:"alerts"`
	Load       *float64                  `json:"load"`
	HiddenLoad []string                  `json:"hiddenLoad"`
}

type WeeklyReview struct {
	WeekStart    string                     `json:"weekStart"`
	WeekEnd      string                     `json:"weekEnd"`
	GeneratedAt  string                     `json:"generatedAt"`
	Totals       WeekTotals                 `json:"totals"`
	Planned      int                        `json:"planned"`
	Done         int                        `json:"done"`
	Partial      int                        `json:"partial"`
	Missed       int                        `json:"missed"`
	Days         []WeeklyReviewDay          `json:"days"`
	Events       []athlete.CalendarEvent    `json:"events"`
	Pain         []analysis.BodyStressEntry `json:"pain"`
	Load         *float64                   `json:"load"`
	LoadRatio    *analysis.LoadRatio        `json:"loadRatio"`
	RecoveryDays int                        `json:"recoveryDays"`
	Missing      []string                   `json:"missing"`
	Warnings     []string                   `json:"warnings"`
}

type PlanAdjustChange struct {
	Type      string                  `json:"type"`
	PlannedID int64                   `json:"plannedId"`
	Before    *athlete.PlannedSession `json:"before"`
	After     *athlete.PlannedSession `json:"after"`
	Summary   string                  `json:"summary"`
}

type PlanAdjustPreview struct {
	PreviewToken string             `json:"previewToken"`
	ExpiresAt    string             `json:"expiresAt"`
	Changes      []PlanAdjustChange `json:"changes"`
	Conflicts    []string           `json:"conflicts"`
	Warnings     []string           `json:"warnings"`
	Summary      string             `json:"summary"`
}

type PlanAdjustApply struct {
	Applied    bool                     `json:"applied"`
	Idempotent bool                     `json:"idempotent,omitempty"`
	Summary    string                   `json:"summary"`
	Changes    []PlanAdjustChange       `json:"changes"`
	DeletedIDs []int64                  `json:"deletedIds"`
	Sessions   []athlete.PlannedSession `json:"sessions"`
	AppliedAt  string                   `json:"appliedAt"`
}

type ActivityEquipmentResult struct {
	ActivityID int64                 `json:"activityId"`
	Notes      athlete.ActivityNotes `json:"notes"`
	Shoe       *athlete.Shoe         `json:"shoe,omitempty"`
	Removed    bool                  `json:"removed"`
}

type EquipmentList struct {
	Items []athlete.Shoe `json:"items"`
}
