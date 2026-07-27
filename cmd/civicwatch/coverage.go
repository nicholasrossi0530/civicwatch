package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

// cmdCoverage writes the per-city coverage report: what was ingested, what
// the portal did not publish, and what the derived layers hold. This is the
// honest-coverage statement the OSS bar requires per city.
func cmdCoverage(args []string) error {
	fs := flag.NewFlagSet("coverage", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	outPath := fs.String("o", "", "output file (default reports/<city>/coverage.md)")
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	if *outPath == "" {
		*outPath = a.cfg.ReportDir() + "/coverage.md"
	}
	db := a.st.DB

	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	w("# Coverage: %s\n\n", a.cfg.Name)
	w("Generated %s by `civicwatch coverage -city %s`. Source: %s.\n\n", time.Now().Format("2006-01-02"), a.cfg.Slug, a.src.Name())

	var total, withAgendaDoc, withItems, withPacketDoc, withPacketText, withMinutesDoc, withMinutesText, withVideo int
	var minStart, maxStart string
	if err := db.QueryRow(`SELECT count(*), min(start), max(start) FROM meetings`).Scan(&total, &minStart, &maxStart); err != nil {
		return err
	}
	if total == 0 {
		return fmt.Errorf("no meetings stored for %s; run backfill first", a.cfg.Slug)
	}
	db.QueryRow(`SELECT count(*) FROM meetings WHERE agenda_pdf != '' OR agenda_html != ''`).Scan(&withAgendaDoc)
	db.QueryRow(`SELECT count(DISTINCT meeting_id) FROM items_fts`).Scan(&withItems)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE packet_pdf != ''`).Scan(&withPacketDoc)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE has_packet_text = 1`).Scan(&withPacketText)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE minutes_pdf != ''`).Scan(&withMinutesDoc)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE has_minutes_text = 1`).Scan(&withMinutesText)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE video_url != ''`).Scan(&withVideo)
	first, _ := time.Parse(time.RFC3339, minStart)
	last, _ := time.Parse(time.RFC3339, maxStart)

	pct := func(n int) string {
		if total == 0 {
			return "0%"
		}
		return fmt.Sprintf("%.0f%%", 100*float64(n)/float64(total))
	}
	w("| Measure | Count | Of %d meetings |\n|---|---|---|\n", total)
	w("| Meetings ingested | %d | %s to %s |\n", total, first.Format("Jan 2006"), last.Format("Jan 2006"))
	w("| Agenda document published | %d | %s |\n", withAgendaDoc, pct(withAgendaDoc))
	w("| Agenda items extracted | %d | %s |\n", withItems, pct(withItems))
	w("| Packet published | %d | %s |\n", withPacketDoc, pct(withPacketDoc))
	w("| Packet text extracted | %d | %s |\n", withPacketText, pct(withPacketText))
	w("| Minutes published | %d | %s |\n", withMinutesDoc, pct(withMinutesDoc))
	w("| Minutes text extracted | %d | %s |\n", withMinutesText, pct(withMinutesText))
	w("| Video link | %d | %s |\n\n", withVideo, pct(withVideo))

	w("## Derived layers\n\n")
	w("| Layer | Count |\n|---|---|\n")
	for _, q := range []struct{ label, query string }{
		{"Entities", `SELECT count(*) FROM entities`},
		{"Money entities", `SELECT count(*) FROM entities WHERE kind='money'`},
		{"Address entities", `SELECT count(*) FROM entities WHERE kind='address'`},
		{"Decisions", `SELECT count(*) FROM decisions`},
		{"Meetings with decisions", `SELECT count(DISTINCT meeting_id) FROM decisions`},
		{"Recurring threads", `SELECT count(*) FROM threads`},
	} {
		var n int
		db.QueryRow(q.query).Scan(&n)
		w("| %s | %d |\n", q.label, n)
	}
	w("\n")

	// Decision recall: how much of the vote-bearing record the extractor
	// actually captured. The denominator is meetings whose minutes or
	// packet text contains a vote verb; under-extraction shows here instead
	// of hiding.
	w("## Decision recall\n\n")
	var voteMinutes, votePackets, voteEither, decidedMeetings int
	db.QueryRow(`SELECT count(DISTINCT meeting_id) FROM minutes_fts
		WHERE text LIKE '%motion%' AND (text LIKE '%carried%' OR text LIKE '%failed%'
			OR text LIKE '%approved%' OR text LIKE '%aye%' OR text LIKE '%nay%')`).Scan(&voteMinutes)
	db.QueryRow(`SELECT count(DISTINCT meeting_id) FROM packets_fts
		WHERE text LIKE '%motion%' AND (text LIKE '%carried%' OR text LIKE '%failed%'
			OR text LIKE '%aye%' OR text LIKE '%nay%')`).Scan(&votePackets)
	db.QueryRow(`SELECT count(DISTINCT meeting_id) FROM decisions`).Scan(&decidedMeetings)
	var decidedWithVoteMinutes, pastMeetings int
	db.QueryRow(`SELECT count(DISTINCT d.meeting_id) FROM decisions d
		WHERE d.meeting_id IN (SELECT meeting_id FROM minutes_fts
			WHERE text LIKE '%motion%' AND (text LIKE '%carried%' OR text LIKE '%failed%'
				OR text LIKE '%approved%' OR text LIKE '%aye%' OR text LIKE '%nay%'))`).Scan(&decidedWithVoteMinutes)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE start < datetime('now')`).Scan(&pastMeetings)
	_ = voteEither
	w("- Minutes docs bearing vote verbs: %d; packets bearing vote verbs: %d\n", voteMinutes, votePackets)
	w("- Meetings with extracted decisions: %d of %d past meetings (%.0f%%)\n",
		decidedMeetings, pastMeetings, 100*float64(decidedMeetings)/float64(max(pastMeetings, 1)))
	if voteMinutes >= 20 {
		// The city publishes real minutes, so recall is measurable directly:
		// of the minutes documents that record votes, how many parsed.
		w("- **Meeting-level decision recall: %.0f%%** (%d of %d vote-verb-bearing minutes docs parsed at least one decision). ",
			100*float64(decidedWithVoteMinutes)/float64(voteMinutes), decidedWithVoteMinutes, voteMinutes)
	} else {
		// Votes only exist as minutes reproduced inside later packets; there
		// is no per-meeting denominator, so the honest number is coverage.
		w("- **Recall basis: packet-reproduced minutes** (the city publishes almost no standalone minutes), so the measurable number is outcome coverage: %.0f%% of past meetings have at least one recovered decision. ",
			100*float64(decidedMeetings)/float64(max(pastMeetings, 1)))
	}
	w("Below 100%% means some vote-bearing text parses no decisions: unsupported motion phrasings or unresolvable meeting attribution, dropped for precision. Not evidence nothing passed.\n\n")

	w("## Decisions by disposition\n\n")
	rows, err := db.Query(`SELECT disposition, count(*) FROM decisions GROUP BY disposition ORDER BY 2 DESC`)
	if err == nil {
		for rows.Next() {
			var d string
			var n int
			rows.Scan(&d, &n)
			w("- %s: %d\n", d, n)
		}
		rows.Close()
	}
	w("\nGaps are the portal's publishing record, not ingestion failures, unless the backfill log says otherwise. Absence of a row is not evidence nothing happened.\n")

	if err := os.MkdirAll(dirOf(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Print(b.String())
	fmt.Printf("\ncoverage written to %s\n", *outPath)
	return nil
}
