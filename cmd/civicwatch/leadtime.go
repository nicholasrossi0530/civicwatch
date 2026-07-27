package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/store"
)

// cmdLeadtime measures Manor's agenda-posting lead time: the gap between an
// agenda being posted and the meeting being held. This answers empirically
// whether alerts arrive early enough to act.
//
// Two posting-date signals, in preference order:
//  1. The agenda's own posting certification (parsed at ingest, exact).
//  2. The agenda PDF blob's Last-Modified header (fetched here via HEAD,
//     cached; an upper bound on posting date since re-uploads move it later,
//     which makes the measured lead time conservative).
func cmdLeadtime(args []string) error {
	fs := flag.NewFlagSet("leadtime", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	outPath := fs.String("o", "", "output file (default reports/<city>/agenda-leadtime.md)")
	noHead := fs.Bool("no-head", false, "skip HEAD requests, use only stored data")
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	if *outPath == "" {
		*outPath = a.cfg.ReportDir() + "/agenda-leadtime.md"
	}
	ctx := context.Background()

	meetings, err := a.st.Meetings("agenda_pdf != '' OR agenda_posted != ''")
	if err != nil {
		return err
	}

	// Cache of blob Last-Modified dates.
	blob := map[string]time.Time{}
	rows, err := a.st.DB.Query(`SELECT meeting_id, last_modified FROM agenda_posted_blob`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, lm string
		rows.Scan(&id, &lm)
		if t, err := time.Parse(time.RFC3339, lm); err == nil {
			blob[id] = t
		}
	}
	rows.Close()

	if !*noHead {
		missing := 0
		for _, m := range meetings {
			if m.AgendaPDF == "" {
				continue
			}
			if _, ok := blob[m.ID]; ok {
				continue
			}
			lm, err := a.src.DocumentLastModified(ctx, m.AgendaPDF)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  HEAD failed %s (%s): %v\n", m.Title, m.Start.Format("2006-01-02"), err)
				continue
			}
			blob[m.ID] = lm
			a.st.DB.Exec(`INSERT OR REPLACE INTO agenda_posted_blob (meeting_id, last_modified) VALUES (?, ?)`,
				m.ID, lm.Format(time.RFC3339))
			missing++
			if missing%50 == 0 {
				fmt.Printf("  HEAD requests: %d\n", missing)
			}
		}
		fmt.Printf("fetched %d blob timestamps\n", missing)
	}

	type sample struct {
		m      store.Meeting
		days   float64
		method string
	}
	loc, err := time.LoadLocation(a.cfg.Timezone)
	if err != nil {
		loc = time.UTC
	}
	var samples []sample
	var certVsBlob []float64
	for _, m := range meetings {
		var posted time.Time
		method := ""
		if !m.AgendaPosted.IsZero() {
			posted, method = m.AgendaPosted, "certification"
		} else if lm, ok := blob[m.ID]; ok {
			posted, method = lm, "blob"
		} else {
			continue
		}
		days := dayDiff(posted.In(loc), m.Start.In(loc))
		// Guard against nonsense (re-uploaded agendas after the meeting,
		// unparseable rows): keep the honest range, count exclusions.
		if days < -30 || days > 90 {
			continue
		}
		samples = append(samples, sample{m, days, method})
		if lm, ok := blob[m.ID]; ok && !m.AgendaPosted.IsZero() {
			certVsBlob = append(certVsBlob, dayDiff(m.AgendaPosted.In(loc), lm.In(loc)))
		}
	}
	if len(samples) == 0 {
		return fmt.Errorf("no lead-time samples; run backfill first")
	}

	var all []float64
	certCount := 0
	for _, s := range samples {
		all = append(all, s.days)
		if s.method == "certification" {
			certCount++
		}
	}
	med, mean, min, max := stats(all)

	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	w("# %s agenda-posting lead time\n\n", a.cfg.Name)
	w("Generated %s by `civicwatch leadtime`.\n\n", time.Now().Format("2006-01-02"))
	w("**How many days before a meeting is its agenda posted?** This is the window a resident has to see an item and decide to show up.\n\n")
	w("- Samples: **%d meetings** (%d dated by the agenda's own posting certification, %d by the PDF's Last-Modified header)\n",
		len(samples), certCount, len(samples)-certCount)
	w("- Median lead time: **%.0f days**\n", med)
	w("- Mean: %.1f days, range %.0f to %.0f days\n\n", mean, min, max)

	w("## Distribution\n\n| Lead time | Meetings |\n|---|---|\n")
	buckets := []struct {
		label  string
		lo, hi float64
	}{
		{"posted after the meeting", -1000, -0.5},
		{"0 to 1 days", -0.5, 1.5},
		{"2 to 3 days", 1.5, 3.5},
		{"4 to 6 days", 3.5, 6.5},
		{"7 to 13 days", 6.5, 13.5},
		{"14+ days", 13.5, 1000},
	}
	for _, bk := range buckets {
		n := 0
		for _, s := range samples {
			if s.days > bk.lo && s.days <= bk.hi {
				n++
			}
		}
		w("| %s | %d |\n", bk.label, n)
	}
	w("\n")

	w("## By body\n\n| Body | Samples | Median days |\n|---|---|---|\n")
	byBoard := map[string][]float64{}
	for _, s := range samples {
		board := s.m.Board
		if board == "" {
			board = "(unattributed)"
		}
		byBoard[board] = append(byBoard[board], s.days)
	}
	var boards []string
	for k := range byBoard {
		boards = append(boards, k)
	}
	sort.Slice(boards, func(i, j int) bool { return len(byBoard[boards[i]]) > len(byBoard[boards[j]]) })
	for _, board := range boards {
		if len(byBoard[board]) < 3 {
			continue
		}
		m, _, _, _ := stats(byBoard[board])
		w("| %s | %d | %.0f |\n", board, len(byBoard[board]), m)
	}
	w("\n")

	if len(certVsBlob) > 0 {
		m, _, _, _ := stats(certVsBlob)
		w("## Method cross-check\n\n")
		w("For %d meetings both signals exist. Median gap between certification date and blob Last-Modified: %.0f days. ", len(certVsBlob), m)
		w("A small gap means the Last-Modified fallback is trustworthy for meetings without a parseable certification.\n\n")
	}

	if err := os.MkdirAll(dirOf(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("lead time: median %.0f days over %d meetings; report written to %s\n", med, len(samples), *outPath)
	return nil
}

func dayDiff(from, to time.Time) float64 {
	f := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
	t := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, to.Location())
	return t.Sub(f).Hours() / 24
}

func stats(v []float64) (median, mean, min, max float64) {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	median = s[len(s)/2]
	if len(s)%2 == 0 {
		median = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	min, max = s[0], s[len(s)-1]
	sum := 0.0
	for _, x := range s {
		sum += x
	}
	mean = sum / float64(len(s))
	return
}
