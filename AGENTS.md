# CivicWatch agent guide

This file is for an AI agent (or a human with sqlite3) analyzing Manor's
meeting record. The database at `data/civicwatch.db` holds six years of
agendas, packets, and derived structure. Everything here is public record
scraped from Manor's Municode portal; keep meeting dates on claims so they
stay traceable.

Vault context lives outside this repo: `Projects/Manor/Manor Context.md` is
the standing record of findings about the city, `Projects/CivicWatch/` is
the tool's own context. Add durable findings there, not here.

## Refresh sequence

```
./civicwatch backfill   # new meetings, agendas, minutes, packets
./civicwatch extract    # rebuild entities from current text
./civicwatch threads    # rebuild recurrence threads
```

`watch` runs on a schedule and only handles alerting; the three commands
above are the batch refresh. All are idempotent.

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
- `entities(meeting_id, source, kind, value, norm, amount)`. Deterministic
  regex extraction, deduplicated per meeting and source. `source` is
  `agenda` or `packet`. `kind` is one of `money`, `address`, `highway`,
  `acreage`, `case`, `ordinance`, `project`, `submitter`. `norm` is the
  grouping key (canonicalized suffixes and directions for addresses);
  `amount` is numeric for money and acreage.
- `threads(id, key, sample, meetings, first_start, last_start, span_days)`
  and `thread_meetings(thread_id, meeting_id)`. Agenda items whose
  normalized text (reading prefixes and submitter suffixes stripped)
  appears at 2+ distinct meetings.
- `alerts(meeting_id, keyword, channel, sent_at)`. Alert dedupe log.
- `agenda_posted_blob(meeting_id, last_modified)`. Cached HEAD timestamps
  for lead-time measurement.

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

## Investigation patterns that have worked

- **The packet says what the agenda hides.** The 7/15/2026 agenda line
  "notice of intention to issue certificates of obligation" carried no
  number; the packet said $20.3M and named the 9/16/2026 vote date. When an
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

## Known noise, do not "fix" silently

- Entity extraction favors precision but still carries noise: vendor and
  law-firm letterhead addresses from packets (Austin addresses like
  Jollyville Rd, Congress Ave), City Hall's own address (105 E. Eggleston,
  the most frequent by far), and generic "Manor Subdivision" boilerplate.
  Filter by judgment, not by editing the data.
- Source typos are preserved as found ("City Moore", "Interm Development
  Services Director" are in Manor's own agendas).
- Giant packet dollar figures (a $17B figure in the 2022-08-17 packet) are
  usually presentation or budget-document contents, not city spending.
  Check the packet text around them before citing.
- One packet (2021-03-10 P&Z, a cancelled meeting) is a scan with no text
  layer and is absent from `packets_fts`.
