-- Napkin math (docs/napkin/spec.md, "Storage"). A round stores only what it
-- was generated from; the server regenerates its questions from the seed and
-- sheet version on every request. Progress (tier unlocks, skill scores, XP,
-- accuracy, weakest skills) is computed from napkin_answers, never stored.
CREATE TABLE napkin_rounds (
  id            BIGSERIAL PRIMARY KEY,
  kind          TEXT NOT NULL CHECK (kind IN ('drill', 'scenario')),
  template      TEXT NOT NULL,          -- scenario id, 'tier:N', 'skill:id' or 'mixed'
  seed          BIGINT NOT NULL,
  sheet_version TEXT NOT NULL,
  step_count    INT NOT NULL,
  started_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at   TIMESTAMPTZ
);

-- One row per step answered or skipped; the primary key makes each step
-- answerable once. The grading columns serve the design step's AI grading.
CREATE TABLE napkin_answers (
  round_id    BIGINT NOT NULL REFERENCES napkin_rounds(id) ON DELETE CASCADE,
  step_index  INT NOT NULL,
  skill       TEXT NOT NULL,
  tier        INT NOT NULL,
  raw         TEXT,                    -- answer text; null when skipped; up to 3,000 chars for design steps
  value       DOUBLE PRECISION,
  score       INT,                     -- null when skipped, while grade_status = 'pending', and on a design step until graded or its self-check is saved
  points      INT NOT NULL DEFAULT 0,
  grade_source TEXT NOT NULL DEFAULT 'auto' CHECK (grade_source IN ('auto', 'self', 'ai')),
  grade_status TEXT NOT NULL DEFAULT 'final' CHECK (grade_status IN ('final', 'pending', 'failed')),
  feedback    JSONB,                   -- design steps: your ticks, and the validated AI grade
  grade_tries INT NOT NULL DEFAULT 0,
  grade_error TEXT,                    -- redacted, as in leetgrinder_analyses
  open_book   BOOLEAN NOT NULL DEFAULT false,
  skipped     BOOLEAN NOT NULL DEFAULT false,
  answered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (round_id, step_index)
);
