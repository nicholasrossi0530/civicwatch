# CivicWatch

Find out about the vote before it happens, not after.

Small cities publish their agendas and minutes on portals nobody visits. The
records are technically public and practically invisible: a rezoning three
streets over, a $20 million land purchase, a new fee ordinance, all posted as
PDFs on a vendor site days before the vote, seen by almost no one. CivicWatch
watches the portal for you. It makes the whole meeting archive full-text
searchable, and it sends you an alert when something you care about lands on
an upcoming agenda, with enough lead time to actually show up.

Built first for Manor, TX, with one resident (Nick) as the first user. v0.1
is personal software: it runs locally, no accounts, no hosting.

## Does the alert arrive in time to act?

Measured empirically across 420 Manor meetings (2020 to 2026): agendas are
posted a **median of 5 days before the meeting** (range 2 to 35, never
after). 92% are posted 2 to 6 days ahead. With a 30-minute poll interval,
an alert typically gives you about 5 days to read the agenda and decide to
show up. See `reports/agenda-leadtime.md` for the full distribution and
method.

## Limitations and coverage honesty

What is verified and what is not, stated up front:

- **Verified against the live portal by eye:** the meeting list (446
  meetings, September 2020 to July 2026, all 12 boards), and the full agenda
  item text of spot-checked meetings (the 2023-01-04 City Council Regular
  Meeting and the 2026-04-18 Council Workshop were compared item by item;
  all matched). All 443 published agendas ingested with zero parse failures.
- **Not independently verified:** that the portal itself lists every meeting
  the city held. CivicWatch can only see what Manor publishes there.
- **Minutes are essentially absent from the portal.** Only 1 of 446 meetings
  has a minutes PDF (the most recent council meeting). This is a portal
  publishing gap, not an ingestion gap; CivicWatch ingests minutes text
  whenever the city posts it. Outcomes of past votes mostly live inside the
  next meeting's agenda ("approve the minutes of ...") and in packet PDFs.
- **Packets are indexed: 370 of 371 packet PDFs** (374 MB of staff reports,
  ordinance drafts, and exhibits) are full-text searchable, no OCR needed
  since the packets have real text layers back to 2021. The one failure is
  a scanned cancellation notice for a meeting that never took place. Caveat:
  scanned pages inside otherwise-text packets (some exhibits and maps)
  contribute nothing to the index. OCR of those pages is a v0.2 item (the
  ZodiacCorpus pipeline transfers directly).
- **Alert matching is plain keyword substring matching** against agenda item
  text and, for upcoming meetings, full packet text, so a keyword buried in
  a staff report triggers even when the agenda line says nothing. No
  geographic awareness yet: "a development near my street" only alerts if
  your configured street name literally appears. TODO(v0.2): geographic
  alerting is the highest-value feature and the hard one.
- **Vote outcomes cover 246 of 446 meetings.** Dispositions and votes are
  parsed from minutes reproduced inside later packets, so a meeting whose
  minutes never appeared in a packet has no outcome records. Absence of a
  decision row is not evidence nothing passed. Motions that FAILED are
  recorded with the verbatim motion text so the mapping is auditable.
- **Money figures carry a context tag** (spend/contract, bond/CO,
  appraised value, external comparable, PID assessment, abatement) derived
  from surrounding text. "other" is mostly financial-statement table
  cells, which is the honest label for them.
- **Lead-time caveat:** posting dates come from each agenda's own posting
  certification (406 of 420 samples); the rest use the agenda PDF's
  Last-Modified header, which is an upper bound (re-uploads move it later).
  The two methods agree (median gap 0 days) where both exist.

## How it works

```
civicwatch watch        one poll pass: ingest new agendas, alert on keyword matches
civicwatch backfill     load every listed meeting: rows, agenda text, minutes text
civicwatch search <q>   full-text search (FTS5) over agendas and minutes
civicwatch serve        local search UI at http://127.0.0.1:8787
civicwatch digest       write reports/manor-archive-digest.md
civicwatch leadtime     write reports/agenda-leadtime.md
civicwatch extract      rebuild entities and decisions (reports/entities.md, reports/money.md)
civicwatch threads      rebuild recurring-item threads with outcomes (reports/recurring-threads.md)
civicwatch notify-test  send a test notification
```

Single Go binary. Storage is one SQLite file with FTS5. Copy
`civicwatch.example.json` to `civicwatch.json`, set your ntfy topic and
keywords, then run `backfill` once and schedule `watch`.

Alerts go to [ntfy](https://ntfy.sh): subscribe to your configured topic in
the ntfy app and alerts push to your phone with the meeting date, days
remaining, matched keywords, and a link to the agenda. Email (SMTP) is a
stub pending credentials. The scheduler is launchd running `watch` every 30
minutes; see `deploy/` for the plist and Mac mini instructions.

Ingestion is a source adapter (`internal/source`): Manor's vendor is
Municode Meetings (`meetings.municode.com`), whose public pages are fully
server rendered, so ingestion is plain HTTP GETs plus HTML parsing with no
auth. Other vendors (Legistar, Granicus, CivicClerk, PrimeGov) would be new
adapters behind the same interface. TODO(v0.2+): more cities, only after
Manor proves useful.

## Out of scope for v0.1

- Geographic alerting (map agenda text to real locations near you)
- OCR of packet attachments and scanned staff reports
- Other cities and other portal vendors (the adapter seam exists, unused)
- Public hosting, accounts, anything multi-user

## License

MIT, see LICENSE.
