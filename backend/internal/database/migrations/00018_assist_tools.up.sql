-- 4.11.0 MCP assistance tools: minimal structures not already covered by Stride models.
-- daily_checkins gains the structured check-in fields (moment, perceived fatigue/sleep, hidden load).
-- planned_sessions retains feedback status/note for a planned session without an activity.
-- activity_notes keeps the canonical feedback status of a realized session.
-- calendar_events carries the optional constraint context (work, travel, ...).

ALTER TABLE daily_checkins ADD COLUMN moment TEXT NOT NULL DEFAULT '';
ALTER TABLE daily_checkins ADD COLUMN fatigue REAL;
ALTER TABLE daily_checkins ADD COLUMN sleep_quality REAL;
ALTER TABLE daily_checkins ADD COLUMN hidden_load TEXT NOT NULL DEFAULT '[]';

ALTER TABLE planned_sessions ADD COLUMN feedback_status TEXT NOT NULL DEFAULT '';
ALTER TABLE planned_sessions ADD COLUMN feedback_note TEXT NOT NULL DEFAULT '';

ALTER TABLE activity_notes ADD COLUMN feedback_status TEXT NOT NULL DEFAULT '';

ALTER TABLE calendar_events ADD COLUMN context TEXT NOT NULL DEFAULT '';
