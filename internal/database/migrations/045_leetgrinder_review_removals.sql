-- leetgrinder_review_removals takes problems out of the review queue. A row holds until the learner
-- restores the problem or an attempt logged after removed_at flags it again.
CREATE TABLE leetgrinder_review_removals (
    problem_slug TEXT PRIMARY KEY REFERENCES leetgrinder_problems(slug) ON DELETE CASCADE,
    removed_at TIMESTAMPTZ NOT NULL
);
