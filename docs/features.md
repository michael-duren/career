# Feature guide

What Career offers and how to use each part. Every feature is a **module** you can turn off in Settings → Modules;
a module that is off disappears from the menu, Home and search, and its data is kept for when you turn it back on.
Home, Search, Settings and Setup are always there.

The screenshots show the demo workspace used by the visual tests (`tests/visual/workspace.json`), in the Dark theme
at 1280×800, with the clock frozen at Wednesday 18 November 2026. To regenerate them, see
[Regenerating the screenshots](#regenerating-the-screenshots).

- [Getting started](#getting-started): sign in, setup, navigation, search
- [Home](#home)
- [Timeline](#timeline) and [Agent context](#agent-context)
- [Schedule](#schedule)
- [Leetgrinder](#leetgrinder)
- [Napkin math](#napkin-math)
- [Companies](#companies)
- [People](#people)
- [Bookshelf](#bookshelf)
- [Journal](#journal)
- [Notes](#notes)
- [Audio thoughts](#audio-thoughts)
- [Settings](#settings)
- [Also available](#also-available): MCP, the Leetgrinder extension, offline use

## Getting started

### Sign in

Career is a single-user app. Open it and sign in with the username and password set in `.env` (locally `admin` /
`password123` unless you chose others; see the [developer guide](developer.md#configuration)).

![Sign-in page](images/features/login.png)

### First-run setup

The first time you sign in, Setup walks you through five steps: **Focus**, **Modules**, **Connect**, **Theme** and
**First goal**.

1. Pick what you are working on (Interview prep, Learning, Networking, Planning my time, Reflecting). Each pick
   suggests the modules listed on its card.
2. Check the suggested modules and switch any on or off.
3. Connect optional services the chosen modules use, or skip them.
4. Choose a theme.
5. Add a first goal, or skip it.

Nothing but the theme is saved until **Finish**. On a new install, **Skip setup** turns every module on with the
Dark theme instead. Run setup again from Settings → General; a re-run offers **Exit setup**, which saves nothing.

![Setup, step 1: what are you working on?](images/features/setup.png)

### Navigating

The header lists Home and your modules in your chosen order; modules that do not fit are under **More**. On a phone
the tab bar at the bottom shows Home, your first three modules and More. The button beside the search box opens
Settings.

### Search

Press `/` (or click **Search everything**) and type. Results are grouped by module (goals, schedule sessions,
problems, companies, people, books, journal entries, notes, transcripts). Use the arrow keys to move, Enter to open
a result and Esc to close.

![Search results for "graph"](images/features/search.png)

## Home

Home (`/`) shows today at a glance.

- **Goal sessions** lists today's sessions from the weekly schedule. Check one off to record its planned time as
  done; uncheck it to clear that. Sessions from earlier in the week that were never checked off are listed under
  them, marked missed, so you can still check them. The next session is circled, and the note at the top right says
  how many are done and when the next one starts.
- **Active goals** shows each active goal's step progress from the Timeline.
- **Leetgrinder** shows your streak and today's new, review and due counts.
- **Napkin math** shows your last round and starts a mixed drill.

Each section is hidden while its module is off. **Plan →** opens the schedule and **Timeline →** the timeline.

![Home](images/features/home.png)

## Timeline

Timeline (`/timeline`) is where goals live: their dates, status and steps (mini goals). The rest of the app
(schedule, Home, agent context) reads goals from here.

1. Click **+ New goal**, or double-click empty space on the chart, to add a goal.
2. Pick a range with **Fit** (the goals' own dates) or 6 months to 10 years; **←**, **Today** and **→** move along
   the axis.
3. On desktop, drag a goal's span to move it, or drag its ends to change its dates.
4. Select a goal to see its steps under the chart; **Edit goal** (or double-clicking the goal) opens the editor for
   name, dates, status, steps and the rest.

The header counts active, planned, done and late goals.

![Goal timeline](images/features/timeline.png)

## Agent context

Agent context (`/agents`) renders your saved goals as Markdown or JSON, with rules for an AI assistant on how to
read them. Choose **Markdown** or **JSON** and click **Copy** to put the full output on the clipboard, then paste it
into a chat. The same output is served at `GET /api/agent-context`. It needs the Timeline module.

![Agent context](images/features/agents.png)

## Schedule

The weekly scheduler (`/weekly-scheduler`) plans goal work across the week and records what actually happened. It
needs the Timeline module.

1. Click **Add session**, or the **+** on a day, to plan time for a goal.
2. Drag a block to move it in 15-minute steps, or open it to edit it, record the work you actually did, mark it
   skipped, add notes or remove it. Notes belong to that one session; a note icon marks sessions that have them.
3. **Rules** sets up recurring sessions.
4. The **Goal hours** panel compares each goal's required hours with what is planned and done. **Add non-goal
   entry** blocks time for something else, and **Log unplanned work** records work you did not plan.
5. **Google sync** optionally reads busy time from Google Calendar and exports accepted plans to a dedicated
   calendar (see [Weekly scheduler](weekly-scheduler.md)).

**←**, **→** and **Today** move between weeks. Sessions are never completed automatically: check them off on Home
or record the actual time here.

![Weekly scheduler](images/features/schedule.png)

## Leetgrinder

Leetgrinder (`/leetgrinder`) tracks LeetCode practice: a daily goal of new problems and reviews, a streak, spaced
repetition reviews, todo sets, stats and reminders. Its tabs are **Today**, **Reviews**, **Sets**, **Log**,
**Problems**, **Stats** and **Settings**, with **Export** on the right. Full details are in
[Leetgrinder](leetgrinder.md).

**Today** shows the streak, today's goal (new, review and quick-review counts against the targets), today's review
pick, solved per week, your weakest topics and the next five problems from your todos.

![Leetgrinder Today tab](images/features/leetgrinder.png)

To log an attempt:

1. Solve a problem on LeetCode or NeetCode.
2. On the **Log** tab, paste the problem's URL (or its LeetCode slug) to open its page.
3. Under **Record an attempt**, choose the outcome and minutes spent, and optionally add your correctness
   reasoning, time and space complexity, whether you used hints, your approach, the code and notes. Save it.

The problem page also shows past attempts and the optimal complexity. With an Anthropic API key set, each attempt
can be analysed for complexity, correctness and code. If the analysis flags your complexity, you can revise it on
the attempt instead of solving the problem again. The [browser extension](../extension/leetgrinder/README.md)
logs submissions for you.

![Recording an attempt on a problem page](images/features/leetgrinder-attempt.png)

**Sets** holds your todos: problems you want to work on, alone (**Add a problem**) or in a named set (**Add a
problem set**). Each set shows its next problem, progress and difficulty mix. **Settings** sets the daily goal
(optionally picked from your todos), the time zone and [ntfy](https://ntfy.sh) reminders.

![Leetgrinder todos](images/features/leetgrinder-todos.png)

## Napkin math

Napkin math (`/napkin`) drills the back-of-envelope estimates of system design interviews: units, rates, latency,
hardware limits, then whole scenarios. Tabs: **Play**, **History**, **Numbers**. Full details are in
[Napkin math](napkin.md).

1. The page opens on your unfinished round, or a tier 1 drill. A **drill** is 8 questions from one tier; a
   **scenario** is 5–8 chained questions about one system (URL shortener, chat app, ride-share locations, contest
   leaderboard) ending with a design question.
2. Type a number with a unit (`1.2k`, `35k/s`, `400 GB`, `25 ms`…) or pick an option, then **Check** (or Enter).
   **Show answer** reveals it without a score.
3. The reveal shows your score, a drawing of your answer against the truth and the worked math. Enter moves on.

The **Ladder** on the right opens each tier once your last 5 answers in the tier below average 75. It also lists
the scenarios, your weakest skills with a practice drill for each, the numbers sheet and settings.

![A Napkin math question](images/features/napkin-drill.png)

A scenario ends with a design question under your capacity sketch. Write your answer (or **Dictate** it when
transcription is set up) and click **Done**. Without an Anthropic API key, you tick the key points and red flags you
covered yourself:

![Self-checking a design answer](images/features/napkin-design.png)

With a key, Claude grades the answer against the key points, quotes your evidence, and compares its marks with
your ticks:

![A design answer graded by Claude](images/features/napkin-graded.png)

The round summary shows the average score, XP earned, the self-check score, the capacity sketch and a row per
question, with buttons to start the next round.

![A scenario summary](images/features/napkin-summary.png)

**Numbers** is the sheet of numbers to know; peeking at it from the rail during a question marks the question
open book (points × 0.75), but reading the page itself costs nothing. **History** lists finished rounds; open one to
replay it.

![Numbers to know](images/features/napkin-numbers.png)

![Napkin math history](images/features/napkin-history.png)

## Companies

Companies (`/companies`) holds your target companies, tiered High, Medium or Low by fit, each with notes, a status
and a checklist.

1. Click **+ Add company** to open the company editor (`/manage/companies`) on a new company.
2. Filter by tier with **All / High / Medium / Low**, or search by name.
3. Use the pencil and bin buttons on a card to edit or delete it. **Manage** opens the editor with every company.

Cards show checklist progress; a diamond marks featured companies.

![Companies](images/features/companies.png)

## People

People (`/connections`) tracks your network. It has three tabs: **People**, **Catch-up queue** and **Employers**.

1. Click **Import LinkedIn** to import contacts and messages from a LinkedIn data export. Re-importing updates
   names, roles and companies but keeps your notes and catch-up stages. **Add person** adds someone by hand.
2. Filter by company or search by name or role, and click a person to open their panel: notes, **Log catch-up**,
   **Edit** and **Queue**.

![People with a person's panel open](images/features/people.png)

The **Catch-up queue** (needs the Companies module) moves people at your board companies through four stages: to
contact, messaged, follow up and referral ask. **Mark sent** logs a message and moves the person on; **Snooze 1 wk**
hides them for a week. The strip at the top counts this week's messages against a weekly target and can link a
timeline goal. People due by their catch-up cadence, or flagged, are listed under the board, with **Caught up
today**, **Queue**, **Clear flag** and **Edit**. In the demo workspace below nobody is queued yet, so the board is
empty and only the people due for a catch-up are listed.

![Catch-up queue, empty, with people due for a catch-up](images/features/people-queue.png)

**Employers** shows how many people you know at each employer; a diamond marks those already on your companies
board, and the others can be added to it.

![Employers](images/features/people-employers.png)

## Bookshelf

Bookshelf (`/books`) tracks books, video courses and papers. Progress comes from each item's Markdown chapter
checklist and a dated reading log.

1. Click **+ Add item** to add a book, course or paper in the editor (`/manage/books`); **Manage** opens the editor
   with every item.
2. Browse by shelf or type on the left, or search by title or author. Click an item to open its details.
3. The **In progress** card shows what you are reading: **Log reading** records progress and **Details** opens it.

![Bookshelf](images/features/books.png)

## Journal

Journal (`/journal`) has three tabs: **Work** (the weekly work journal), **Personal** (the personal journal) and
**Logs** (a searchable, faceted explorer over the work journal).

1. Click **+ New entry** to write a work week or a personal entry.
2. Pick a week on the left to read it; **Edit** changes it and **Read as Markdown** shows the source.
3. Use **Search journal** to find entries.

![Work journal](images/features/journal.png)

## Notes

Notes (`/notes`) holds ideas, questions and references by topic.

1. Click **+ New note**, give it a topic, and write it in Markdown.
2. Filter by topic on the left or use **Search notes**. Click a card to open the note.

![Notes](images/features/notes.png)

## Audio thoughts

Audio thoughts (`/audio-thoughts`) records voice memos in the browser and transcribes them with a self-hosted
whisper.cpp server; audio never leaves your homelab (see the
[running notes deployment](../deploy/running/README.md)).

1. Tap the record button to start, and again to stop. Keep the screen on while recording.
2. Recordings made offline wait in the upload queue and upload when you are back online (**Sync now** retries).
   **Import memo** uploads an existing audio file, and **+ Write** adds a typed thought.
3. Transcripts appear under **Recordings**, newest first. Play or delete each one, and search them with **Search
   transcripts**.

![Audio thoughts](images/features/audio-thoughts.png)

## Settings

Settings has four sections:

- **General**: run first-run setup again.
- **Modules**: switch modules on or off and see where each appears (menu, Home, search, reminders). A module that
  others need (Timeline) says so, and one whose dependency is off says what it needs. Drag the list on the right to
  reorder modules; the first three fill the phone tab bar.
- **Theme**: Dark, Vellum, Cobalt or Concrete.
- **Account**: sign out of this device.

![Settings, Modules](images/features/settings-modules.png)

![Settings, Theme](images/features/settings-theme.png)

## Also available

- **MCP server**: AI clients such as Claude can read and edit your goals, entries, weekly schedule, connections and
  Leetgrinder data over MCP at `/api/mcp`. See [MCP](mcp/README.md).
- **Leetgrinder browser extension**: logs LeetCode and NeetCode submissions with a timer. See its
  [README](../extension/leetgrinder/README.md).
- **Offline and mobile**: the site is an installable PWA with an offline fallback page, and every page works on a
  phone.
- **Workspace export and import**: see [Data import and export](developer.md#data-import-and-export).

## Regenerating the screenshots

The screenshots are made by `tests/screenshots/features.spec.ts` (config `playwright.screenshots.config.ts`). Run:

```sh
npm run docs:screenshots            # every screenshot
npm run docs:screenshots -- -g napkin  # only matching ones
```

This runs `scripts/feature-screenshots.sh`, which uses the visual-test harness (`scripts/visual-tests.sh`): a
throwaway PostgreSQL container seeded from `tests/visual/workspace.json`, the Go server built from your checkout,
and Playwright in the official Docker image. It needs Docker, Go and Node, and overwrites the PNGs in
`docs/images/features/`. Add a page by adding an entry to the spec's `SHOTS` list.
