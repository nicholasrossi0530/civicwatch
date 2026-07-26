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

// cmdExtract rebuilds the entities table from stored agenda items and packet
// text, then writes reports/entities.md. Entities (addresses, highways,
// money, acreage, cases, ordinances, projects, submitters) are the queryable
// layer for agent analysis and the groundwork for geographic alerting.
func cmdExtract(args []string) error {
	fs := flag.NewFlagSet("extract", flag.ExitOnError)
	configPath := fs.String("config", "civicwatch.json", "config file")
	outPath := fs.String("o", "reports/entities.md", "report output file")
	fs.Parse(args)

	a, err := newApp(*configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()

	meetings, err := a.st.Meetings("")
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for i, m := range meetings {
		items, err := a.st.Items(m.ID)
		if err != nil {
			return err
		}
		var agendaText strings.Builder
		for _, it := range items {
			agendaText.WriteString(it.Text)
			agendaText.WriteString("\n")
		}
		if err := a.extractInto(m.ID, "agenda", agendaText.String(), counts); err != nil {
			return err
		}
		packetText, err := a.st.PacketText(m.ID)
		if err != nil {
			return err
		}
		if err := a.extractInto(m.ID, "packet", packetText, counts); err != nil {
			return err
		}
		if (i+1)%100 == 0 {
			fmt.Printf("  %d of %d meetings scanned\n", i+1, len(meetings))
		}
	}
	var kinds []string
	for k := range counts {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		fmt.Printf("%-10s %d\n", k, counts[k])
	}
	return a.writeEntityReport(*outPath)
}

func (a *app) extractInto(meetingID, source, text string, counts map[string]int) error {
	if strings.TrimSpace(text) == "" {
		return a.st.ReplaceEntities(meetingID, source, nil)
	}
	seen := map[string]bool{}
	var rows []store.EntityRow
	for _, e := range extract.Text(text) {
		key := e.Kind + "\x00" + e.Norm
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, store.EntityRow{Kind: e.Kind, Value: e.Value, Norm: e.Norm, Amount: e.Amount})
		counts[e.Kind]++
	}
	return a.st.ReplaceEntities(meetingID, source, rows)
}

func (a *app) writeEntityReport(outPath string) error {
	db := a.st.DB
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("# Extracted entities, Manor meeting record\n\n")
	w("Generated %s by `civicwatch extract`. Deterministic regex extraction from agenda items and packet text; precision favored over recall, so gaps exist. Query the `entities` table for anything not shown here (see AGENTS.md).\n\n", time.Now().Format("2006-01-02"))

	sections := []struct {
		title, note, query string
	}{
		{"Projects and subdivisions by meetings mentioned", "How often each named development appears. Rising counts mean active threads.",
			`SELECT norm, count(DISTINCT meeting_id), max(value) FROM entities WHERE kind='project' GROUP BY norm HAVING count(DISTINCT meeting_id) >= 3 ORDER BY 2 DESC LIMIT 25`},
		{"Addresses by meetings mentioned", "The geographic groundwork: every street address the record names.",
			`SELECT norm, count(DISTINCT meeting_id), max(value) FROM entities WHERE kind='address' GROUP BY norm HAVING count(DISTINCT meeting_id) >= 2 ORDER BY 2 DESC LIMIT 25`},
		{"Highway references", "",
			`SELECT norm, count(DISTINCT meeting_id), max(value) FROM entities WHERE kind='highway' GROUP BY norm ORDER BY 2 DESC LIMIT 12`},
		{"Court case numbers (every one in the record)", "Litigation only surfaces in executive session listings; the cause numbers are the trail.",
			`SELECT norm, count(DISTINCT meeting_id), max(value) FROM entities WHERE kind='case' GROUP BY norm ORDER BY 2 DESC`},
		{"Top submitters (agenda text only)", "Who drives the council's business.",
			`SELECT norm, count(DISTINCT meeting_id), max(value) FROM entities WHERE kind='submitter' AND source='agenda' GROUP BY norm ORDER BY 2 DESC LIMIT 15`},
	}
	for _, s := range sections {
		w("## %s\n\n", s.title)
		if s.note != "" {
			w("%s\n\n", s.note)
		}
		rows, err := db.Query(s.query)
		if err != nil {
			return err
		}
		for rows.Next() {
			var norm, value string
			var n int
			if err := rows.Scan(&norm, &n, &value); err != nil {
				rows.Close()
				return err
			}
			w("- **%dx** %s\n", n, value)
		}
		rows.Close()
		w("\n")
	}

	w("## Largest dollar amounts (agenda or packet)\n\n")
	rows, err := db.Query(`SELECT e.value, e.amount, m.title, substr(m.start,1,10), e.source
		FROM entities e JOIN meetings m ON m.id = e.meeting_id
		WHERE e.kind='money' ORDER BY e.amount DESC LIMIT 15`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var value, title, date, source string
		var amount float64
		if err := rows.Scan(&value, &amount, &title, &date, &source); err != nil {
			rows.Close()
			return err
		}
		w("- **%s** (%s, %s, from %s)\n", value, date, title, source)
	}
	rows.Close()
	w("\n")

	if err := os.MkdirAll(dirOf(outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("entity report written to %s\n", outPath)
	return nil
}
