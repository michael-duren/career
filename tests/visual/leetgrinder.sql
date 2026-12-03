-- Leetgrinder attempts with finished analyses, which neither the workspace import nor the API can hold
-- (an analysis needs Claude). scripts/visual-tests.sh applies this after the seed. Dates are fixed and
-- before the fixture's week, so nothing here is dated by the server's today.
--
-- two-sum: the analysis judged the stated time wrong, so the attempt offers "Revise your complexity".
-- valid-anagram: the same verdict, already answered with a revision.
INSERT INTO leetgrinder_problems(slug) VALUES ('two-sum'), ('valid-anagram') ON CONFLICT (slug) DO NOTHING;

INSERT INTO leetgrinder_attempts(id, problem_slug, outcome, minutes, assisted, notes, revision, source, created_at, marked_at, time_complexity, space_complexity, code, code_language)
VALUES
  ('0b7e6a52-1d1f-4c4e-9a59-3f0c8b6f2a01', 'two-sum', 'solved', 18, false, '', '0b7e6a52-1d1f-4c4e-9a59-3f0c8b6f2a11', 'extension',
   '2026-11-10 18:00:00-06', '2026-11-10 18:00:00-06', 'O(n)', 'O(1)',
   E'class Solution:\n    def twoSum(self, nums, target):\n        for i in range(len(nums)):\n            for j in range(i + 1, len(nums)):\n                if nums[i] + nums[j] == target:\n                    return [i, j]',
   'python3'),
  ('0b7e6a52-1d1f-4c4e-9a59-3f0c8b6f2a02', 'valid-anagram', 'solved', 9, false, '', '0b7e6a52-1d1f-4c4e-9a59-3f0c8b6f2a12', 'extension',
   '2026-11-11 18:00:00-06', '2026-11-11 18:00:00-06', 'O(n)', 'O(1)',
   E'class Solution:\n    def isAnagram(self, s, t):\n        return sorted(s) == sorted(t)',
   'python3');

UPDATE leetgrinder_attempts SET revised_time = 'O(n log n)', revised_space = 'O(n)', revised_at = '2026-11-12 09:00:00-06'
WHERE id = '0b7e6a52-1d1f-4c4e-9a59-3f0c8b6f2a02';

INSERT INTO leetgrinder_analyses(attempt_id, code_sha256, status, tries, actual_time, actual_space, time_matches, space_matches, optimal, explanation, model, updated_at)
SELECT id, input_sha256, 'done', 1, v.actual_time, v.actual_space, false, v.space_matches, false, v.explanation, 'visual-fixture', created_at + interval '1 minute'
FROM leetgrinder_attempts
JOIN (VALUES
  ('0b7e6a52-1d1f-4c4e-9a59-3f0c8b6f2a01'::uuid, 'O(n²)', 'O(1)', true,
   'The nested loops compare every pair of indices, so time is quadratic. Only two indices are kept, so space is constant. A hash map from value to index finds each complement in one pass, in O(n) time and O(n) space.'),
  ('0b7e6a52-1d1f-4c4e-9a59-3f0c8b6f2a02'::uuid, 'O(n log n)', 'O(n)', false,
   'Sorting both strings dominates, so time is O(n log n), and sorted() builds new lists, so space is O(n). Counting letters in one pass is O(n) time with a fixed-size table.')
) AS v(id, actual_time, actual_space, space_matches, explanation) USING (id);
