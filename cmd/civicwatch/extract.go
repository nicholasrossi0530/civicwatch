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

// cmdExtract rebuilds the derived layers from stored text: the entities
// table (addresses, highways, money with context tags, acreage, cases,
// ordinances, projects, submitters) and the decisions table (dispositions
// and votes parsed from minutes reproduced in packets). Writes
// reports/entities.md and reports/money.md.
func cmdExtract(args []string) error {
	fs := flag.NewFlagSet("extract", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	outPath := fs.String("o", "", "report output file (default reports/<city>/entities.md)")
	moneyPath := fs.String("money-o", "", "money report output file (default reports/<city>/money.md)")
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	if *outPath == "" {
		*outPath = a.cfg.ReportDir() + "/entities.md"
	}
	if *moneyPath == "" {
		*moneyPath = a.cfg.ReportDir() + "/money.md"
	}

	meetings, err := a.st.Meetings("")
	if err != nil {
		return err
	}
	res := newResolver(meetings, a.cfg.Name)
	counts := map[string]int{}
	decided, unresolved := 0, 0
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
		minutesText := ""
		if m.HasMinutesText {
			minutesText, err = a.st.MinutesText(m.ID)
			if err != nil {
				return err
			}
		}
		rows, skipped, err := a.resolveDecisions(res, m, packetText, minutesText)
		if err != nil {
			return err
		}
		if err := a.st.ReplaceDecisions(m.ID, rows); err != nil {
			return err
		}
		decided += len(rows)
		unresolved += skipped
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
	var storedDecisions int
	a.st.DB.QueryRow(`SELECT count(*) FROM decisions`).Scan(&storedDecisions)
	fmt.Printf("decisions  %d parsed, %d stored after dedupe, %d dropped (unresolvable attribution)\n",
		decided, storedDecisions, unresolved)
	fmt.Println("note: cite numbers from `civicwatch stats`, not from this console output")
	if err := a.writeEntityReport(*outPath); err != nil {
		return err
	}
	return a.writeMoneyReport(*moneyPath)
}

// resolver maps a minutes date and body hint to a stored meeting, and
// caches each meeting's items for label matching.
type resolver struct {
	byDate    map[string][]store.Meeting
	byID      map[string]store.Meeting
	items     map[string][]store.ItemText
	cityWords map[string]bool
}

func newResolver(meetings []store.Meeting, cityName string) *resolver {
	r := &resolver{byDate: map[string][]store.Meeting{}, byID: map[string]store.Meeting{}, items: map[string][]store.ItemText{}, cityWords: map[string]bool{}}
	for _, w := range strings.Fields(strings.ToLower(cityName)) {
		r.cityWords[w] = true
	}
	for _, m := range meetings {
		r.byID[m.ID] = m
	}
	for _, m := range meetings {
		key := m.Start.Format("2006-01-02")
		r.byDate[key] = append(r.byDate[key], m)
	}
	return r
}

var hintStop = map[string]bool{"city": true, "of": true, "the": true, "tx": true, "texas": true, "minutes": true, "session": true}

// meetingFor picks the meeting a minutes block describes. Single candidate
// on the date wins; multiple candidates are scored by word overlap with the
// minutes header (so "Workshop" minutes resolve to the workshop, not the
// regular meeting); a tie resolves to nothing, precision over recall.
func (r *resolver) meetingFor(d extract.Decision) (store.Meeting, bool) {
	cands := r.byDate[d.MinutesDate.Format("2006-01-02")]
	if len(cands) == 0 {
		return store.Meeting{}, false
	}
	if len(cands) == 1 {
		return cands[0], true
	}
	hintWords := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(d.BodyHint)) {
		if !hintStop[w] && !r.cityWords[w] {
			hintWords[w] = true
		}
	}
	best, bestScore, ties := store.Meeting{}, -1, 0
	for _, c := range cands {
		score := 0
		for _, w := range strings.Fields(strings.ToLower(c.Board + " " + c.Title)) {
			if hintWords[w] {
				score++
			}
		}
		switch {
		case score > bestScore:
			best, bestScore, ties = c, score, 1
		case score == bestScore:
			ties++
		}
	}
	if ties > 1 {
		return store.Meeting{}, false
	}
	return best, true
}

// resolveDecisions parses minutes reproduced in the packet plus the
// meeting's own standalone minutes document (when the city publishes real
// minutes), and resolves each decision to a meeting, item position, and
// thread key. The standalone parse is seeded with the meeting's own date
// since the caller already knows whose minutes they are.
func (a *app) resolveDecisions(res *resolver, m store.Meeting, packetText, minutesText string) ([]store.DecisionRow, int, error) {
	type attributed struct {
		d      extract.Decision
		direct string // meeting id when attribution is already known
	}
	var parsed []attributed
	if strings.TrimSpace(packetText) != "" {
		for _, d := range extract.Decisions(packetText) {
			parsed = append(parsed, attributed{d: d})
		}
	}
	if strings.TrimSpace(minutesText) != "" {
		seed := time.Date(m.Start.Year(), m.Start.Month(), m.Start.Day(), 0, 0, 0, 0, time.UTC)
		for _, d := range extract.DecisionsSeeded(minutesText, seed, m.Board+" "+m.Title) {
			a := attributed{d: d}
			// The caller knows whose minutes these are; when the document
			// still reads as its own meeting's date, attribute directly
			// instead of tie-scoring against same-day siblings.
			if d.MinutesDate.Equal(seed) {
				a.direct = m.ID
			}
			parsed = append(parsed, a)
		}
	}
	if len(parsed) == 0 {
		return nil, 0, nil
	}
	var rows []store.DecisionRow
	skipped := 0
	for _, ad := range parsed {
		d := ad.d
		var m store.Meeting
		if ad.direct != "" {
			var ok bool
			if m, ok = res.byID[ad.direct]; !ok {
				skipped++
				continue
			}
		} else {
			var ok bool
			m, ok = res.meetingFor(d)
			if !ok {
				var derr error
				m, ok, derr = a.disambiguateByItem(res, d)
				if derr != nil {
					return nil, 0, derr
				}
				if !ok {
					skipped++
					continue
				}
			}
		}
		items, ok := res.items[m.ID]
		if !ok {
			var err error
			items, err = a.st.Items(m.ID)
			if err != nil {
				return nil, 0, err
			}
			res.items[m.ID] = items
		}
		pos, threadKey := -1, ""
		for _, it := range items {
			if it.Kind == "item" && it.Label == d.AgendaRef {
				pos, threadKey = it.Position, extract.ThreadKey(it.Text)
				break
			}
		}
		rows = append(rows, store.DecisionRow{
			MeetingID: m.ID, AgendaRef: d.AgendaRef, ItemPosition: pos,
			ThreadKey: threadKey, Disposition: d.Disposition,
			VoteFor: d.VoteFor, VoteAgainst: d.VoteAgainst,
			Mover: d.Mover, Seconder: d.Seconder, SourceSpan: d.SourceSpan,
		})
	}
	return rows, skipped, nil
}

// disambiguateByItem breaks a same-day tie by matching the minutes'
// restated item text against each candidate meeting's agenda items: the
// meeting whose item with the same label carries the same normalized text
// is the meeting the minutes describe. A tie or no match still drops.
func (a *app) disambiguateByItem(res *resolver, d extract.Decision) (store.Meeting, bool, error) {
	if d.ItemHint == "" || d.AgendaRef == "" {
		return store.Meeting{}, false, nil
	}
	hintKey := extract.ThreadKey(d.ItemHint)
	if len(hintKey) < 20 {
		return store.Meeting{}, false, nil
	}
	cands := res.byDate[d.MinutesDate.Format("2006-01-02")]
	var winner store.Meeting
	matches := 0
	for _, c := range cands {
		items, ok := res.items[c.ID]
		if !ok {
			var err error
			items, err = a.st.Items(c.ID)
			if err != nil {
				return store.Meeting{}, false, err
			}
			res.items[c.ID] = items
		}
		for _, it := range items {
			if it.Kind != "item" || it.Label != d.AgendaRef {
				continue
			}
			key := extract.ThreadKey(it.Text)
			if key == hintKey || (len(key) > 40 && len(hintKey) > 40 && key[:40] == hintKey[:40]) {
				winner = c
				matches++
			}
			break
		}
	}
	if matches == 1 {
		return winner, true, nil
	}
	return store.Meeting{}, false, nil
}

func (a *app) extractor() *extract.Extractor { return extract.New(a.cfg.Name) }

func (a *app) extractInto(meetingID, source, text string, counts map[string]int) error {
	if strings.TrimSpace(text) == "" {
		return a.st.ReplaceEntities(meetingID, source, nil)
	}
	seen := map[string]bool{}
	var rows []store.EntityRow
	for _, e := range a.extractor().Text(text) {
		key := e.Kind + "\x00" + e.Norm
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, store.EntityRow{Kind: e.Kind, Value: e.Value, Norm: e.Norm, Amount: e.Amount, Tag: e.Tag})
		counts[e.Kind]++
	}
	return a.st.ReplaceEntities(meetingID, source, rows)
}

// writeMoneyReport groups money entities by context tag. A bare figure is
// meaningless; the tag says whether it is Manor's own spending, debt, an
// appraisal, or someone else's number quoted for context.
func (a *app) writeMoneyReport(outPath string) error {
	db := a.st.DB
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	w("# Money in the %s record, by context\n\n", a.cfg.Name)
	w("Generated %s by `civicwatch extract`. Each dollar figure is tagged by its surrounding text. ", time.Now().Format("2006-01-02"))
	w("Counts are per meeting and source; the same figure quoted at five meetings counts five times, which is itself a signal of attention.\n\n")

	w("| Tag | Figures | Meetings | Largest |\n|---|---|---|---|\n")
	rows, err := db.Query(`SELECT context_tag, count(*), count(DISTINCT meeting_id), max(amount)
		FROM entities WHERE kind='money' GROUP BY context_tag ORDER BY count(*) DESC`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var tag string
		var n, mtgs int
		var maxAmt float64
		if err := rows.Scan(&tag, &n, &mtgs, &maxAmt); err != nil {
			rows.Close()
			return err
		}
		w("| %s | %d | %d | $%s |\n", tag, n, mtgs, humanAmount(maxAmt))
	}
	rows.Close()
	w("\n")

	for _, tag := range []string{"spend/contract", "bond/CO", "assessment/PID", "abatement", "appraised_value", "comparable", "other"} {
		w("## %s, largest\n\n", tag)
		rows, err := db.Query(`SELECT e.value, substr(m.start,1,10), m.title, e.source
			FROM entities e JOIN meetings m ON m.id = e.meeting_id
			WHERE e.kind='money' AND e.context_tag = ?
			GROUP BY e.norm ORDER BY e.amount DESC LIMIT 8`, tag)
		if err != nil {
			return err
		}
		for rows.Next() {
			var value, date, title, source string
			if err := rows.Scan(&value, &date, &title, &source); err != nil {
				rows.Close()
				return err
			}
			w("- **%s** (%s, %s, %s)\n", value, date, title, source)
		}
		rows.Close()
		w("\n")
	}

	if err := os.MkdirAll(dirOf(outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("money report written to %s\n", outPath)
	return nil
}

func (a *app) writeEntityReport(outPath string) error {
	db := a.st.DB
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("# Extracted entities, %s meeting record\n\n", a.cfg.Name)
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
