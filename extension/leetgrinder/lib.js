// Pure helpers shared by the background worker, content script, and options
// page. No browser APIs here so `node --test` can exercise them.
(function (root) {
  'use strict';

  const NUDGE_MINUTES = 25;
  const MAX_MINUTES = 240;
  const MAX_NOTES = 2000;
  const CORRECTNESS_FIELDS = [
    { name: 'claim', label: 'Claim', hint: 'What exactly does my algorithm guarantee?' },
    {
      name: 'invariant',
      label: 'Invariant / induction hypothesis / recurrence relation',
      hint: 'What remains true throughout the algorithm?',
    },
    { name: 'initially', label: '1. Initially...', hint: 'Why does it hold initially?' },
    { name: 'afterStep', label: '2. After one step...', hint: 'Why does one step preserve it?' },
    { name: 'therefore', label: '3. Therefore...', hint: 'What follows from initialization and preservation?' },
    {
      name: 'termination',
      label: 'Termination',
      hint: 'When the algorithm ends, why does this imply the answer is correct?',
    },
  ];

  const SLUG = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;
  const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
  const TOKEN = /^lg_[A-Za-z0-9_-]{43}$/;
  const OUTCOMES = ['solved', 'struggled', 'unfinished'];
  // APPROACHES are the learner's own verdicts on their solution; "" is not stated.
  const APPROACHES = ['', 'optimal', 'suboptimal'];

  // Complexity rules mirror internal/leetgrinder/complexity.go; both run
  // test/complexity-vectors.json.
  const COMPLEXITIES = ['O(1)', 'O(log n)', 'O(√n)', 'O(n)', 'O(n log n)', 'O(n²)', 'O(n³)', 'O(2ⁿ)', 'O(n!)'];
  const MAX_COMPLEXITY = 40;
  const SPELLINGS = [
    ['nlogn', 'n log n'],
    ['logn', 'log n'],
    ['n^2', 'n²'],
    ['n^3', 'n³'],
    ['2^n', '2ⁿ'],
  ];
  const CONTROL = /\p{Cc}/u;
  const MAX_CODE_BYTES = 64 * 1024;
  // The app's API body limit. Payloads over it are refused before sending.
  const MAX_BODY_BYTES = 128 * 1024;
  const CODE_LANGUAGE = /^[A-Za-z0-9_+#.-]{1,32}$/;
  const SUBMISSION_ID = /^[0-9]{1,20}$/;
  const MAX_STATUS = 64;
  // Problem metadata limits mirror internal/leetgrinder/catalog.go.
  const MAX_TITLE = 200;
  const MAX_TOPICS = 20;
  const MAX_TOPIC = 60;
  const MAX_NUMBER = 100000;
  const DIFFICULTIES = ['', 'Easy', 'Medium', 'Hard'];
  const LANGUAGE_LABELS = {
    c: 'C',
    cpp: 'C++',
    csharp: 'C#',
    dart: 'Dart',
    elixir: 'Elixir',
    go: 'Go',
    erlang: 'Erlang',
    golang: 'Go',
    java: 'Java',
    javascript: 'JavaScript',
    kotlin: 'Kotlin',
    php: 'PHP',
    python: 'Python',
    python3: 'Python3',
    racket: 'Racket',
    ruby: 'Ruby',
    rust: 'Rust',
    scala: 'Scala',
    swift: 'Swift',
    typescript: 'TypeScript',
    text: 'Plain text',
  };
  // PASTE_LANGUAGES are the choices for code pasted into the log panel.
  const PASTE_LANGUAGES = [
    'python3',
    'java',
    'cpp',
    'c',
    'csharp',
    'javascript',
    'typescript',
    'golang',
    'rust',
    'kotlin',
    'swift',
    'ruby',
    'scala',
    'php',
    'dart',
    'elixir',
    'erlang',
    'racket',
    'text',
  ];

  // normalizeComplexity returns the canonical spelling of a stated
  // complexity, "" when nothing is stated, or null when it is not O(...) in
  // at most 40 characters.
  function normalizeComplexity(input) {
    if (typeof input !== 'string') return null;
    let s = input
      .split(/[ \t\n\r\f\v]+/)
      .filter(Boolean)
      .join(' ');
    if (s === '') return '';
    if (s.startsWith('o(')) s = 'O(' + s.slice(2);
    for (const [from, to] of SPELLINGS) s = s.split(from).join(to);
    if ([...s].length > MAX_COMPLEXITY || s.length < 4 || !s.startsWith('O(') || !s.endsWith(')') || CONTROL.test(s))
      return null;
    return s;
  }

  const needsComplexity = outcome => outcome === 'solved' || outcome === 'struggled';

  function utf8Bytes(s) {
    return new TextEncoder().encode(s).length;
  }

  function validCode(code, lang) {
    if (typeof code !== 'string' || typeof lang !== 'string') return false;
    if (code === '') return lang === '';
    return CODE_LANGUAGE.test(lang) && !code.includes('\u0000') && utf8Bytes(code) <= MAX_CODE_BYTES;
  }

  // cleanCapture checks a page-world "submission" message. Page scripts can
  // forge these, so only exactly this shape, for the problem on screen, with
  // bounded sizes, is accepted; the learner still sees and confirms the code.
  function cleanCapture(data, slug) {
    if (!data || typeof data !== 'object' || Array.isArray(data)) return null;
    if (Object.keys(data).sort().join(',') !== 'code,lang,slug,source,status,submissionId,type') return null;
    if (data.source !== 'leetgrinder-detect' || data.type !== 'submission') return null;
    if (typeof data.slug !== 'string' || data.slug !== slug || !SLUG.test(data.slug)) return null;
    if (typeof data.submissionId !== 'string' || !SUBMISSION_ID.test(data.submissionId)) return null;
    if (typeof data.status !== 'string' || data.status.length > MAX_STATUS || CONTROL.test(data.status)) return null;
    if (typeof data.code !== 'string' || data.code === '' || !validCode(data.code, data.lang)) return null;
    return { slug: data.slug, submissionId: data.submissionId, status: data.status, lang: data.lang, code: data.code };
  }

  // captureIssue says why a "submission" message for the problem on screen
  // was not captured, for the log panel, or "" when cleanCapture would take
  // it or it is not about this problem.
  function captureIssue(data, slug) {
    if (
      !data ||
      typeof data !== 'object' ||
      data.type !== 'submission' ||
      data.slug !== slug ||
      cleanCapture(data, slug)
    )
      return '';
    if (typeof data.code === 'string' && utf8Bytes(data.code) > MAX_CODE_BYTES) return TOO_LARGE;
    if (typeof data.code === 'string' && data.code === '') return 'the submission had no code';
    if (typeof data.lang !== 'string' || !CODE_LANGUAGE.test(data.lang)) return 'its language was not recognised';
    return 'the submission could not be read';
  }

  // TOO_LARGE is captureIssue's reason for oversized code.
  const TOO_LARGE = 'the code is over 64 KiB';

  // codeStatus is the log panel's line about code when none was captured:
  // why, when a submission on this problem was seen but not captured.
  // Oversized code cannot be pasted either, so it asks for a shorter version.
  function codeStatus(issue) {
    if (issue === TOO_LARGE) return `Code not captured: ${issue}. Paste a shorter version below to save it.`;
    return issue
      ? `Code not captured: ${issue}. Paste it below to save it.`
      : 'No code was captured for this attempt. Paste it below to save it.';
  }

  // nextCapture is the capture state after a "submission" message: a
  // capturable one replaces the capture and clears the issue; one for this
  // problem that cannot be captured clears the capture too, so an older
  // submission's code is never offered for a newer one, and records why.
  // Anything else leaves the state as it was.
  function nextCapture(state, message, slug) {
    const cleaned = cleanCapture(message, slug);
    if (cleaned) return { capture: cleaned, issue: '' };
    const issue = captureIssue(message, slug);
    return issue ? { capture: null, issue } : state;
  }

  // pastedCode checks code pasted into the log panel. It returns
  // {capture: null} when nothing was pasted, {capture} shaped like a
  // captured submission otherwise, or {error}.
  function pastedCode(code, lang, slug) {
    if (typeof code !== 'string' || code.trim() === '') return { capture: null };
    if (!PASTE_LANGUAGES.includes(lang)) return { error: "Choose the pasted code's language." };
    if (code.includes('\u0000')) return { error: 'The pasted code contains a null character.' };
    if (utf8Bytes(code) > MAX_CODE_BYTES) return { error: `The pasted code is over ${formatBytes(MAX_CODE_BYTES)}.` };
    return { capture: { slug, submissionId: '', status: 'Pasted', lang, code } };
  }

  // codeSource picks the code an attempt carries: pasted code when there is
  // some (sent even if the captured code is unticked), else the captured
  // submission when ticked.
  function codeSource(pasted, captured, includeCaptured) {
    if (pasted) return { source: pasted, withCode: true };
    return { source: captured || null, withCode: Boolean(captured && includeCaptured) };
  }

  // prefillFrom is the log panel's prefill from a problem timer: active
  // minutes, the outcome they suggest (or outcome when given), open
  // minutes, and whether help was opened.
  // An interview run prefills its own time instead, with interview set; it
  // suggests solved when the run fit its length.
  function prefillFrom(timer, now, outcome, nudgeMinutes = NUDGE_MINUTES) {
    const t = timer && typeof timer === 'object' ? timer : { startedAt: now, activeMs: 0 };
    const iv = t.interview;
    if (iv) {
      const ms = interviewElapsed(iv, now);
      return {
        outcome: outcome || (ms <= iv.totalMs ? 'solved' : 'struggled'),
        minutes: minutesFromMs(ms),
        openMinutes: elapsedMinutes(openedAt(t), now),
        assisted: Boolean(t.assisted),
        interview: true,
        interviewMinutes: Math.round(iv.totalMs / 60000),
      };
    }
    const minutes = activeMinutes(t, now);
    return {
      outcome: outcome || inferOutcome(minutes, nudgeMinutes),
      minutes,
      openMinutes: elapsedMinutes(openedAt(t), now),
      assisted: Boolean(t.assisted),
      interview: false,
    };
  }

  function languageLabel(lang) {
    return Object.prototype.hasOwnProperty.call(LANGUAGE_LABELS, lang) ? LANGUAGE_LABELS[lang] : lang;
  }

  function formatBytes(n) {
    return n < 1024 ? `${n} B` : `${(n / 1024).toFixed(1)} KB`;
  }

  // cleanMetadata returns {number, title, difficulty, topics:[{slug,name}]}
  // with only valid, bounded values, or null when the shape is wrong. The
  // app validates the same rules again.
  function cleanMetadata(m) {
    if (!m || typeof m !== 'object' || Array.isArray(m)) return null;
    const title = typeof m.title === 'string' ? m.title.trim() : '';
    const number = m.number === undefined ? 0 : m.number;
    const difficulty = m.difficulty === undefined ? '' : m.difficulty;
    if (!Number.isInteger(number) || number < 0 || number > MAX_NUMBER) return null;
    if ([...title].length > MAX_TITLE || CONTROL.test(title)) return null;
    if (!DIFFICULTIES.includes(difficulty)) return null;
    const topics = [];
    const seen = new Set();
    for (const t of Array.isArray(m.topics) ? m.topics : []) {
      if (!t || typeof t.slug !== 'string' || typeof t.name !== 'string') return null;
      const name = t.name.trim();
      if (!SLUG.test(t.slug) || t.slug.length > MAX_TOPIC || [...name].length > MAX_TOPIC || CONTROL.test(name))
        return null;
      if (!seen.has(t.slug)) {
        seen.add(t.slug);
        topics.push({ slug: t.slug, name });
      }
    }
    if (topics.length > MAX_TOPICS) return null;
    return { number, title, difficulty, topics };
  }

  // metadataFromGraphQL reads LeetCode's question(titleSlug) response, or
  // returns null when it names no problem or has an unexpected shape.
  function metadataFromGraphQL(json) {
    const q = json && json.data && json.data.question;
    if (!q || typeof q !== 'object') return null;
    const id = /^[0-9]{1,6}$/.test(String(q.questionFrontendId || '')) ? Number(q.questionFrontendId) : 0;
    const topics = Array.isArray(q.topicTags) ? q.topicTags.map(t => ({ slug: t && t.slug, name: t && t.name })) : [];
    const m = cleanMetadata({ number: id, title: q.title, difficulty: q.difficulty, topics });
    return m && m.title ? m : null;
  }

  // GRAPHQL_QUERY asks LeetCode for one problem's metadata.
  const GRAPHQL_QUERY =
    'query questionData($titleSlug: String!) { question(titleSlug: $titleSlug) { questionFrontendId title difficulty topicTags { slug name } } }';

  // attemptProblem explains why an attempt cannot be sent, or returns "".
  function attemptProblem(a) {
    if (!a || typeof a !== 'object') return 'Invalid attempt.';
    if (typeof a.id !== 'string' || !UUID.test(a.id)) return 'Invalid attempt id.';
    if (typeof a.problemSlug !== 'string' || !SLUG.test(a.problemSlug) || a.problemSlug.length > 100)
      return 'Invalid problem.';
    if (!OUTCOMES.includes(a.outcome)) return 'Choose an outcome.';
    if (!Number.isInteger(a.minutes) || a.minutes < 1 || a.minutes > MAX_MINUTES)
      return `Minutes must be a whole number from 1 to ${MAX_MINUTES}.`;
    if (typeof a.assisted !== 'boolean' || typeof a.isReview !== 'boolean') return 'Invalid attempt.';
    // Both are optional, so the payload works with servers that predate them.
    if (
      (a.wantsReview !== undefined && typeof a.wantsReview !== 'boolean') ||
      (a.approach !== undefined && !APPROACHES.includes(a.approach)) ||
      (a.interview !== undefined && typeof a.interview !== 'boolean')
    )
      return 'Invalid attempt.';
    if (typeof a.notes !== 'string' || [...a.notes].length > MAX_NOTES || a.notes.includes('\u0000'))
      return `Keep notes to ${MAX_NOTES} characters or fewer.`;
    for (const { name } of CORRECTNESS_FIELDS) {
      const value = a[name];
      if (value !== undefined && (typeof value !== 'string' || [...value].length > 2000 || value.includes('\u0000')))
        return 'Keep each correctness answer to 2,000 characters or fewer.';
    }
    const time = normalizeComplexity(a.timeComplexity);
    const space = normalizeComplexity(a.spaceComplexity);
    if (time === null || space === null)
      return 'Write complexity like O(m·n): start with O( and end with ), in 40 characters or fewer.';
    if (needsComplexity(a.outcome) && (time === '' || space === ''))
      return 'Choose the time and space complexity. Both are required for solved and struggled attempts.';
    if (!validCode(a.code, a.codeLanguage))
      return 'The captured code is invalid or over 64 KB. Leave it out and try again.';
    if (a.problem !== undefined && !cleanMetadata(a.problem)) return 'Invalid problem details.';
    return '';
  }

  function bodyTooLarge(a) {
    return utf8Bytes(JSON.stringify(a)) > MAX_BODY_BYTES;
  }

  // buildAttempt assembles the API payload from the panel's fields. The code
  // is attached only when the learner kept it, it belongs to this problem,
  // and the whole body fits the API's limit.
  function buildAttempt(fields, capture, includeCode) {
    const a = {
      id: fields.id,
      problemSlug: fields.problemSlug,
      outcome: fields.outcome,
      minutes: fields.minutes,
      assisted: fields.assisted,
      notes: fields.notes,
      isReview: fields.isReview,
      timeComplexity: normalizeComplexity(fields.timeComplexity) ?? fields.timeComplexity,
      spaceComplexity: normalizeComplexity(fields.spaceComplexity) ?? fields.spaceComplexity,
      code: '',
      codeLanguage: '',
    };
    // Unset self-assessments are left out, so servers without them still
    // accept the attempt.
    if (fields.wantsReview) a.wantsReview = true;
    if (fields.approach) a.approach = fields.approach;
    // The app must know interview (migration 044): its API refuses unknown
    // fields, so it is sent only when set.
    if (fields.interview) a.interview = true;
    for (const { name } of CORRECTNESS_FIELDS) if (fields[name]) a[name] = fields[name];
    const meta = cleanMetadata(fields.problem);
    if (meta) a.problem = meta;
    if (includeCode && capture && capture.slug === fields.problemSlug) {
      const withCode = { ...a, code: capture.code, codeLanguage: capture.lang };
      if (!bodyTooLarge(withCode)) return withCode;
    }
    return a;
  }

  // siteOf names the problem site a page URL belongs to: "leetcode",
  // "neetcode", or null.
  function siteOf(url) {
    let u;
    try {
      u = new URL(String(url || ''));
    } catch {
      return null;
    }
    if (u.protocol !== 'https:' || u.port) return null;
    if (u.hostname === 'leetcode.com') return 'leetcode';
    if (u.hostname === 'neetcode.io') return 'neetcode';
    return null;
  }

  function pathSlug(path) {
    const m = /^\/problems\/([^/]+)(?:\/|$)/.exec(path || '');
    return m && SLUG.test(m[1]) && m[1].length <= 100 ? m[1] : null;
  }

  // NEETCODE_ONLY starts the app's slug for a NeetCode problem with no
  // LeetCode match (neetcode.io/problems/heap is "neetcode-heap"), matching
  // the server's leetgrinder.NeetCodeOnlyPrefix.
  const NEETCODE_ONLY = 'neetcode-';

  // neetcodeProblem maps a NeetCode problem slug to the app's problem:
  // {slug, metadata} with the LeetCode problem it mirrors (from the table in
  // neetcode-slugs.js), or {slug: "neetcode-" + ncSlug, metadata: null} for
  // a NeetCode-only problem, or null for an invalid slug.
  function neetcodeProblem(ncSlug) {
    const table = root.LeetgrinderNeetCodeSlugs;
    if (typeof ncSlug !== 'string') return null;
    if (!table || !Object.prototype.hasOwnProperty.call(table, ncSlug)) {
      const slug = NEETCODE_ONLY + ncSlug;
      return validSlug(slug) ? { slug, metadata: null } : null;
    }
    const [slug, number, title, difficulty] = table[ncSlug];
    const metadata = cleanMetadata({ number, title, difficulty, topics: [] });
    return validSlug(slug) && metadata ? { slug, metadata } : null;
  }

  // problemFromPath returns the problem at a URL path on the given site as
  // {slug, metadata}: the app's slug (see neetcodeProblem), and on NeetCode
  // the metadata known from the slug table (null on LeetCode, which is asked
  // instead).
  function problemFromPath(path, site = 'leetcode') {
    const slug = pathSlug(path);
    if (!slug) return null;
    if (site === 'leetcode') return { slug, metadata: null };
    return site === 'neetcode' ? neetcodeProblem(slug) : null;
  }

  // slugFromPath returns the app's slug of the problem at a URL path.
  function slugFromPath(path, site = 'leetcode') {
    const p = problemFromPath(path, site);
    return p ? p.slug : null;
  }

  // isAssistPath is true on a problem's Solutions or Editorial tab
  // (LeetCode), or its Solution tab (NeetCode).
  function isAssistPath(path, site = 'leetcode') {
    const tabs =
      site === 'neetcode'
        ? /^\/problems\/[^/]+\/solution(?:\/|$)/
        : /^\/problems\/[^/]+\/(?:solutions|editorial)(?:\/|$)/;
    return tabs.test(path || '');
  }

  // minutesFromMs rounds a duration to whole minutes within the API's range.
  function minutesFromMs(ms) {
    const minutes = Math.round(ms / 60000);
    if (!Number.isFinite(minutes)) return 1;
    return Math.min(MAX_MINUTES, Math.max(1, minutes));
  }

  // elapsedMinutes is the wall-clock time the problem has been open.
  function elapsedMinutes(startedAt, now) {
    return minutesFromMs(now - startedAt);
  }

  // Active time counts only while the page is visible and the learner has
  // used the keyboard, mouse or scroll within ACTIVE_IDLE_MS. Ten minutes
  // covers thinking time without typing; the cost is that a break after the
  // last input still counts for up to ten minutes. Content scripts sample
  // every 30 seconds. Each tab has its own previous-sample time, and one
  // sample credits at most SAMPLE_MAX_CREDIT_MS (a heartbeat plus slack for a slow page), so
  // sleep or a long-closed tab adds little. Credit is the union of the
  // intervals tabs report, so two visible tabs never count twice.
  const ACTIVE_IDLE_MS = 10 * 60000;
  const SAMPLE_MAX_CREDIT_MS = 90000;
  const TAB_STALE_MS = 10 * 60000;

  // validSample accepts {visible, lastInputAt} from a content script and
  // clamps lastInputAt to now. It returns null for anything else.
  function validSample(sample, now) {
    if (!sample || typeof sample !== 'object' || typeof sample.visible !== 'boolean') return null;
    if (!Number.isFinite(sample.lastInputAt)) return null;
    return { visible: sample.visible, lastInputAt: Math.min(sample.lastInputAt, now) };
  }

  // creditActive returns the timer with the time since tabId's previous
  // sample added to activeMs when the page was visible, limited to the
  // window ending ACTIVE_IDLE_MS after the last input and to one heartbeat.
  // timer.tabs maps tab ids to their previous sample time, and creditedTo is
  // the end of the latest credited interval, so overlapping tabs add once.
  // A clock that went backward credits nothing and resets the tab's mark.
  // Timers saved without activeMs keep their wall-clock time so far.
  //
  // openedAt is when the problem was first opened and is never rebased; open
  // time and the 12-hour max age use it. startedAt is the baseline for the
  // wall-clock cap on active time. A backward step within SAMPLE_MAX_CREDIT_MS
  // (NTP slew) only clamps the stored marks to now. A larger one is a clock
  // jump: startedAt moves to now and carriedMs keeps the active time earned
  // so far, and openedAt shifts by the step so open time and max age continue
  // as if the gap never happened. The first sample after a jump credits nothing (bounded loss of
  // under one heartbeat). A paused timer (see setPaused) credits nothing.
  function creditActive(timer, sample, now, tabId = 0) {
    const finite = Number.isFinite;
    const origStart = finite(timer.startedAt) ? timer.startedAt : now;
    const storedOpenedAt = finite(timer.openedAt) ? timer.openedAt : origStart;
    let ahead = Math.max(origStart, finite(timer.creditedTo) ? timer.creditedTo : 0) - now;
    for (const at of Object.values(timer.tabs || {})) if (finite(at)) ahead = Math.max(ahead, at - now);
    const jumped = ahead > SAMPLE_MAX_CREDIT_MS;
    // On a jump the unobserved gap counts as zero: shift openedAt by the step
    // so open time and the max age stay continuous (and never ahead of now).
    let lastSeen = finite(timer.lastSeenAt)
      ? timer.lastSeenAt
      : Math.max(origStart, finite(timer.creditedTo) ? timer.creditedTo : 0);
    for (const at of Object.values(timer.tabs || {}))
      if (!finite(timer.lastSeenAt) && finite(at)) lastSeen = Math.max(lastSeen, at);
    const openedAt = jumped ? Math.min(now, storedOpenedAt + (now - lastSeen)) : storedOpenedAt;
    const tabs = {};
    for (const [id, at] of Object.entries(timer.tabs || {})) {
      if (!finite(at) || now - at > TAB_STALE_MS || (jumped && at > now)) continue;
      tabs[id] = Math.min(at, now);
    }
    const since = Object.hasOwn(tabs, tabId) ? tabs[tabId] : now;
    // Computed before any rebase so a legacy timer keeps its wall-clock time.
    const legacyRef = jumped && finite(timer.lastSeenAt) ? timer.lastSeenAt : since;
    const earned = finite(timer.activeMs) ? timer.activeMs : Math.max(0, legacyRef - origStart);
    const startedAt = jumped ? now : origStart;
    let activeMs = earned;
    let creditedTo = finite(timer.creditedTo) ? Math.min(timer.creditedTo, now) : startedAt;
    if (sample && sample.visible && !timer.paused && since < now) {
      const end = Math.min(now, since + SAMPLE_MAX_CREDIT_MS, sample.lastInputAt + ACTIVE_IDLE_MS);
      const start = Math.max(since, creditedTo);
      if (end > start) {
        activeMs += end - start;
        creditedTo = end;
      }
    }
    tabs[tabId] = now;
    // Active time never exceeds wall-clock time since startedAt plus
    // carriedMs. earned already includes any earlier carry, so a jump
    // replaces carriedMs rather than adding to it.
    const carriedMs = jumped ? earned : finite(timer.carriedMs) ? timer.carriedMs : 0;
    activeMs = Math.min(activeMs, Math.max(0, now - startedAt) + carriedMs);
    return { ...timer, openedAt, startedAt, activeMs, carriedMs, creditedTo, tabs };
  }

  // setPaused pauses or resumes a timer from the banner's pause button.
  // Resuming moves creditedTo to now, so no tab's next sample credits time
  // from before the resume.
  // An interview run holds while paused.
  function setPaused(timer, paused, now) {
    const interview = timer.interview ? { interview: holdInterview(timer.interview, paused, now) } : {};
    if (paused) return { ...timer, ...interview, paused: true };
    const creditedTo = Number.isFinite(timer.creditedTo) ? Math.max(timer.creditedTo, now) : now;
    return { ...timer, ...interview, paused: false, creditedTo };
  }

  // newTimer is a running timer that starts now with no active time.
  function newTimer(now, nudged = false) {
    return {
      startedAt: now,
      openedAt: now,
      lastSeenAt: now,
      activeMs: 0,
      tabs: {},
      creditedTo: now,
      assisted: false,
      nudged,
    };
  }

  // restartTimer is the timer that replaces previous at now. After an attempt
  // is logged it is already nudged: the learner just finished. The banner's
  // restart button (manual) starts the same attempt over at 0:00, running
  // and nudging again at the nudge time, but keeps a hint or solution
  // already seen on a live timer. Either way an interview run ends.
  function restartTimer(previous, now, manual = false) {
    if (!manual) return newTimer(now, true);
    const live = !timerExpired(previous, now);
    return { ...newTimer(now), assisted: live && Boolean(previous) && previous.assisted === true };
  }

  // openTime is when the problem was opened, for open minutes and max age.
  function openedAt(timer) {
    if (!timer) return NaN;
    return Number.isFinite(timer.openedAt) ? timer.openedAt : timer.startedAt;
  }

  // activeMs is the active time recorded on a timer. Timers without one fall
  // back to wall-clock time so they still nudge and prefill.
  function activeMs(timer, now) {
    if (!timer) return 0;
    if (Number.isFinite(timer.activeMs)) return Math.max(0, timer.activeMs);
    return Number.isFinite(timer.startedAt) ? Math.max(0, now - timer.startedAt) : 0;
  }

  function activeMinutes(timer, now) {
    return minutesFromMs(activeMs(timer, now));
  }

  // liveActiveMs estimates the timer's active time at now, for the banner's
  // running clock. snapshot is the timer as the background worker last
  // returned it at snapshotAt; the time since then is projected with the
  // worker's own rules (visible, input within ACTIVE_IDLE_MS, at most one
  // heartbeat's credit), so the next heartbeat only corrects it slightly.
  // A snapshot that holds no tab sample taken at snapshotAt, such as a fresh
  // restart, earns nothing at the next sample, so nothing is projected.
  // A paused snapshot projects nothing. counting reports whether the clock
  // is advancing.
  function liveActiveMs(snapshot, snapshotAt, sample, now) {
    const base = activeMs(snapshot, snapshotAt);
    const sampled = Boolean(snapshot) && !snapshot.paused && Object.values(snapshot.tabs || {}).includes(snapshotAt);
    if (!sampled || !sample || !sample.visible || !Number.isFinite(snapshotAt)) return { ms: base, counting: false };
    const start = Math.max(snapshotAt, Number.isFinite(snapshot.creditedTo) ? snapshot.creditedTo : snapshotAt);
    const end = Math.min(now, snapshotAt + SAMPLE_MAX_CREDIT_MS, sample.lastInputAt + ACTIVE_IDLE_MS);
    return {
      ms: base + Math.max(0, end - start),
      counting: now < sample.lastInputAt + ACTIVE_IDLE_MS && now < snapshotAt + SAMPLE_MAX_CREDIT_MS,
    };
  }

  // formatClock shows a duration as m:ss, or h:mm:ss from an hour.
  function formatClock(ms) {
    const total = Math.max(0, Math.floor((Number.isFinite(ms) ? ms : 0) / 1000));
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const ss = String(total % 60).padStart(2, '0');
    return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`;
  }

  // showOpenTime is true when the confirm panel should say how long the tab
  // was open because it differs from the active minutes.
  function showOpenTime(active, open) {
    return Number.isFinite(open) && open !== active;
  }

  // inferOutcome prefills the confirm panel after an Accepted submission.
  function inferOutcome(minutes, nudgeMinutes = NUDGE_MINUTES) {
    return minutes <= nudgeMinutes ? 'solved' : 'struggled';
  }

  // Open problem pages refresh lastSeenAt every 30 seconds. A timer whose
  // page has been gone this long, or that is older than a sitting, belongs to
  // an earlier visit and restarts.
  const TIMER_IDLE_MS = 30 * 60000;
  const TIMER_MAX_AGE_MS = 12 * 3600000;

  function timerExpired(timer, now) {
    if (!timer || !Number.isFinite(timer.startedAt)) return true;
    const seen = Number.isFinite(timer.lastSeenAt) ? timer.lastSeenAt : timer.startedAt;
    return now - seen > TIMER_IDLE_MS || now - openedAt(timer) > TIMER_MAX_AGE_MS;
  }

  // shouldNudge is true once the timer has nudgeMinutes of active time and
  // has not nudged yet. An interview run has its own phases and never nudges.
  function shouldNudge(timer, now, nudgeMinutes = NUDGE_MINUTES) {
    return Boolean(timer) && !timer.nudged && !timer.interview && activeMs(timer, now) >= nudgeMinutes * 60000;
  }

  // ---- Settings ------------------------------------------------------------

  // SETTINGS are the timer settings on the options page, kept in
  // storage.local: the nudge after this many active minutes, and the
  // default length of an interview run.
  const SETTINGS = {
    nudgeMinutes: { min: 5, max: 120, fallback: NUDGE_MINUTES },
    interviewMinutes: { min: 15, max: 90, fallback: 35 },
  };

  // validSetting is value when it is a whole number in the setting's range,
  // else null.
  function validSetting(name, value) {
    const range = SETTINGS[name];
    const n = typeof value === 'string' && value.trim() !== '' ? Number(value) : value;
    return range && Number.isInteger(n) && n >= range.min && n <= range.max ? n : null;
  }

  // cleanSettings reads stored settings, using each default where a value
  // is missing or out of range.
  function cleanSettings(stored) {
    const out = {};
    for (const [name, range] of Object.entries(SETTINGS))
      out[name] = validSetting(name, stored && stored[name]) ?? range.fallback;
    return out;
  }

  // ---- Interview mode ------------------------------------------------------

  // INTERVIEW_PHASES split a mock interview's time by weight, never below a
  // floor in minutes. At 35 minutes they are 5, 8, 12, 7 and 3.
  const INTERVIEW_PHASES = [
    {
      id: 'understand',
      label: 'Understand',
      weight: 5,
      floor: 2,
      cue: 'Read the problem out loud and say exactly what you return. Ask about the constraints: size of n, duplicates, negatives, empty input, sorted? Work 2–3 inputs by hand, one of them an edge case.',
    },
    {
      id: 'approach',
      label: 'Approach',
      weight: 8,
      floor: 3,
      cue: "Brute force first, then improve it. Talk through the pseudo code and state its time and space complexity. Get the interviewer's buy-in before you type.",
    },
    {
      id: 'code',
      label: 'Code',
      weight: 12,
      floor: 5,
      cue: 'Code what you just said. If the plan breaks, say so out loud instead of quietly redesigning.',
    },
    {
      id: 'trace',
      label: 'Trace',
      weight: 7,
      floor: 3,
      cue: 'Pick 1–2 interesting inputs: the easy case rarely finds the bug. Walk the interviewer through the CODE as written, line by line, saying what each variable holds. Not the pseudo code, not what you meant it to do.',
    },
    {
      id: 'wrap',
      label: 'Wrap up',
      weight: 3,
      floor: 1,
      cue: 'Final time and space complexity. Edge cases you missed. Follow-ups: bigger input, streaming, other trade-offs.',
    },
  ];

  // allocate splits units whole units across items by weight, giving each at
  // least its floor (in units). Shares under their floor are fixed at the
  // floor and the rest re-split; leftover units after rounding down go to
  // the largest remainders, ties to the heavier item. When the floors alone
  // exceed units, the floors are returned.
  function allocate(units, items) {
    const floors = items.map(item => item.floor);
    if (units <= floors.reduce((a, b) => a + b, 0)) return floors;
    const fixed = items.map(() => false);
    let remaining = units;
    for (let changed = true; changed;) {
      changed = false;
      const weight = items.reduce((sum, item, i) => (fixed[i] ? sum : sum + item.weight), 0);
      for (let i = 0; i < items.length; i++) {
        if (!fixed[i] && remaining * items[i].weight < floors[i] * weight) {
          fixed[i] = changed = true;
          remaining -= floors[i];
        }
      }
    }
    const free = items.map((_, i) => i).filter(i => !fixed[i]);
    const weight = free.reduce((sum, i) => sum + items[i].weight, 0);
    const out = floors.slice();
    let left = remaining;
    const rest = [];
    for (const i of free) {
      out[i] = Math.floor((remaining * items[i].weight) / weight);
      left -= out[i];
      rest.push({ i, r: (remaining * items[i].weight) % weight });
    }
    rest.sort((a, b) => b.r - a.r || items[b.i].weight - items[a.i].weight);
    for (let k = 0; k < left; k++) out[rest[k].i] += 1;
    return out;
  }

  // planPhases splits totalMs across the phases from index from on, in whole
  // unitMs (a minute for the plan shown before a run, a second for a re-plan
  // mid-run). It returns milliseconds per phase.
  function planPhases(totalMs, from = 0, unitMs = 60000) {
    const phases = INTERVIEW_PHASES.slice(from);
    const units = Math.max(0, Math.floor(totalMs / unitMs));
    const items = phases.map(p => ({ weight: p.weight, floor: Math.ceil((p.floor * 60000) / unitMs) }));
    return allocate(units, items).map(u => u * unitMs);
  }

  // startInterview starts an interview run of minutes on the timer at now.
  // Interview time is wall-clock time, since most phases are talking, and
  // holds only while the timer is paused. starts holds the run's elapsed
  // time when each phase reached began.
  // A run already going is kept, so a second tab or a double click cannot
  // reset it.
  function startInterview(timer, minutes, now) {
    if (timer.interview) return timer;
    return {
      ...timer,
      interview: {
        totalMs: minutes * 60000,
        startedAt: now,
        heldMs: 0,
        heldAt: timer.paused ? now : null,
        starts: [0],
        finishedMs: null,
      },
    };
  }

  // freshTimer replaces an expired timer at now. An interview run within the
  // timer's maximum age carries over, since its time is wall-clock: a closed
  // tab or a sleeping laptop does not end it. A held run stays held, and a
  // hint or solution seen during the run still marks it assisted.
  function freshTimer(stored, now) {
    const timer = newTimer(now);
    const iv = stored && stored.interview;
    if (!iv || !Number.isFinite(iv.startedAt) || now - iv.startedAt > TIMER_MAX_AGE_MS) return timer;
    return { ...timer, paused: Number.isFinite(iv.heldAt), assisted: stored.assisted === true, interview: iv };
  }

  // validTimerPatch accepts a timer update from a content script. An
  // interview start carries its length in minutes, within the options page's
  // range.
  function validTimerPatch(patch) {
    if (!patch || typeof patch !== 'object') return false;
    if (patch.interview === undefined) return true;
    if (patch.interview === 'start') return validSetting('interviewMinutes', patch.minutes) === patch.minutes;
    return patch.interview === 'next' || patch.interview === 'end';
  }

  // interviewElapsed is the run's time at now, leaving out paused stretches.
  function interviewElapsed(iv, now) {
    if (Number.isFinite(iv.finishedMs)) return iv.finishedMs;
    const end = Number.isFinite(iv.heldAt) ? iv.heldAt : now;
    return Math.max(0, end - iv.startedAt - iv.heldMs);
  }

  // nextPhase moves the run to its next phase, or finishes it from the last.
  // The phases after the one entered re-split the time that is left.
  function nextPhase(timer, now) {
    const iv = timer.interview;
    if (!iv || Number.isFinite(iv.finishedMs)) return timer;
    const elapsed = interviewElapsed(iv, now);
    if (iv.starts.length < INTERVIEW_PHASES.length)
      return { ...timer, interview: { ...iv, starts: [...iv.starts, elapsed] } };
    return { ...timer, interview: { ...iv, finishedMs: elapsed } };
  }

  // holdInterview pauses or resumes a run with the timer's pause button.
  function holdInterview(iv, paused, now) {
    if (!iv) return iv;
    if (paused) return Number.isFinite(iv.heldAt) ? iv : { ...iv, heldAt: now };
    if (!Number.isFinite(iv.heldAt)) return iv;
    return { ...iv, heldMs: iv.heldMs + Math.max(0, now - iv.heldAt), heldAt: null };
  }

  // interviewView describes a run at now for the banner and the interview
  // panel. The current phase's budget is its share of the time left when it
  // began; segments are the phases done (as long as they took), the current
  // one and the plan for the rest. leftMs is negative once over budget.
  function interviewView(iv, now) {
    if (!iv || !Array.isArray(iv.starts) || iv.starts.length === 0) return null;
    const elapsedMs = interviewElapsed(iv, now);
    const index = Math.min(iv.starts.length, INTERVIEW_PHASES.length) - 1;
    const phase = INTERVIEW_PHASES[index];
    const phaseStart = iv.starts[index];
    const plan = planPhases(iv.totalMs - phaseStart, index, 1000);
    const end = Number.isFinite(iv.finishedMs) ? iv.finishedMs : elapsedMs;
    const segments = INTERVIEW_PHASES.map((p, i) => {
      if (i < index) return { label: p.label, ms: iv.starts[i + 1] - iv.starts[i], state: 'done' };
      if (i === index && Number.isFinite(iv.finishedMs))
        return { label: p.label, ms: iv.finishedMs - phaseStart, state: 'done' };
      return { label: p.label, ms: plan[i - index], state: i === index ? 'current' : 'next' };
    });
    return {
      index,
      count: INTERVIEW_PHASES.length,
      label: phase.label,
      cue: phase.cue,
      budgetMs: plan[0],
      leftMs: plan[0] - (end - phaseStart),
      elapsedMs,
      totalMs: iv.totalMs,
      last: index === INTERVIEW_PHASES.length - 1,
      finished: Number.isFinite(iv.finishedMs),
      segments,
    };
  }

  // formatLeft shows a phase's time left, or how far over it is.
  function formatLeft(ms) {
    return ms >= 0 ? `${formatClock(ms)} left` : `${formatClock(-ms + 999)} over`;
  }

  // HOW_TO_SOLVE are the prompts behind the banner's How to solve button.
  const HOW_TO_SOLVE = [
    "What is the unknown? Say out loud exactly what I'm returning. Work 2–3 examples by hand.",
    'Have I seen a problem with the same unknown? Which pattern does this remind me of?',
    'Did I use all the data? An unused constraint (sorted, the size of n, a value range) is probably the key.',
    'Solve a simpler version. Try a smaller n, drop one constraint, or start with the brute force.',
    'Work backwards. If I already had the answer, what would the step just before it look like?',
  ];

  // DEBUG_STEPS are the steps behind the banner's Debug button.
  const DEBUG_STEPS = [
    'Stop guessing. Take the smallest input that fails.',
    'Make a table: a column for each variable and data structure, a row for each line that runs.',
    'Go through the code as written, line by line, not what you meant it to do. For each line, write down what it executes and what is in memory after it.',
    'The bug is on the first row where memory differs from what you expected. Fix that line, then trace the same input again.',
  ];

  // normalizeOrigin accepts https origins, or plain http only on loopback,
  // so the API token never crosses the network unencrypted.
  function normalizeOrigin(input) {
    let url;
    try {
      url = new URL(String(input || '').trim());
    } catch {
      return null;
    }
    const loopback = ['localhost', '127.0.0.1'].includes(url.hostname);
    if (url.protocol !== 'https:' && !(url.protocol === 'http:' && loopback)) return null;
    if (url.username || url.password) return null;
    return url.origin;
  }

  // originPattern is the host permission match pattern for an origin.
  // Match patterns cannot carry ports and match every port on the host.
  function originPattern(origin) {
    const url = new URL(origin);
    return `${url.protocol}//${url.hostname}/*`;
  }

  function validToken(token) {
    return TOKEN.test(String(token || ''));
  }

  // cleanAttempt returns a copy with only the API's fields and normalised
  // complexities, or null when any field is invalid or the body would be
  // over the API's limit. The background worker never forwards anything else.
  function cleanAttempt(a) {
    if (!a || typeof a !== 'object') return null;
    const text = v => (v === undefined ? '' : v);
    const out = {
      id: a.id,
      problemSlug: a.problemSlug,
      outcome: a.outcome,
      minutes: a.minutes,
      assisted: a.assisted,
      notes: a.notes,
      isReview: a.isReview,
      timeComplexity: text(a.timeComplexity),
      spaceComplexity: text(a.spaceComplexity),
      code: text(a.code),
      codeLanguage: text(a.codeLanguage),
    };
    for (const { name } of CORRECTNESS_FIELDS) if (a[name] !== undefined && a[name] !== '') out[name] = a[name];
    if (a.problem !== undefined) out.problem = a.problem;
    if (a.wantsReview !== undefined && a.wantsReview !== false) out.wantsReview = a.wantsReview;
    if (a.approach !== undefined && a.approach !== '') out.approach = a.approach;
    if (a.interview !== undefined && a.interview !== false) out.interview = a.interview;
    if (attemptProblem(out)) return null;
    if (out.problem !== undefined) out.problem = cleanMetadata(out.problem);
    out.timeComplexity = normalizeComplexity(out.timeComplexity);
    out.spaceComplexity = normalizeComplexity(out.spaceComplexity);
    return bodyTooLarge(out) ? null : out;
  }

  // describeStatus turns an API result into a message for the learner.
  function describeStatus(status, error) {
    switch (status) {
      case 0:
        return error || 'Could not reach the Leetgrinder app.';
      case 401:
        return 'The app rejected the API token. Check the extension options.';
      case 409:
        return 'Saved earlier with different values. Check the history, or save this as a new attempt.';
      case 413:
        return 'The attempt is too large to save. Leave the code out and try again.';
      case 422:
        return error || 'The app could not accept this attempt.';
      default:
        return error || `The app answered with status ${status}.`;
    }
  }

  // ---- Badge, banner and popup (pure, so they can be tested) -------------

  const OUTCOME_LABELS = { solved: 'Solved', struggled: 'Struggled', unfinished: 'Unfinished' };
  const KIND_LABELS = { new: 'New', review: 'Review', practice: 'Practice' };
  const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

  const DISCARD_PROMPT = 'This attempt may not be saved yet. Discard it?';

  // panelCloses decides whether a close request ends the log panel. A locked
  // panel holds an attempt that may not be saved: Escape never closes it and
  // Dismiss needs the learner's confirmation, which confirmDiscard supplies.
  function panelCloses(trigger, locked, confirmDiscard) {
    if (!locked) return true;
    if (trigger === 'escape') return false;
    return Boolean(confirmDiscard && confirmDiscard(DISCARD_PROMPT));
  }

  function kindLabel(kind) {
    return Object.prototype.hasOwnProperty.call(KIND_LABELS, kind) ? KIND_LABELS[kind] : '';
  }

  function percent(f) {
    return `${Math.round((Number(f) || 0) * 100)}%`;
  }

  // shortDate turns "2026-10-14" into "Oct 14".
  function shortDate(iso) {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(iso || ''));
    return m ? `${MONTHS[Number(m[2]) - 1]} ${Number(m[3])}` : '';
  }

  // daysAgo counts whole days between an ISO instant and now, both in local time.
  function daysAgo(iso, now) {
    const then = new Date(iso);
    if (Number.isNaN(then.getTime())) return null;
    const start = d => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
    return Math.max(0, Math.round((start(new Date(now)) - start(then)) / 86400000));
  }

  // badgeState is the toolbar badge for a /today response, or for an error
  // when today is null.
  function badgeState(today) {
    if (!today || typeof today !== 'object') {
      return { text: '?', color: '#71717a', title: 'Leetgrinder: not connected. Check the extension options.' };
    }
    if (today.met) return { text: '✓', color: '#16a34a', title: "Leetgrinder: today's goal is met." };
    const n = Math.max(0, Number(today.remaining) || 0);
    return { text: String(n), color: '#2563eb', title: `Leetgrinder: ${n} left for today's goal.` };
  }

  // bannerState is the on-page pill for a problem status response.
  function bannerState(info, now) {
    if (!info || typeof info !== 'object') return null;
    let label;
    if (info.todaysPick && info.attemptedToday) label = "Today's review · done";
    else if (info.todaysPick) label = "Today's review";
    else if (info.status === 'due' && info.flagReason) label = info.flagReason;
    else if (info.status === 'due') label = `Review due · recall ${percent(info.recall)}`;
    else if (info.status === 'notDue') {
      const days = daysAgo(info.lastAttemptedAt, now);
      const when = days === null ? 'Reviewed' : days === 0 ? 'Reviewed today' : `Reviewed ${days} d ago`;
      label = info.nextDue ? `${when} · next due ${shortDate(info.nextDue)}` : when;
    } else label = 'New';
    return { label, summary: attemptSummary(info.latestAttempt) };
  }

  // attemptSummary reads "Struggled · 32 min · O(n log n)/O(n)".
  function attemptSummary(a) {
    if (!a || typeof a !== 'object') return '';
    const parts = [OUTCOME_LABELS[a.outcome] || 'Attempt'];
    if (Number.isInteger(a.minutes)) parts.push(`${a.minutes} min`);
    if (a.timeComplexity || a.spaceComplexity) parts.push(`${a.timeComplexity || '?'}/${a.spaceComplexity || '?'}`);
    return parts.join(' · ');
  }

  // problemURL is the page of an app problem slug: NeetCode's for a
  // NeetCode-only problem, LeetCode's otherwise.
  function problemURL(slug) {
    if (slug.startsWith(NEETCODE_ONLY))
      return `https://neetcode.io/problems/${encodeURIComponent(slug.slice(NEETCODE_ONLY.length))}`;
    return `https://leetcode.com/problems/${encodeURIComponent(slug)}/`;
  }

  // popupModel shapes a /today response for the popup: progress lines, the
  // picks and the first ten due problems with their problem links.
  function popupModel(today, origin) {
    const item = r => ({
      title: String(r.title || r.slug),
      url: problemURL(String(r.slug || '')),
      reason: String(r.reason || ''),
      done: Boolean(r.done),
    });
    const goal = today.goal || {};
    const done = today.done || {};
    return {
      status: today.met ? 'Goal met' : `${Number(today.remaining) || 0} to go`,
      progress: [
        `New ${done.new || 0}/${goal.new || 0}`,
        `Review ${done.review || 0}/${goal.review || 0}`,
        `Bonus ${done.bonus || 0}`,
      ],
      streak: `Streak ${today.streak || 0} ${today.streak === 1 ? 'day' : 'days'}`,
      picks: (Array.isArray(today.picks) ? today.picks : []).filter(r => r && validSlug(r.slug)).map(item),
      due: (Array.isArray(today.due) ? today.due : [])
        .filter(r => r && validSlug(r.slug))
        .slice(0, 10)
        .map(item),
      dueCount: Number(today.dueCount) || 0,
      dashboard: origin ? `${origin}/leetgrinder` : '',
    };
  }

  // ---- Outbox (attempts waiting for the app) ---------------------------

  const OUTBOX_KEY = 'outbox';
  // At most this many attempts wait; storage.local holds 10 MB and each
  // attempt is at most 128 KiB.
  const MAX_OUTBOX = 50;

  // outboxRetryable reports whether a failed send may succeed later without
  // changing the attempt: the app was unreachable or failed (0, 408, 429,
  // 5xx), rejected the token (401, fixed in the options), refused the
  // request's origin (403), or had no such route (404, as during a deploy).
  // Other answers are final.
  function outboxRetryable(status) {
    return (
      status === 0 ||
      status === 401 ||
      status === 403 ||
      status === 404 ||
      status === 408 ||
      status === 429 ||
      status >= 500
    );
  }

  // createOutbox keeps confirmed attempts in storage until the app accepts
  // them, so a closed tab, a reload or app downtime loses nothing. storage
  // is ext.storage.local; post sends one attempt and resolves to the api()
  // result. Attempt ids make every resend idempotent. Writes run one at a
  // time; only the background worker creates an outbox.
  function createOutbox(storage, post, now = Date.now) {
    let chain = Promise.resolve();
    const locked = fn => {
      const run = chain.then(fn);
      chain = run.catch(() => {
        // The caller handles run's error; the chain only waits for it to settle.
      });
      return run;
    };
    const read = async () => {
      const box = (await storage.get(OUTBOX_KEY))[OUTBOX_KEY];
      return box && typeof box === 'object' && !Array.isArray(box) ? box : {};
    };
    const update = (id, change) =>
      locked(async () => {
        const box = await read();
        const next = change(box[id]);
        if (next === box[id]) return;
        const rest = Object.fromEntries(Object.entries(box).filter(([key]) => key !== id));
        await storage.set({ [OUTBOX_KEY]: next ? { ...box, [id]: next } : rest });
      });

    // deliver sends one stored attempt and records the answer. A final
    // answer drops the entry when dropFinal, else keeps it marked failed.
    async function deliver(id, attempt, dropFinal) {
      const res = await post(attempt);
      if (res.ok) {
        await update(id, () => undefined);
        return res;
      }
      const error = res.error || describeStatus(res.status, '');
      if (outboxRetryable(res.status)) {
        await update(id, e => e && { ...e, tries: (e.tries || 0) + 1, lastError: error });
        return { ...res, queued: true };
      }
      // A 409 on a resend means the app saved this id earlier (for example
      // when a timed-out send went through) and it was edited there since.
      const saved = !dropFinal && res.status === 409;
      await update(id, e => (dropFinal || saved ? undefined : e && { ...e, failed: error }));
      return res;
    }

    // submit stores a confirmed attempt, then sends it. The result is the
    // app's answer, with queued set when the attempt waits to be resent.
    // A final rejection is returned to the panel and not kept.
    async function submit(attempt) {
      let stored;
      try {
        stored = await locked(async () => {
          const box = await read();
          const existing = box[attempt.id];
          const waiting = Object.values(box).filter(e => e && !e.failed).length;
          if ((!existing || existing.failed) && waiting >= MAX_OUTBOX) return false;
          // A resend keeps the attempt's place in the queue.
          box[attempt.id] = { attempt, queuedAt: existing ? existing.queuedAt : now(), tries: 0 };
          await storage.set({ [OUTBOX_KEY]: box });
          return true;
        });
      } catch (err) {
        // Storage failed (for example a full quota): still send, unqueued,
        // so the panel keeps its own Retry.
        console.error('Leetgrinder outbox:', err);
        return post(attempt);
      }
      if (!stored)
        return {
          ok: false,
          status: 0,
          error: `${MAX_OUTBOX} attempts are already waiting to sync. Open the popup to check them.`,
        };
      return deliver(attempt.id, attempt, true);
    }

    let flushing = null;
    // flush resends every waiting attempt, oldest first, and resolves to how
    // many the app accepted. Calls during a flush share it. An attempt the
    // app rejects for good stays, marked failed, until it is discarded.
    function flush() {
      if (!flushing) {
        flushing = (async () => {
          const box = await read();
          const waiting = Object.entries(box)
            .filter(([, e]) => e && e.attempt && !e.failed)
            .sort(([, a], [, b]) => (a.queuedAt || 0) - (b.queuedAt || 0));
          let sent = 0;
          for (const [id, e] of waiting) {
            const res = await deliver(id, e.attempt, false);
            if (res.ok) sent++;
            // An unreachable app, a rejected token or a refused origin fails
            // the rest the same way. Other retryable answers (408, 429, 5xx)
            // may be about this attempt, so the pass moves on.
            else if (res.status === 0 || res.status === 401 || res.status === 403) break;
          }
          return sent;
        })().finally(() => {
          flushing = null;
        });
      }
      return flushing;
    }

    // summary lists what waits: a count of attempts still being retried with
    // the last error, and the attempts the app rejected.
    async function summary() {
      const entries = Object.values(await read()).filter(e => e && e.attempt);
      // A resend pass tries the oldest first, so its error is the latest.
      const pending = entries.filter(e => !e.failed).sort((a, b) => (a.queuedAt || 0) - (b.queuedAt || 0));
      const failed = entries
        .filter(e => e.failed)
        .map(e => ({
          id: e.attempt.id,
          slug: e.attempt.problemSlug,
          title: (e.attempt.problem && e.attempt.problem.title) || e.attempt.problemSlug,
          error: e.failed,
        }));
      return { pending: pending.length, lastError: pending.length ? pending[0].lastError || '' : '', failed };
    }

    // discard drops an attempt the app rejected; waiting ones are kept.
    const discard = id => update(id, e => (e && e.failed ? undefined : e));

    return { submit, flush, summary, discard };
  }

  // queuedMessage tells the learner that a send failed but the attempt is
  // kept and will sync on its own.
  function queuedMessage(res) {
    const why = (res && res.error) || describeStatus(res ? res.status : 0, '');
    return `${why} The attempt is saved in the extension and syncs automatically; you can close this panel. It counts on the day it syncs.`;
  }

  // outboxLines are the popup's sync lines for an outbox summary.
  function outboxLines(summary) {
    if (!summary || typeof summary !== 'object') return [];
    const lines = [];
    const n = Number(summary.pending) || 0;
    if (n > 0) {
      const waiting = `${n} ${n === 1 ? 'attempt' : 'attempts'} waiting to sync`;
      lines.push(summary.lastError ? `${waiting}. Last try: ${summary.lastError}` : `${waiting}.`);
    }
    return lines;
  }

  function validAttemptId(id) {
    return typeof id === 'string' && UUID.test(id);
  }

  function validSlug(s) {
    return typeof s === 'string' && SLUG.test(s) && s.length <= 100;
  }

  const lib = {
    NUDGE_MINUTES,
    MAX_MINUTES,
    MAX_NOTES,
    CORRECTNESS_FIELDS,
    siteOf,
    neetcodeProblem,
    problemURL,
    problemFromPath,
    slugFromPath,
    isAssistPath,
    ACTIVE_IDLE_MS,
    SAMPLE_MAX_CREDIT_MS,
    elapsedMinutes,
    validSample,
    creditActive,
    setPaused,
    newTimer,
    restartTimer,
    activeMs,
    activeMinutes,
    liveActiveMs,
    formatClock,
    openedAt,
    showOpenTime,
    inferOutcome,
    shouldNudge,
    timerExpired,
    SETTINGS,
    validSetting,
    cleanSettings,
    INTERVIEW_PHASES,
    allocate,
    planPhases,
    startInterview,
    freshTimer,
    validTimerPatch,
    interviewElapsed,
    nextPhase,
    holdInterview,
    interviewView,
    formatLeft,
    HOW_TO_SOLVE,
    DEBUG_STEPS,
    normalizeOrigin,
    originPattern,
    validToken,
    cleanAttempt,
    describeStatus,
    COMPLEXITIES,
    MAX_COMPLEXITY,
    MAX_CODE_BYTES,
    MAX_BODY_BYTES,
    normalizeComplexity,
    needsComplexity,
    utf8Bytes,
    cleanCapture,
    languageLabel,
    formatBytes,
    PASTE_LANGUAGES,
    pastedCode,
    codeSource,
    captureIssue,
    codeStatus,
    nextCapture,
    prefillFrom,
    attemptProblem,
    buildAttempt,
    cleanMetadata,
    metadataFromGraphQL,
    GRAPHQL_QUERY,
    validSlug,
    kindLabel,
    panelCloses,
    DISCARD_PROMPT,
    APPROACHES,
    shortDate,
    daysAgo,
    badgeState,
    bannerState,
    attemptSummary,
    popupModel,
    MAX_OUTBOX,
    outboxRetryable,
    createOutbox,
    outboxLines,
    validAttemptId,
    queuedMessage,
  };
  root.LeetgrinderLib = lib;
  if (typeof module === 'object' && module.exports) module.exports = lib;
})(globalThis);
