-- A drill is weighted by the answers stored before its progress cutoff, and regenerated from the
-- same answers. The cutoff is read under a table lock (Store.NapkinProgressCutoff), and answers
-- take their time when inserted rather than when their transaction began, so no answer can
-- commit later with a time before a cutoff already read. Older rounds keep their start time.
ALTER TABLE napkin_rounds ADD COLUMN progress_cutoff TIMESTAMPTZ;
UPDATE napkin_rounds SET progress_cutoff = started_at;
ALTER TABLE napkin_rounds ALTER COLUMN progress_cutoff SET NOT NULL;
-- A binary from before 041 inserts rounds without a cutoff during a rolling deploy; it weighted by
-- the start time, which this default matches.
ALTER TABLE napkin_rounds ALTER COLUMN progress_cutoff SET DEFAULT now();
ALTER TABLE napkin_answers ALTER COLUMN answered_at SET DEFAULT clock_timestamp();
