-- Claude grading of Napkin design answers (docs/napkin/spec.md, "Claude grading"). 038 has the
-- per-answer grading columns; this adds when a pending grade is next tried, and the feature's
-- own settings, daily request count and pause, apart from Leetgrinder analysis's.

-- A pending AI grade is picked up once grade_next_at has passed (NULL: at once, after Done or
-- Re-grade), then 1, 4 and 9 minutes after each failed try.
ALTER TABLE napkin_answers ADD COLUMN grade_next_at TIMESTAMPTZ;
CREATE INDEX napkin_answers_grading ON napkin_answers (grade_next_at) WHERE grade_status = 'pending';

-- Grading is on by default; it also needs ANTHROPIC_API_KEY in the environment. The pause is set
-- after an error that would hit every request (bad key, billing, model), so every replica holds
-- requests back until it passes.
CREATE TABLE napkin_settings (
    id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    grading_enabled BOOLEAN NOT NULL DEFAULT true,
    paused_until TIMESTAMPTZ,
    pause_reason TEXT NOT NULL DEFAULT '' CHECK (char_length(pause_reason) <= 300),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Grading requests sent per local date, retries included, for NAPKIN_GRADING_DAILY_LIMIT.
CREATE TABLE napkin_grading_usage (
    usage_date DATE PRIMARY KEY,
    requests INTEGER NOT NULL DEFAULT 0 CHECK (requests >= 0)
);
