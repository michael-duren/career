-- interview marks an attempt worked as a timed mock interview from the extension's interview mode.
-- Corrections never change it, like source.
ALTER TABLE leetgrinder_attempts ADD COLUMN interview BOOLEAN NOT NULL DEFAULT false;
