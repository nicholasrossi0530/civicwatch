# CivicWatch OSS Readiness Checklist

> The bar for open-sourcing is not "perfect." It is: **a stranger in another Municode-and-Swagit city can clone this and be running against their own town in an afternoon.** This doc is the scorecard for that bar. Open-source when sections 1 through 6 are green and at least three non-Manor cities clear the bar in section 2. Section 7 is the publish step.

Established 2026-07-27. No em-dashes.

---

## 1. The clearing bar (definition of "done enough to publish")

A city "clears" when all of these hold for it:

- [x] **Config-only onboarding.** Adding the city needs a config file and zero code changes.
- [x] **Full pipeline runs clean:** backfill, extract, threads, decisions all complete without error.
- [x] **Coverage report emitted** per city: meetings ingested, date span, percent with packet text, entity count, decision count.
- [x] **Smoke-test battery passes:** a fixed 10-query set returns answers that spot-check correct against the live portal (target 8 of 10, zero crashes). See section 2 for the battery.
- [x] **Runs headless on Linux.**

## 2. Test cities (the measure) and why this is the right measure

Pick Austin-metro cities on the current source stack (Municode agendas + Swagit video), with size and structure variety so that passing means real generalization, not luck. The dev should confirm each city's portal vendor before committing and swap if it is not Municode/Swagit.

| City | Why it is in the set |
|---|---|
| **Pflugerville** | Near-identical peer: similar size, growth, likely the same portal vendors. Tests same-shape generalization. |
| **Elgin** | Smaller, in Bastrop County (different county and appraisal district), right next door to Manor. Tests robustness and a cross-county case. |
| **Georgetown** (or Round Rock) | Larger, many boards and commissions, big packets. Stress test for scale and board variety. |
| **Stretch: one non-Municode city** | Only once the Source interface lands. A city on a different vendor (Granicus / Legistar / CivicClerk) proves the source seam and that the tool is not Municode-only. |

The 10-query smoke battery (run per city, spot-check against the live portal):

1. Most recent meeting and its date.
2. A keyword full-text search returns relevant packets.
3. Top 5 projects/subdivisions by mentions.
4. Largest money item in the $1M-$500M band, with a correct context tag.
5. Most recent denial or tabling, with vote.
6. Agenda posting lead-time median.
7. A named development's timeline (items in date order).
8. Count and breakdown of decisions by disposition.
9. A "near this address" spatial query returns nearby items (once section 3 geo lands).
10. Coverage report renders with plausible totals.

**Why this is a good measure:** it is falsifiable (pass or fail per city), it exercises the exact OSS promise (someone else's town, not yours), and it forces every Manor-specific assumption out of the code. Bonus: some of these cities publish real minutes rather than packet-reproduced ones, which validates the decisions extractor on both input shapes.

## 3. Code and portability

- [x] Linux cross-compile target (GOOS=linux), documented build command.
- [x] No hardcoded Manor values anywhere in code; all in per-city config (city name, Municode/Swagit IDs and URLs, board names, meeting cadence, keyword/alert lists, optional home address for "near me").
- [x] Source layer is an interface; Municode is one implementation; adding a vendor is documented, not a rewrite.
- [x] One database per city (`data/<city>.db`); commands take a `--city` / `--config` flag.
- [x] Network steps (backfill, geocoding) cache results and stay idempotent; deterministic elsewhere.

## 4. Docs

- [x] README quickstart: clone, build, run against the reference city (Manor).
- [x] "Add your city" guide: how to find your Municode and Swagit identifiers, write the config, run backfill. Target: a stranger does it in under an hour.
- [x] AGENTS.md kept current (it is a genuine asset; keep the query recipes and investigation patterns).
- [x] CONTRIBUTING.md: how to add a source vendor, run the test suite, the precision-over-recall and known-noise conventions.
- [x] A short "what this is and what it is not," plus a couple of real example findings.

## 5. Legal and ethical

- [x] LICENSE present and intended (confirm the one already in the repo).
- [x] Responsible-scraping note: respect robots.txt, throttle, cache aggressively, handle the Swagit 403 gracefully, set an identifying user agent. State plainly that all data is public record.
- [x] No advice framing: the tool surfaces public record; users draw their own conclusions.
- [x] Disclaimer: extraction favors precision, gaps exist, and the absence of a row is not proof that nothing happened.

## 6. Data hygiene (pre-publish scrub)

Check these against `git ls-files` and `git grep`, not against intent. Round 5 checked the home-location box against intent and it was false twice.

- [x] `.gitignore` excludes `data/*.db` and `civicwatch.json` (and any config carrying local paths or tokens).
- [x] No personal address, home coordinates, home subdivision, or private config in tracked files. The home anchor and any personal watch entry live in the gitignored `cities/<slug>.local.json`, whose watch lists merge with the public ones; `reports/*/watch-digest.md` is gitignored. Verified 2026-12-04: `git grep -i` for the subdivision returns only an unrelated Forney street address.
- [x] No API keys (geocoder, etc.) committed.
- [x] Private individuals' names withheld from committed reports. Applicants, owners, and agents who look like people become `[name withheld]` in `recurring-threads.md`, `archive-digest.md`, and `map.geojson` (`extract.RedactPrivateNames`); companies and staff stay. Heuristic, so free-text minutes snippets can still carry a name in a shape it does not recognize.
- [x] History scrub (2026-12-04). No secret was ever committed. `git filter-repo` dropped `reports/` from every past commit and replaced the home subdivision in files and commit messages; the current, redacted reports were restored in one commit. The scrubbed history went to a fresh repo, so no pull-request refs keep the old commits reachable; the pre-scrub repo is archived and private.

## 7. Release mechanics (the publish step)

- [x] CI: `.github/workflows/ci.yml` runs `go vet ./...` and `go test ./...` on pushes to main and on pull requests. Tests are offline (fixtures under `testdata/`), so CI needs no databases or network.
- [x] Tag v0.1 and publish the release notes below (v0.1.0, 2026-12-04, on c887e3f; Go needs the three-part tag).
- [x] Repo description and topics (set 2026-12-04, as suggested below).
- [x] Commit author email: decided to keep the existing commits' address, which is already public.
- [ ] Optional: a redacted demo database or a short screen recording so people see it work without running it first.

### Suggested repo description and topics

Description: "Search and alerts over small-city council agendas, packets, and minutes, so residents hear about the vote before it happens."

Topics: `civic-tech`, `local-government`, `open-data`, `city-council`, `public-records`, `texas`, `municode`, `civicplus`, `legistar`, `go`, `sqlite`.

### v0.1 release notes (published as v0.1.0)

Every number below comes from STATS.md, regenerated and re-checked unchanged before tagging.

> **CivicWatch v0.1**
>
> CivicWatch watches a city's meeting portal for you. It ingests every agenda, packet, and minutes document a city publishes, makes the archive full-text searchable, and alerts you when something you care about lands on an upcoming agenda, with enough lead time to show up.
>
> What ships:
>
> - Three portal adapters: Municode Meetings, CivicPlus AgendaCenter, and Legistar (API and HTML modes). Onboarding a new city on one of them is `add-city` plus a config file, no code.
> - Eight Texas cities as the reference fleet (Manor, Bay City, Dripping Springs, Elgin, Forney, Pflugerville, Prosper, Round Rock): 6,395 meetings and 5,883 parsed council decisions as of this release.
> - A decisions layer: dispositions and vote counts parsed from minutes, including failed motions, so denials, tablings, and split votes are queryable.
> - Money with context: every dollar figure tagged by what it is (spending, bonds and certificates of obligation, appraisals, other jurisdictions' figures) so a $17B presentation slide is not mistaken for city spending.
> - Recurring-item threads that show what keeps coming back, and for how long.
> - A geospatial layer: extracted addresses geocoded through the Census geocoder, a `near` query, and GeoJSON export for any map tool.
> - Alerts by ntfy, on keywords, watched developments, money thresholds, and rezonings near a home location you keep in a gitignored local config.
> - Honest coverage: a per-city coverage report and `stats -fleet`, the single source for every published number, including where recall is weak.
>
> It runs locally. No accounts, no hosting, no tracking. Scraping is throttled and identifies itself.
>
> Committed reports withhold private individuals' names (applicants, property owners); the underlying public record is unchanged in your local database.
>
> Known limits: Legistar decisions come from minutes text rather than structured vote records (Round Rock's decision count is low because of it), and Pflugerville's recall is 39%. Both are disclosed in STATS.md and each city's coverage report.
>
> **Downloads**
>
> Prebuilt binaries for Linux and macOS (amd64 and arm64) are attached below, each with the LICENSE and README; `checksums.txt` has their SHA-256 sums. They are static builds with no system dependencies.
>
> The macOS binaries are not signed or notarized. If you download one through a browser, Gatekeeper may refuse to open it. After checking the checksum, clear the download flag with `xattr -d com.apple.quarantine ./civicwatch`. Downloads made with `curl` or `gh release download` are not flagged.

## Go / no-go

Publish when sections 1 through 6 are green and at least three cities clear the section 1 bar. Publishing earlier is defensible only if the README frames it honestly as "Manor reference implementation, multi-city generalization in progress." My recommendation is to hold for the three-city bar, because CivicWatch's real distinction is that it works on a real town, and that lands hardest when someone can run it on theirs.

---

## Round 1 results (2026-07-27, independently assessed)

Four cities now run (Manor reference + Dripping Springs, Prosper, Bay City). Verified against the repo and DBs.

**Green:** config-only onboarding, six-method source interface (Municode adapter), per-city DBs, Linux binaries (amd64 + arm64), gitignore hygiene, geospatial layer with failure tracking (1,711 matched addresses; `near` and `/map` verified), five golden-fixture motion dialects, no Manor regression. Sections 1 through 6 substantially met.

**Two things to close before promoting past a soft launch:**

1. **Decision-extraction recall varies by city and can silently under-report.** Dripping Springs shows ~110 decisions despite 415 minutes containing "carried"/"motion" (about 10x low); Prosper dropped 817 decisions to ambiguous dates. Add a per-city decision-recall metric to the coverage report (decisions vs minutes containing a vote verb) so under-extraction is visible, and decide per city whether it is a fix or a disclosed limit. A national tool that under-reports "what passed" in some cities is a credibility risk.

2. **Adapter coverage is the real ceiling on "any city."** The intended test cities (Pflugerville, Elgin, Georgetown) were all CivicPlus, not Municode. Municode is one of several major vendors (also CivicPlus/AgendaCenter, Granicus, Legistar). A second adapter (CivicPlus first, given how common it is) does more for the "any city" promise than any other single item and should precede or accompany a broad release.

Recommendation: ship-ready for a soft OSS launch as a Municode reference implementation; add the decision-recall metric and one more portal adapter before promoting it as "point it at any city."

## Round 2 results (2026-07-27, this round)

Six cities across two vendors. All section 1 through 6 boxes green; section 7 (publish) remains the human call.

- **Decision recall is now measured and reported per city** with the honest basis for each: Dripping Springs 89% (1,927 decisions, up from 110; 25 of 25 sampled spans correct), Elgin 59%, Bay City 67%, Forney 52%, Prosper 44% (562 same-day attribution ties disclosed), Manor 56% outcome coverage on the packet-reproduced basis. Under-extraction is visible in every coverage report instead of buried. Seven motion dialects, all golden-fixture pinned.
- **Second vendor shipped: CivicPlus AgendaCenter** (Elgin archive-to-2023, Forney active with an archive to 2015), passing the same contract tests as Municode. Field finding recorded in CONTRIBUTING: portals churn; of the three originally intended CivicPlus cities, two had already migrated off the platform.
- **Alerting is live**: four config-driven triggers (watch terms and case numbers, decisions on watched places, near-home rezonings via the geo layer, money thresholds by tag), lead-time urgency on every alert, per-run digest files, dedupe proven across runs, and pushes reserved for meetings still actionable.

## Round 3 note (2026-07-27): reconcile reported numbers to the artifact

Round 3 closed the Dripping Springs recall gap (110 -> 1,103 decisions, ~97% meeting-level coverage) and added a real CivicPlus adapter (Elgin, Forney), so the two Round 1 flags are addressed. One pre-publish item: the handoff's headline counts overstated the local DBs (claimed fleet decisions 7,172 vs actual 5,274; claimed DS 1,927 vs actual 1,103). Add a `stats` command that derives every published metric from the local DB, and source all README/release numbers from it, so nothing in the public repo can drift from what a user downloads.

## Round 4 results (2026-07-27)

Numbers from STATS.md, which `civicwatch stats -fleet` derives from the local databases; prose-carried totals are now a contributing violation. Eight cities, three vendors (Municode, CivicPlus, Legistar), 6,380 meetings, 5,797 decisions. Round Rock and Pflugerville cleared the section 1 bar (9 of 10 battery each, with their gaps disclosed: Round Rock has no denials to surface, Pflugerville's posting lead time is unmeasurable from available signals). Known recall floor: Pflugerville 39%, a new motion dialect family, measured and disclosed rather than fixed this round.

## Round 4 note (2026-07-27): drift resolved, third vendor added

The number-drift item is closed. STATS.md now derives every headline metric from the local DBs (`/data/` is gitignored; STATS.md is the committed record) via `civicwatch stats -fleet`; independently verified, fleet = 6,380 meetings and 5,797 decisions, matching city by city. Three vendors now (Municode, CivicPlus, Legistar), eight cities. Remaining quality note, vendor-shaped: Legistar decision coverage needs structured VoteResult/EventItem ingestion rather than minutes-text parsing (Round Rock yields only 49 text-parsed decisions, all approved). Not a blocker for a soft launch; it is the next quality win.

## Round 5 results (2026-09-16): the seven-week gap, and what it exposed

The tool sat unrun from late July to mid September. Catching Manor up was
itself a test of the honesty claims, and it moved three of them.

- **Manor's minutes coverage changed under us.** In July the portal
  published a minutes PDF for 1 of 446 meetings, which the README described
  as "essentially absent." As of September it publishes 118 of 461 (26%):
  the city posted its backlog. Manor's decision basis therefore moved off
  the weak packet-reproduced footing onto real minutes, and its reported
  figure moved from 57% coverage* to **94% meeting-level recall** (92 of 98
  vote-verb-bearing minutes documents). Fleet decisions 5,797 to 5,883.
  This is the argument for `stats` deriving every published number from the
  DB rather than from prose: the prose was wrong within seven weeks, and
  regenerating fixed it without anyone having to remember the claim.

- **Section 6 was not actually green.** `reports/manor/watch-digest.md` was
  tracked. It is per-user output of the personal watch set, and the copy in
  the repo carried the home-anchor line naming the maintainer's own
  subdivision, which is exactly the "no home coordinates in tracked
  files" item that was checked off. Now gitignored
  (`reports/*/watch-digest.md`) and untracked. The box was checked against
  intent rather than against `git ls-files`; checking it against the index
  is the lesson.

- **The deploy path silently degraded the watch set.** The plist ran
  `watch -config civicwatch.json`, the pre-`cities/` single-city config,
  which has no `watch` block: no watched developments, no money threshold,
  no home anchor, only the seven base keywords. Nobody caught it because
  the loop was never actually loaded on the mini (it is still not in
  `launchctl`). Plist and `deploy/README.md` now use `-city manor` and
  document copying the gitignored `manor.local.json`.

Also corrected in the README: the intro claimed Municode-only generalization
(three vendors ship), `stats` was described as reading "committed
databases" when `/data/` is gitignored and STATS.md is the committed record,
and three report paths predated the per-city `reports/<city>/` layout.

Sections 1 through 6 are green on re-inspection. Section 7 remains the open
human call.

## Round 6 (2026-12-04): pre-publish prep

Round 5's "sections 1 through 6 are green" was wrong a second time:
`cities/manor.json` listed the home subdivision first in its watch
developments, and b741138 re-committed the watch digest before 424e258
untracked it again. The subdivision now lives in the gitignored local
overlay (watch lists merge across it), and the Round 5 September work,
which had sat on an unmerged branch, is on main's line with the reports
regenerated from the DB. Committed reports now withhold private
individuals' names. CI added. Section 6 is green except the history
scrub, which needs the maintainer's go-ahead; section 7 is drafted.
