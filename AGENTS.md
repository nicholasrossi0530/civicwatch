# CivicWatch agent guide

This file is for an AI agent (or a human with sqlite3) analyzing a city's
meeting record. CivicWatch is multi-city: every command takes `-city
<slug>` (configs in `cities/`), each city has its own database under
`data/` (Manor's lives at `data/civicwatch.db` for historical reasons; new
cities get `data/<slug>.db`), and reports land in `reports/<slug>/`.
Everything here is public record scraped from each city's Municode portal;
keep meeting dates on claims so they stay traceable.

Vault context lives outside this repo: `Projects/Manor/Manor Context.md` is
the standing record of findings about the city, `Projects/CivicWatch/` is
the tool's own context. Add durable findings there, not here.

## Refresh sequence

```
./civicwatch backfill -city <slug>   # new meetings, agendas, minutes, packets
./civicwatch extract -city <slug>    # entities, money tags, decisions
./civicwatch threads -city <slug>    # recurrence threads with outcomes
./civicwatch geocode -city <slug>    # new addresses to coordinates (cached)
./civicwatch coverage -city <slug>   # the honest-coverage report
```

`watch` runs on a schedule and only handles alerting; the three commands
above are the batch refresh. All are idempotent. `extract` also rebuilds
the decisions table and the money report; run it before `threads` so the
threads report can join outcomes.

## Tables

- `meetings(id, board, title, start, location, agenda_pdf, agenda_html,
  packet_pdf, packet_html, minutes_pdf, video_url, agenda_posted,
  has_minutes_text, has_packet_text)`. `start` and `agenda_posted` are
  RFC3339 text; `substr(start,1,10)` is the date, `substr(start,1,4)` the
  year.
- `items_fts(meeting_id, position, kind, section, label, text)`. FTS5.
  `kind` is `item` (a lettered/numbered agenda item) or `section` (heading).
- `packets_fts(meeting_id, text)`. FTS5. Full packet text: staff report
  summary forms (BACKGROUND/SUMMARY, FISCAL IMPACT, LEGAL REVIEW), complete
  ordinance and resolution drafts, exhibits. This is where the substance is;
  agenda lines are one-sentence summaries.
- `minutes_fts(meeting_id, text)`. FTS5. Nearly empty because the city
  publishes almost no minutes PDFs, not because ingestion missed them.
- `entities(meeting_id, source, kind, value, norm, amount, context_tag)`.
  Deterministic regex extraction, deduplicated per meeting and source.
  `source` is `agenda` or `packet`. `kind` is one of `money`, `address`,
  `highway`, `acreage`, `case`, `ordinance`, `project`, `submitter`. `norm`
  is the grouping key (canonicalized suffixes and directions for
  addresses); `amount` is numeric for money and acreage. `context_tag` is
  set for money only: one of `spend/contract`, `bond/CO`,
  `appraised_value`, `comparable` (an external jurisdiction's figure, like
  the Taylor-Samsung table row or a county plan estimate), `assessment/PID`,
  `abatement`, `parcel_or_id`, `other`. Classification is a two-stage
  window (300 then 1500 chars) so table cells can reach their document
  heading; `other` is mostly financial-statement cells (audit tables,
  pension schedules) where that is the honest label.
- `decisions(meeting_id, source_meeting_id, agenda_ref, item_position,
  thread_key, disposition, vote_for, vote_against, mover, seconder,
  source_span)`. Vote outcomes parsed from minutes reproduced inside later
  packets. `meeting_id` is the meeting the decision happened at;
  `source_meeting_id` is the packet that recorded it. `disposition` is one
  of approved, denied, tabled, postponed, withdrawn, no_action. A motion to
  approve that FAILED is recorded as denied; a failed motion with any other
  verb is no_action; `source_span` always carries the verbatim motion and
  result text, so check it when the distinction matters. Coverage: only
  meetings whose minutes were reproduced in a later packet have decisions
  (246 of 446 as of 2026-07-27). Consent-agenda motions expand to one row
  per consent item when the minutes list them, else a single row with
  agenda_ref `consent`. Procedural motions (close the hearing, adjourn) are
  deliberately dropped.
- `threads(id, key, sample, meetings, first_start, last_start, span_days)`
  and `thread_meetings(thread_id, meeting_id)`. Agenda items whose
  normalized text (reading prefixes and submitter suffixes stripped)
  appears at 2+ distinct meetings.
- `alerts(meeting_id, keyword, channel, sent_at)`. Alert dedupe log.
- `agenda_posted_blob(meeting_id, last_modified)`. Cached HEAD timestamps
  for lead-time measurement.
- `geo(norm, query, status, matched, lat, lon, exact, resolved_at)` plus
  the `geo_rtree` spatial index. One row per attempted address norm;
  `status` is match, no_match, or tie, so failures are visible. Roughly a
  third of extracted addresses match, which is honest: the rest are
  letterhead addresses from other cities, OCR noise, or partial street
  references. Parcels (kind `parcel`) are extracted but never geocoded.

## Query recipes

FTS5 search (quote multi-word phrases):

```sql
SELECT m.start, m.title, snippet(packets_fts, 1, '>', '<', '...', 25)
FROM packets_fts p JOIN meetings m ON m.id = p.meeting_id
WHERE packets_fts MATCH '"certificates of obligation"' ORDER BY rank LIMIT 10;
```

A project's full timeline (use `entities`, then read the items):

```sql
SELECT DISTINCT m.start, m.title, e.source FROM entities e
JOIN meetings m ON m.id = e.meeting_id
WHERE e.kind='project' AND e.norm LIKE '%kimbro%' ORDER BY m.start;
```

Money over threshold, with context:

```sql
SELECT e.value, substr(m.start,1,10), m.title, e.source FROM entities e
JOIN meetings m ON m.id = e.meeting_id
WHERE e.kind='money' AND e.amount >= 1000000 ORDER BY e.amount DESC;
```

Threads that just resurfaced after a long gap (the "what did everyone
forget about" query):

```sql
SELECT t.meetings, t.span_days, substr(t.first_start,1,10),
       substr(t.last_start,1,10), substr(t.sample,1,120)
FROM threads t
WHERE t.last_start >= datetime('now','-60 days') AND t.span_days > 365
ORDER BY t.span_days DESC;
```

Every meeting an address (or street) appears in:

```sql
SELECT DISTINCT m.start, m.title, e.value FROM entities e
JOIN meetings m ON m.id = e.meeting_id
WHERE e.kind='address' AND e.norm LIKE '%eggleston%' ORDER BY m.start;
```

A thread's full outcome history (recurrence plus what actually passed):

```sql
SELECT substr(m.start,1,10), d.disposition, d.vote_for, d.vote_against,
       substr(d.source_span,1,120)
FROM decisions d JOIN meetings m ON m.id = d.meeting_id
WHERE d.thread_key = (SELECT key FROM threads WHERE sample LIKE '%Tillgang%' LIMIT 1)
ORDER BY m.start;
```

Everything the council ever denied, tabled, or split on:

```sql
SELECT substr(m.start,1,10), m.title, d.disposition, d.vote_for, d.vote_against,
       substr(d.source_span,1,150)
FROM decisions d JOIN meetings m ON m.id = d.meeting_id
WHERE d.disposition IN ('denied','tabled')
   OR (d.vote_against IS NOT NULL AND d.vote_against > 0)
ORDER BY m.start DESC;
```

Manor's own money by context (bare figures are meaningless; tags say whose
money and what kind):

```sql
SELECT e.value, substr(m.start,1,10), m.title FROM entities e
JOIN meetings m ON m.id = e.meeting_id
WHERE e.kind='money' AND e.context_tag='bond/CO' AND e.amount >= 1000000
GROUP BY e.norm ORDER BY e.amount DESC LIMIT 20;
```

Geography: `./civicwatch near -city <slug> -radius 0.5mi "<address or
subdivision>"` returns nearby meetings, item snippets, and recorded
dispositions newest first. SQL equivalent:

```sql
SELECT g.matched, substr(m.start,1,10), m.title FROM geo g
JOIN entities e ON e.norm = g.norm AND e.kind='address'
JOIN meetings m ON m.id = e.meeting_id
WHERE g.status='match'
  AND g.lat BETWEEN 30.33 AND 30.35 AND g.lon BETWEEN -97.57 AND -97.54
ORDER BY m.start DESC;
```

## Investigation patterns that have worked

- **The packet says what the agenda hides.** The 7/15/2026 agenda line
  "notice of intention to issue certificates of obligation" carried no
  number; the packet said up to $20.3M and named the 9/16/2026 vote date. When an
  agenda item sounds procedural, read its packet section before dismissing
  it.
- **Executive session listings are the only public trace of litigation.**
  `SELECT * FROM entities WHERE kind='case'` lists every cause number ever
  mentioned; look them up in Travis County District Clerk records.
- **A long-dormant thread resurfacing is a signal.** The roadway impact fee
  CIP item first appeared 2023-03-08 and returned 2026-07-27 after a
  three-year stall. The resurfaced-threads query above finds these.
- **Recurring SUP/public-hearing pairs at P&Z then council within ~45 days
  are one project moving through the pipeline**; group by the address or
  project entity to follow it.
- **Cross-reference posting lead time** (`reports/agenda-leadtime.md`,
  median 5 days) when judging whether something was rushed: the 9/15/2023
  Friday special session for the $20.8M land purchase stands out against
  that baseline.
- **P&Z-approves-then-council-diverges is a fight worth reading.** The Las
  Entradas medical-office SUP was postponed 4/15/2026, approved by P&Z
  5/13/2026, then denied and tabled by council 5/20/2026. The
  denied/tabled/split-vote query above surfaces these; a unanimous archive
  is mostly consent business, so the non-unanimous rows are where the
  politics live (50 denials and 22 tablings in six years).

## Known noise, do not "fix" silently

- Entity extraction favors precision but still carries noise: vendor and
  law-firm letterhead addresses from packets (Austin addresses like
  Jollyville Rd, Congress Ave), City Hall's own address (105 E. Eggleston,
  the most frequent by far), and generic "Manor Subdivision" boilerplate.
  Filter by judgment, not by editing the data.
- Source typos are preserved as found ("City Moore", "Interm Development
  Services Director" are in Manor's own agendas).
- Giant packet dollar figures (a $17B figure in the 2022-08-17 packet) are
  usually presentation or budget-document contents, not city spending. The
  `context_tag` now labels these (`comparable`, `appraised_value`), but
  still check the packet text around them before citing. These exact cases
  are pinned as test fixtures in `internal/extract/money_test.go`.
- Decision coverage is bounded by what packets reproduce: a meeting whose
  minutes never appeared in a later packet has no decisions rows, and 37
  parsed decisions were dropped because their minutes date could not be
  resolved to a stored meeting. Absence of a decisions row is not evidence
  nothing passed.
- One packet (2021-03-10 P&Z, a cancelled meeting) is a scan with no text
  layer and is absent from `packets_fts`.
