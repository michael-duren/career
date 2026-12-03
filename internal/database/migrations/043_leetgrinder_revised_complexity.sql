-- The learner's own time and space complexity, given after reading an analysis that judged a stated
-- value wrong or the solution not optimal (Store.ReviseLeetgrinderComplexity). The stated values stay
-- as first given, so complexity-check accuracy still counts the original answer. revised_sha256 is
-- the attempt's input_sha256 when the revision was saved: a revision applies only while it equals
-- the current input_sha256, so a correction that changes the analysed inputs (and queues a fresh
-- analysis) retires it without another write path having to clear it.
ALTER TABLE leetgrinder_attempts
    ADD COLUMN revised_time TEXT NOT NULL DEFAULT '' CHECK (char_length(revised_time) <= 40),
    ADD COLUMN revised_space TEXT NOT NULL DEFAULT '' CHECK (char_length(revised_space) <= 40),
    ADD COLUMN revised_at TIMESTAMPTZ,
    ADD COLUMN revised_sha256 BYTEA;
