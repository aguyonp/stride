ALTER TABLE calendar_events DROP COLUMN context;
ALTER TABLE activity_notes DROP COLUMN feedback_status;
ALTER TABLE planned_sessions DROP COLUMN feedback_note;
ALTER TABLE planned_sessions DROP COLUMN feedback_status;
ALTER TABLE daily_checkins DROP COLUMN hidden_load;
ALTER TABLE daily_checkins DROP COLUMN sleep_quality;
ALTER TABLE daily_checkins DROP COLUMN fatigue;
ALTER TABLE daily_checkins DROP COLUMN moment;
