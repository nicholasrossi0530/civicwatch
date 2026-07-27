# CivicWatch

Find out about the vote before it happens, not after.

Small cities publish their agendas and minutes on portals nobody visits. The
records are technically public and practically invisible: a rezoning three
streets over, a $20 million land purchase, a new fee ordinance, all posted as
PDFs on a vendor site days before the vote, seen by almost no one. CivicWatch
watches the portal for you. It makes the whole meeting archive full-text
searchable, and it sends you an alert when something you care about lands on
an upcoming agenda, with enough lead time to actually show up.

Built first for Manor, TX, with one resident as the first user, and
generalized to any city on the Municode Meetings portal
(meetings.municode.com): onboarding a new city is one command and a config
file, no code. It runs locally, no accounts, no hosting.

## Quickstart (reference city: Manor, TX)

```
git clone https://github.com/nicholasrossi0530/civicwatch && cd civicwatch
go build -o civicwatch ./cmd/civicwatch   # Go 1.22+; pdftotext (poppler) recommended
./civicwatch backfill -city manor          # ingest the whole archive (an hour or so)
./civicwatch extract -city manor           # entities, decisions, money tags
./civicwatch threads -city manor           # recurrence threads with outcomes
./civicwatch geocode -city manor           # addresses to coordinates (Census, free)
./civicwatch serve -city manor             # search at :8787, map at :8787/map
```

Linux builds cross-compile cleanly (pure Go, static):

```
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o civicwatch ./cmd/civicwatch
```

## Add your city

Your city qualifies if its agendas live on meetings.municode.com or on a
CivicPlus AgendaCenter (`<citysite>/AgendaCenter`). Find the link on your
city's website (usually "Agendas & Minutes"). Then:

```
./civicwatch add-city -url "<that link>" -name "Your City" [-kind civicplus] [-tz America/Chicago]
./civicwatch backfill -city your-city
./civicwatch extract -city your-city && ./civicwatch threads -city your-city
./civicwatch coverage -city your-city
```

`add-city` validates against the live portal before writing
`cities/<slug>.json`. Personal values (ntfy topic, home address) go in
`cities/<slug>.local.json`, which is gitignored. Each city gets its own
database under `data/` and reports under `reports/<slug>/`. Cities on other
vendors (Legistar, Granicus, CivicClerk, PrimeGov) need a source adapter
first; see CONTRIBUTING.md for the four things an adapter ships.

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
  a staff report triggers even when the agenda line says nothing. The
  spatial layer answers "what is near me" on demand (`near`, `/map`);
  alerts do not use it yet.
- **Geocoding is precision-honest:** the Census geocoder matches roughly a
  third of extracted address strings; the rest are out-of-town letterhead
  addresses, OCR noise, or partial street references, all cached and
  counted rather than dropped.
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
civicwatch watch        one poll pass: ingest new agendas and packets, alert on matches
civicwatch backfill     load every listed meeting: rows, agendas, minutes, packets
civicwatch search <q>   full-text search (FTS5) over agendas, minutes, packets
civicwatch serve        local search UI at :8787, map at :8787/map
civicwatch digest       archive digest report
civicwatch leadtime     agenda-posting lead time report
civicwatch extract      rebuild entities, money tags, and decisions
civicwatch threads      rebuild recurring-item threads with outcomes
civicwatch geocode      resolve addresses to coordinates (cached)
civicwatch near         what is happening near an address or subdivision
civicwatch geojson      export the geocoded record for any map tool
civicwatch add-city     onboard a new city from its portal URL
civicwatch coverage     per-city honest-coverage report
```

Every command takes `-city <slug>`. Single Go binary, one SQLite file per
city with FTS5 and an R*Tree spatial index. Schedule `watch` for alerts.

Alerts go to [ntfy](https://ntfy.sh): subscribe to your configured topic in
the ntfy app and alerts push to your phone with the meeting date, days
remaining, matched keywords, and a link to the agenda. Email (SMTP) is a
stub pending credentials. The scheduler is launchd running `watch` every 30
minutes; see `deploy/` for the plist and Mac mini instructions.

Ingestion is a source adapter (`internal/source`): Municode Meetings
(`meetings.municode.com`) is the reference implementation, whose public
pages are fully server rendered, so ingestion is plain HTTP GETs plus HTML
parsing with no auth. The adapter already handles the portal variants seen
in the wild (agenda HTML, PDF-only agendas, packet-reproduced minutes,
standalone OCR minutes, four motion dialects). Other vendors (Legistar,
Granicus, CivicClerk, PrimeGov) are new adapters behind the same interface;
see CONTRIBUTING.md.

## Out of scope, still

- Geo-aware alerting (the near layer exists; alert rules on it do not yet)
- OCR of scanned pages inside packets
- Parcel-id geocoding (needs county GIS; parcels are extracted and counted)
- Public hosting, accounts, anything multi-user

## Responsible use

All data is public record, fetched politely: throttled requests, aggressive
caching (documents and geocoding are never fetched twice), an identifying
User-Agent, and no workarounds for hosts that refuse scripted requests
(Swagit returns 403; CivicWatch keeps the link and moves on). The tool
surfaces the record; it does not interpret it, and it offers no advice.
Extraction favors precision over recall, so gaps exist, and the absence of
a row is never evidence that nothing happened.

## License

MIT, see LICENSE.
