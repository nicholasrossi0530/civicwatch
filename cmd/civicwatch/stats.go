package main

import (
	"database/sql"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/config"
	"github.com/nicholasrossi0530/civicwatch/internal/store"
)

// cityStats is every headline metric for one city, derived only from its
// local database (data/ is gitignored; STATS.md is the committed record). Published numbers come from here and nowhere else.
type cityStats struct {
	Slug, Name         string
	Meetings           int
	First, Last        string
	Decisions          int
	Dispositions       map[string]int
	DecidedMeetings    int
	VoteMinutes        int
	RecallPct          float64 // meaningful when VoteMinutes >= 20
	OutcomeCoveragePct float64
	PastMeetings       int
	Entities           int
	Addresses          int
	GeocodedMatched    int
	AlertsSent         int
}

func gatherCityStats(cfg *config.Config) (*cityStats, error) {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	db := st.DB

	s := &cityStats{Slug: cfg.Slug, Name: cfg.Name, Dispositions: map[string]int{}}
	var minStart, maxStart sql.NullString
	if err := db.QueryRow(`SELECT count(*), min(start), max(start) FROM meetings`).
		Scan(&s.Meetings, &minStart, &maxStart); err != nil {
		return nil, err
	}
	if minStart.Valid {
		f, _ := time.Parse(time.RFC3339, minStart.String)
		l, _ := time.Parse(time.RFC3339, maxStart.String)
		s.First, s.Last = f.Format("Jan 2006"), l.Format("Jan 2006")
	}
	db.QueryRow(`SELECT count(*) FROM decisions`).Scan(&s.Decisions)
	rows, err := db.Query(`SELECT disposition, count(*) FROM decisions GROUP BY disposition`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d string
		var n int
		rows.Scan(&d, &n)
		s.Dispositions[d] = n
	}
	rows.Close()
	db.QueryRow(`SELECT count(DISTINCT meeting_id) FROM decisions`).Scan(&s.DecidedMeetings)
	db.QueryRow(`SELECT count(DISTINCT meeting_id) FROM minutes_fts
		WHERE text LIKE '%motion%' AND (text LIKE '%carried%' OR text LIKE '%failed%'
			OR text LIKE '%approved%' OR text LIKE '%aye%' OR text LIKE '%nay%')`).Scan(&s.VoteMinutes)
	var decidedWithVoteMinutes int
	db.QueryRow(`SELECT count(DISTINCT d.meeting_id) FROM decisions d
		WHERE d.meeting_id IN (SELECT meeting_id FROM minutes_fts
			WHERE text LIKE '%motion%' AND (text LIKE '%carried%' OR text LIKE '%failed%'
				OR text LIKE '%approved%' OR text LIKE '%aye%' OR text LIKE '%nay%'))`).Scan(&decidedWithVoteMinutes)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE start < datetime('now')`).Scan(&s.PastMeetings)
	if s.VoteMinutes > 0 {
		s.RecallPct = 100 * float64(decidedWithVoteMinutes) / float64(s.VoteMinutes)
	}
	if s.PastMeetings > 0 {
		s.OutcomeCoveragePct = 100 * float64(s.DecidedMeetings) / float64(s.PastMeetings)
	}
	db.QueryRow(`SELECT count(*) FROM entities`).Scan(&s.Entities)
	db.QueryRow(`SELECT count(DISTINCT norm) FROM entities WHERE kind='address'`).Scan(&s.Addresses)
	db.QueryRow(`SELECT count(*) FROM geo WHERE status='match'`).Scan(&s.GeocodedMatched)
	db.QueryRow(`SELECT count(*) FROM alerts`).Scan(&s.AlertsSent)
	return s, nil
}

// cmdStats derives every headline metric from the local databases.
// Output is deterministic (no timestamps, fixed ordering) so reruns are
// byte-identical and STATS.md diffs only when the data does.
func cmdStats(args []string) error {
	fs := flag.NewFlagSet("stats", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	fleet := fs.Bool("fleet", false, "aggregate every city in cities/")
	outPath := fs.String("o", "", "with -fleet: also write this file (default STATS.md)")
	fs.Parse(args)

	if !*fleet {
		cfg, err := loadConfig(*city, *configPath)
		if err != nil {
			return err
		}
		s, err := gatherCityStats(cfg)
		if err != nil {
			return err
		}
		fmt.Print(renderCityStats(s))
		return nil
	}

	paths, err := filepath.Glob("cities/*.json")
	if err != nil {
		return err
	}
	var all []*cityStats
	for _, p := range paths {
		if strings.HasSuffix(p, ".local.json") {
			continue
		}
		slug := strings.TrimSuffix(filepath.Base(p), ".json")
		cfg, err := config.LoadCity(slug)
		if err != nil {
			return fmt.Errorf("%s: %w", slug, err)
		}
		if _, err := os.Stat(cfg.DBPath); err != nil {
			fmt.Fprintf(os.Stderr, "skipping %s: no database at %s\n", slug, cfg.DBPath)
			continue
		}
		s, err := gatherCityStats(cfg)
		if err != nil {
			return fmt.Errorf("%s: %w", slug, err)
		}
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Slug < all[j].Slug })

	doc := renderFleetStats(all)
	fmt.Print(doc)
	if *outPath == "" {
		*outPath = "STATS.md"
	}
	if err := os.WriteFile(*outPath, []byte(doc), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "written to %s\n", *outPath)
	return nil
}

func dispLine(d map[string]int) string {
	keys := make([]string, 0, len(d))
	for k := range d {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, d[k]))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func recallCell(s *cityStats) string {
	if s.VoteMinutes >= 20 {
		return fmt.Sprintf("%.0f%% recall", s.RecallPct)
	}
	return fmt.Sprintf("%.0f%% coverage*", s.OutcomeCoveragePct)
}

func renderCityStats(s *cityStats) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s (%s)\n\n", s.Name, s.Slug)
	fmt.Fprintf(&b, "- Meetings: %d (%s to %s), %d past\n", s.Meetings, s.First, s.Last, s.PastMeetings)
	fmt.Fprintf(&b, "- Decisions: %d across %d meetings (%s)\n", s.Decisions, s.DecidedMeetings, recallCell(s))
	fmt.Fprintf(&b, "- Dispositions: %s\n", dispLine(s.Dispositions))
	fmt.Fprintf(&b, "- Entities: %d (%d distinct addresses, %d geocoded)\n", s.Entities, s.Addresses, s.GeocodedMatched)
	fmt.Fprintf(&b, "- Alerts recorded: %d\n", s.AlertsSent)
	return b.String()
}

func renderFleetStats(all []*cityStats) string {
	var b strings.Builder
	b.WriteString("# CivicWatch fleet statistics\n\n")
	b.WriteString("Generated by `civicwatch stats -fleet` from the local databases (not committed; this file is the committed record). ")
	b.WriteString("Every published number in the README, docs, and release notes must come from this file, never from prose. ")
	b.WriteString("Regenerate after any backfill or extract run.\n\n")
	b.WriteString("| City | Meetings | Span | Decisions | Decided meetings | Recall | Geocoded | Alerts |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|\n")
	var tm, td, tdm, te, tg, ta int
	for _, s := range all {
		fmt.Fprintf(&b, "| %s | %d | %s to %s | %d | %d | %s | %d | %d |\n",
			s.Name, s.Meetings, s.First, s.Last, s.Decisions, s.DecidedMeetings,
			recallCell(s), s.GeocodedMatched, s.AlertsSent)
		tm += s.Meetings
		td += s.Decisions
		tdm += s.DecidedMeetings
		te += s.Entities
		tg += s.GeocodedMatched
		ta += s.AlertsSent
	}
	fmt.Fprintf(&b, "| **Fleet** | **%d** | | **%d** | **%d** | | **%d** | **%d** |\n\n", tm, td, tdm, tg, ta)
	fmt.Fprintf(&b, "Fleet entities: %d.\n\n", te)
	b.WriteString("*Recall = decided meetings over vote-verb-bearing minutes docs, where the city publishes real minutes. ")
	b.WriteString("Coverage* = decided meetings over past meetings, for cities whose votes exist only in packet-reproduced minutes. ")
	b.WriteString("Below 100% means unsupported motion phrasing or ambiguous attribution, dropped for precision; absence of a row is not evidence nothing passed.\n\n")
	b.WriteString("## Dispositions per city\n\n")
	for _, s := range all {
		fmt.Fprintf(&b, "- **%s**: %s\n", s.Name, dispLine(s.Dispositions))
	}
	return b.String()
}
