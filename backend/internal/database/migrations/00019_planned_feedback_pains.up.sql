-- 4.16.0 Planned-session feedback without a realized activity.
-- Keeps the planned session self-contained: no artificial activity is created.
ALTER TABLE planned_sessions ADD COLUMN feedback_pain_during REAL;
ALTER TABLE planned_sessions ADD COLUMN feedback_pain_cold REAL;
ALTER TABLE planned_sessions ADD COLUMN feedback_pain_next_morning REAL;
