-- Configuration errors (bad key, permissions, billing, model) do not count as grading tries, so
-- they are counted apart: after grader.MaxConfigErrors of them the answer fails with the error
-- instead of waiting out pause after pause. Re-grade and a landed grade reset the count.
ALTER TABLE napkin_answers ADD COLUMN grade_config_errors INTEGER NOT NULL DEFAULT 0 CHECK (grade_config_errors >= 0);
