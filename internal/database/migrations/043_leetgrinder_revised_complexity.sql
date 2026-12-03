-- The learner's own time and space complexity, given after reading an analysis that judged a stated
-- value wrong or the solution not optimal (Store.ReviseLeetgrinderComplexity). The stated values stay
-- as first given, so complexity-check accuracy still counts the original answer.
ALTER TABLE leetgrinder_attempts
    ADD COLUMN revised_time TEXT NOT NULL DEFAULT '' CHECK (char_length(revised_time) <= 40),
    ADD COLUMN revised_space TEXT NOT NULL DEFAULT '' CHECK (char_length(revised_space) <= 40),
    ADD COLUMN revised_at TIMESTAMPTZ,
    ADD CONSTRAINT leetgrinder_attempts_revised_check CHECK ((revised_at IS NULL) = (revised_time = '') AND (revised_time = '') = (revised_space = ''));

-- A revision answers one analysis. A change to the analysed inputs queues a fresh analysis, so the
-- trigger that rehashes the inputs also clears the revision, on every write path; reverting the
-- inputs later does not bring it back. Re-analyse clears it too (Store.RequeueLeetgrinderAnalysis).
CREATE OR REPLACE FUNCTION leetgrinder_attempts_input_sha256() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE inputs TEXT;
BEGIN
 IF TG_OP = 'UPDATE' AND NEW.code_language = OLD.code_language AND NEW.time_complexity = OLD.time_complexity AND NEW.space_complexity = OLD.space_complexity AND NEW.code = OLD.code AND NEW.claim = OLD.claim AND NEW.invariant = OLD.invariant AND NEW.correctness_initially = OLD.correctness_initially AND NEW.after_step = OLD.after_step AND NEW.therefore = OLD.therefore AND NEW.termination = OLD.termination THEN
 NEW.input_sha256 := OLD.input_sha256; RETURN NEW;
 END IF;
 inputs := NEW.code_language || chr(10) || NEW.time_complexity || chr(10) || NEW.space_complexity || chr(10) || NEW.code;
 IF NEW.claim <> '' OR NEW.invariant <> '' OR NEW.correctness_initially <> '' OR NEW.after_step <> '' OR NEW.therefore <> '' OR NEW.termination <> '' THEN
 inputs := inputs || chr(10) || json_build_array(NEW.claim, NEW.invariant, NEW.correctness_initially, NEW.after_step, NEW.therefore, NEW.termination)::text;
 END IF;
 NEW.input_sha256 := sha256(convert_to(inputs, 'UTF8'));
 NEW.revised_time := ''; NEW.revised_space := ''; NEW.revised_at := NULL;
 RETURN NEW;
END;
$$;
