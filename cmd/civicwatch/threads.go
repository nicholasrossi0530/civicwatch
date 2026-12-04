package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/extract"
	"github.com/nicholasrossi0530/civicwatch/internal/store"
)

// cmdThreads rebuilds recurring-item threads: agenda items whose normalized
// text appears at two or more distinct meetings. An item that keeps coming
// back is being tabled, re-read, or fought over, and that pattern is
// invisible on any single agenda.
func cmdThreads(args []string) error {
	fs := flag.NewFlagSet("threads", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	outPath := fs.String("o", "", "report output file (default reports/<city>/recurring-threads.md)")
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	if *outPath == "" {
		*outPath = a.cfg.ReportDir() + "/recurring-threads.md"
	}

	items, err := a.st.AllItemTexts()
	if err != nil {
		return err
	}
	meetings, err := a.st.Meetings("")
	if err != nil {
		return err
	}
	meta := map[string]store.Meeting{}
	for _, m := range meetings {
		meta[m.ID] = m
	}

	type group struct {
		sample     string
		meetingIDs map[string]bool
	}
	groups := map[string]*group{}
	for _, it := range items {
		key := extract.ThreadKey(it.Text)
		if len(key) < 25 {
			continue
		}
		g, ok := groups[key]
		if !ok {
			g = &group{sample: it.Text, meetingIDs: map[string]bool{}}
			groups[key] = g
		}
		g.meetingIDs[it.MeetingID] = true
	}

	var rows []store.ThreadRow
	for key, g := range groups {
		if len(g.meetingIDs) < 2 {
			continue
		}
		row := store.ThreadRow{Key: key, Sample: g.sample}
		for mid := range g.meetingIDs {
			m, ok := meta[mid]
			if !ok {
				continue
			}
			row.MeetingIDs = append(row.MeetingIDs, mid)
			if row.FirstStart.IsZero() || m.Start.Before(row.FirstStart) {
				row.FirstStart = m.Start
			}
			if m.Start.After(row.LastStart) {
				row.LastStart = m.Start
			}
		}
		if len(row.MeetingIDs) < 2 {
			continue
		}
		sort.Strings(row.MeetingIDs)
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Key < rows[j].Key })
	if err := a.st.ReplaceThreads(rows); err != nil {
		return err
	}
	fmt.Printf("%d threads across %d recurring items\n", len(rows), len(items))
	return a.writeThreadsReport(*outPath, rows, meta)
}

func (a *app) writeThreadsReport(outPath string, rows []store.ThreadRow, meta map[string]store.Meeting) error {
	// Outcomes per thread key, from the decisions table (built by extract).
	outcomes := map[string][]string{}
	if dr, err := a.st.DB.Query(`SELECT d.thread_key, d.disposition, substr(m.start,1,10)
		FROM decisions d JOIN meetings m ON m.id = d.meeting_id
		WHERE d.thread_key != '' ORDER BY m.start`); err == nil {
		for dr.Next() {
			var key, disp, date string
			if dr.Scan(&key, &disp, &date) == nil {
				outcomes[key] = append(outcomes[key], fmt.Sprintf("%s %s", disp, date))
			}
		}
		dr.Close()
	}
	outcomeSuffix := func(key string) string {
		o := outcomes[key]
		if len(o) == 0 {
			return ""
		}
		if len(o) > 4 {
			o = append(o[:4], "...")
		}
		return " [outcomes: " + strings.Join(o, "; ") + "]"
	}

	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	w("# Recurring agenda-item threads, %s\n\n", a.cfg.Name)
	w("Generated %s by `civicwatch threads`. An item appearing at multiple meetings is being re-read, tabled, or contested. Routine standing business recurs too; span and recency separate the two. Outcomes come from the decisions table (run `extract` first); threads without outcomes had no parseable vote in any packet's minutes.\n\n", time.Now().Format("2006-01-02"))

	byCount := append([]store.ThreadRow(nil), rows...)
	sort.Slice(byCount, func(i, j int) bool {
		if len(byCount[i].MeetingIDs) != len(byCount[j].MeetingIDs) {
			return len(byCount[i].MeetingIDs) > len(byCount[j].MeetingIDs)
		}
		return byCount[i].LastStart.After(byCount[j].LastStart)
	})

	sixMonthsAgo := time.Now().AddDate(0, -6, 0)
	w("## Active threads (seen in the last 6 months), most meetings first\n\n")
	n := 0
	for _, t := range byCount {
		if t.LastStart.Before(sixMonthsAgo) || n >= 20 {
			continue
		}
		n++
		w("- **%dx over %d days** (%s to %s): %s%s\n",
			len(t.MeetingIDs), int(t.LastStart.Sub(t.FirstStart).Hours()/24),
			t.FirstStart.Format("2006-01-02"), t.LastStart.Format("2006-01-02"),
			publicText(t.Sample, 200), outcomeSuffix(t.Key))
	}

	w("\n## Longest-running threads of all time\n\n")
	bySpan := append([]store.ThreadRow(nil), rows...)
	sort.Slice(bySpan, func(i, j int) bool {
		return bySpan[i].LastStart.Sub(bySpan[i].FirstStart) > bySpan[j].LastStart.Sub(bySpan[j].FirstStart)
	})
	for i, t := range bySpan {
		if i >= 15 {
			break
		}
		w("- **%d days, %d meetings** (%s to %s): %s%s\n",
			int(t.LastStart.Sub(t.FirstStart).Hours()/24), len(t.MeetingIDs),
			t.FirstStart.Format("2006-01-02"), t.LastStart.Format("2006-01-02"),
			publicText(t.Sample, 200), outcomeSuffix(t.Key))
	}
	w("\n")

	if err := os.MkdirAll(dirOf(outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("threads report written to %s\n", outPath)
	return nil
}
