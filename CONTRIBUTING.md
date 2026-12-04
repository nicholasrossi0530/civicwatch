# Contributing to CivicWatch

## The conventions that matter here

These are load-bearing; changes that break them will be asked to change.

- **Precision over recall.** An extractor that sometimes misses beats one
  that floods a table with noise. When a pattern cannot be made precise,
  drop the case and count it, never guess.
- **Known noise becomes test fixtures.** Real quirks of real documents (a
  city's own typos, OCR artifacts, a $17B figure that is another city's
  deal) get pinned verbatim in `internal/extract/*_test.go` rather than
  silently corrected. Data is preserved as found.
- **Meeting dates on claims.** Anything derived from the record should be
  traceable to a meeting date.
- **Schema changes are additive.** New tables or columns with in-place
  migrations in `store.Open`; never break an existing database.
- **Commands are idempotent.** Re-running any command is always safe;
  network steps cache (documents by presence, geocoding by address norm).
- **No em-dashes** in code, comments, docs, or commit messages.

## Published numbers come from `stats`, never from prose

Every number in the README, docs, release notes, and reports of results
must be sourced from `civicwatch stats` (per city) or the tracked
`STATS.md` (`civicwatch stats -fleet`), which derive everything from the
local databases (not committed; STATS.md is the committed record).
Console output from `extract` and `backfill` reports work performed (including pre-dedupe parse counts), not stored state; it
is never citable. This rule exists because hand-carried totals drifted
from the artifact twice before it was made structural.

## Running the tests

```
go test ./...
```

Golden fixtures are verbatim text from real portal documents with the
source meeting date in a comment. When you add support for a new document
shape, add the fixture that proves it.

## Adding a portal vendor

The entire integration surface is the `source.Source` interface
(`internal/source/source.go`): six methods covering board listing, meeting
listing, structured agendas, document download, and document timestamps.

1. Implement it in `internal/source/<vendor>/`.
2. Register the kind in `newSource` (`cmd/civicwatch/main.go`).
3. City configs select it via `"source": {"kind": "<vendor>", ...}`.

Everything above the interface (extraction, decisions, money tags, geo,
reports) is vendor-agnostic. Three implementations exist: Municode
(`internal/source/municode/`), CivicPlus AgendaCenter
(`internal/source/civicplus/`), and Legistar
(`internal/source/legistar/`, with an API mode and an HTML mode for
jurisdictions whose web API is server-side broken). Each has golden
tests over saved live pages or payloads in its `testdata/`, asserting
the same contract: the type satisfies `source.Source`, listing rows
carry stable ids, dates, and document links, and agenda text is
reachable (structured HTML, or PDFs the caller's pdftotext fallback
handles). A new vendor ships the same four things: the implementation,
saved live pages, the contract assertions, and an `add-city` validation
run against a real city.

One field lesson worth knowing before picking a vendor to add: portals
churn. Two of the six onboarded cities (Bay City on Municode, Elgin on
AgendaCenter) stopped publishing to their portals after a vendor
migration, and two of the three originally intended CivicPlus test
cities had already left the platform. Verify a city is live before
counting it.

Portal variants already handled by the Municode adapter, for calibration:
agenda HTML plus PDFs (Manor), PDF-only agendas with a venue column
(Prosper), minutes reproduced inside packets (Manor, Bay City), standalone
minutes PDFs with OCR text layers (Prosper), and four motion-language
dialects in `internal/extract/decisions.go`.

## Responsible scraping

Everything CivicWatch touches is public record, and the tool must stay a
polite guest: requests are throttled (300ms between portal requests),
documents and geocoding results are cached so nothing is fetched twice, and
the User-Agent identifies the tool and links here. Swagit video hosts
refuse scripted requests (403); CivicWatch stores the link and does not
work around the refusal. Keep all of that true.
