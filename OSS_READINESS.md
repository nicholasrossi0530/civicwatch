# CivicWatch OSS Readiness Checklist

> The bar for open-sourcing is not "perfect." It is: **a stranger in another Municode-and-Swagit city can clone this and be running against their own town in an afternoon.** This doc is the scorecard for that bar. Open-source when sections 1 through 6 are green and at least three non-Manor cities clear the bar in section 2. Section 7 is the publish step.

Established 2026-07-27. No em-dashes.

---

## 1. The clearing bar (definition of "done enough to publish")

A city "clears" when all of these hold for it:

- [ ] **Config-only onboarding.** Adding the city needs a config file and zero code changes.
- [ ] **Full pipeline runs clean:** backfill, extract, threads, decisions all complete without error.
- [ ] **Coverage report emitted** per city: meetings ingested, date span, percent with packet text, entity count, decision count.
- [ ] **Smoke-test battery passes:** a fixed 10-query set returns answers that spot-check correct against the live portal (target 8 of 10, zero crashes). See section 2 for the battery.
- [ ] **Runs headless on Linux.**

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

- [ ] Linux cross-compile target (GOOS=linux), documented build command.
- [ ] No hardcoded Manor values anywhere in code; all in per-city config (city name, Municode/Swagit IDs and URLs, board names, meeting cadence, keyword/alert lists, optional home address for "near me").
- [ ] Source layer is an interface; Municode is one implementation; adding a vendor is documented, not a rewrite.
- [ ] One database per city (`data/<city>.db`); commands take a `--city` / `--config` flag.
- [ ] Network steps (backfill, geocoding) cache results and stay idempotent; deterministic elsewhere.

## 4. Docs

- [ ] README quickstart: clone, build, run against the reference city (Manor).
- [ ] "Add your city" guide: how to find your Municode and Swagit identifiers, write the config, run backfill. Target: a stranger does it in under an hour.
- [ ] AGENTS.md kept current (it is a genuine asset; keep the query recipes and investigation patterns).
- [ ] CONTRIBUTING.md: how to add a source vendor, run the test suite, the precision-over-recall and known-noise conventions.
- [ ] A short "what this is and what it is not," plus a couple of real example findings.

## 5. Legal and ethical

- [ ] LICENSE present and intended (confirm the one already in the repo).
- [ ] Responsible-scraping note: respect robots.txt, throttle, cache aggressively, handle the Swagit 403 gracefully, set an identifying user agent. State plainly that all data is public record.
- [ ] No advice framing: the tool surfaces public record; users draw their own conclusions.
- [ ] Disclaimer: extraction favors precision, gaps exist, and the absence of a row is not proof that nothing happened.

## 6. Data hygiene (pre-publish scrub)

- [ ] `.gitignore` excludes `data/*.db` and `civicwatch.json` (and any config carrying local paths or tokens).
- [ ] No personal address, home coordinates, or private config in tracked files. The "near me" home location is per-user config and gitignored.
- [ ] No API keys (geocoder, etc.) committed.
- [ ] Scrub git history if any secret was ever committed.

## 7. Release mechanics (the publish step)

- [ ] Tag v0.1 and write release notes. The decisions layer, money context-tags, and the new geospatial layer make a strong first story.
- [ ] Repo description and topics: civic-tech, local-government, texas, municode, swagit.
- [ ] Optional: a redacted demo database or a short screen recording so people see it work without running it first.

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
