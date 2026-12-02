-- A grading request is sent under a lease on its answer (Store.ClaimNapkinGrade), so no other
-- replica, or a restart of this one, sends it again while the worker that paid for the response
-- is still storing it. Storing any outcome clears the lease. A lease found expired means the
-- outcome of a sent request was lost: claiming the answer again counts that request as a try,
-- so lost outcomes can cost at most grader.MaxTries requests.
ALTER TABLE napkin_answers ADD COLUMN grade_lease UUID;
ALTER TABLE napkin_answers ADD COLUMN grade_lease_until TIMESTAMPTZ;
