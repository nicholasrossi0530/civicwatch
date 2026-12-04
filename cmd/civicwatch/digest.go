package main

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// cmdDigest writes a human-readable Markdown report of what is in the
// archive. Regenerating overwrites the file, so hand edits do not survive a
// re-run.
func cmdDigest(args []string) error {
	fs := flag.NewFlagSet("digest", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	outPath := fs.String("o", "", "output file (default reports/<city>/archive-digest.md)")
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	if *outPath == "" {
		*outPath = a.cfg.ReportDir() + "/archive-digest.md"
	}
	db := a.st.DB

	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("# %s meeting archive digest\n\n", a.cfg.Name)
	w("Generated %s by `civicwatch digest` from the local database. ", time.Now().Format("2006-01-02"))
	w("Source: the city's public meeting portal (%s).\n\n", a.src.Name())

	// Totals.
	var total int
	var minStart, maxStart string
	if err := db.QueryRow(`SELECT count(*), min(start), max(start) FROM meetings`).Scan(&total, &minStart, &maxStart); err != nil {
		return err
	}
	var withAgenda, withMinutes, withVideo, withItems int
	db.QueryRow(`SELECT count(*) FROM meetings WHERE agenda_pdf != '' OR agenda_html != ''`).Scan(&withAgenda)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE has_minutes_text = 1`).Scan(&withMinutes)
	db.QueryRow(`SELECT count(*) FROM meetings WHERE video_url != ''`).Scan(&withVideo)
	db.QueryRow(`SELECT count(DISTINCT meeting_id) FROM items_fts`).Scan(&withItems)
	first, _ := time.Parse(time.RFC3339, minStart)
	last, _ := time.Parse(time.RFC3339, maxStart)
	w("## The archive at a glance\n\n")
	w("- **%d meetings** from %s to %s\n", total, first.Format("January 2006"), last.Format("January 2006"))
	w("- %d have a published agenda; structured agenda text is stored for %d\n", withAgenda, withItems)
	w("- %d have searchable minutes text; %d have video recordings\n\n", withMinutes, withVideo)

	// Per board.
	w("## Meetings by body\n\n")
	w("| Body | Meetings | First | Last |\n|---|---|---|---|\n")
	rows, err := db.Query(`SELECT board, count(*), min(start), max(start) FROM meetings
		GROUP BY board ORDER BY count(*) DESC`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var board, mn, mx string
		var n int
		if err := rows.Scan(&board, &n, &mn, &mx); err != nil {
			rows.Close()
			return err
		}
		if board == "" {
			board = "(not in any board list)"
		}
		f, _ := time.Parse(time.RFC3339, mn)
		l, _ := time.Parse(time.RFC3339, mx)
		w("| %s | %d | %s | %s |\n", board, n, f.Format("Jan 2006"), l.Format("Jan 2006"))
	}
	rows.Close()
	w("\n")

	// Per year. The hearings query runs first: the store holds a single
	// SQLite connection, so two result sets cannot be open at once.
	w("## Meetings per year\n\n")
	hearingsByYear := map[string]int{}
	hr, err := db.Query(`SELECT substr(m.start, 1, 4) y, count(*) FROM items_fts i
		JOIN meetings m ON m.id = i.meeting_id
		WHERE i.kind = 'item' AND lower(i.text) LIKE '%public hearing%' GROUP BY y`)
	if err != nil {
		return err
	}
	for hr.Next() {
		var y string
		var n int
		hr.Scan(&y, &n)
		hearingsByYear[y] = n
	}
	hr.Close()
	rows, err = db.Query(`SELECT substr(start, 1, 4) y, count(*) FROM meetings GROUP BY y ORDER BY y`)
	if err != nil {
		return err
	}
	w("| Year | Meetings | Public hearing items |\n|---|---|---|\n")
	for rows.Next() {
		var y string
		var n int
		if err := rows.Scan(&y, &n); err != nil {
			rows.Close()
			return err
		}
		w("| %s | %d | %d |\n", y, n, hearingsByYear[y])
	}
	rows.Close()
	w("\n")

	// Recurring agenda items.
	w("## Recurring agenda items\n\n")
	w("Items whose (normalized) text appears on many agendas. These are the standing business of the city.\n\n")
	type recur struct {
		text  string
		count int
	}
	norm := map[string]*recur{}
	rows, err = db.Query(`SELECT text FROM items_fts WHERE kind = 'item'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t string
		rows.Scan(&t)
		n := normalizeItem(t)
		if len(n) < 25 {
			continue
		}
		if r, ok := norm[n]; ok {
			r.count++
		} else {
			norm[n] = &recur{text: t, count: 1}
		}
	}
	rows.Close()
	var recurs []*recur
	for _, r := range norm {
		if r.count >= 4 {
			recurs = append(recurs, r)
		}
	}
	sort.Slice(recurs, func(i, j int) bool { return recurs[i].count > recurs[j].count })
	if len(recurs) > 15 {
		recurs = recurs[:15]
	}
	for _, r := range recurs {
		w("- **%dx** %s\n", r.count, publicText(r.text, 200))
	}
	w("\n")

	// Most mentioned terms. The city's own name is noise in its own record.
	cityWords := map[string]bool{}
	for _, word := range strings.Fields(strings.ToLower(a.cfg.Name)) {
		cityWords[word] = true
	}
	w("## Most mentioned terms\n\n")
	w("Word frequency over all agenda item text, procedural words removed. A rough map of what the city government spends its attention on.\n\n")
	counts := map[string]int{}
	rows, err = db.Query(`SELECT text FROM items_fts WHERE kind = 'item'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t string
		rows.Scan(&t)
		for _, word := range reWord.FindAllString(strings.ToLower(t), -1) {
			if len(word) < 4 || stopwords[word] || cityWords[word] {
				continue
			}
			counts[word]++
		}
	}
	rows.Close()
	type wc struct {
		word  string
		count int
	}
	var wcs []wc
	for word, n := range counts {
		if n >= 10 {
			wcs = append(wcs, wc{word, n})
		}
	}
	sort.Slice(wcs, func(i, j int) bool { return wcs[i].count > wcs[j].count })
	if len(wcs) > 40 {
		wcs = wcs[:40]
	}
	var terms []string
	for _, x := range wcs {
		terms = append(terms, fmt.Sprintf("%s (%d)", x.word, x.count))
	}
	w("%s\n\n", strings.Join(terms, ", "))

	// Big dollar amounts.
	w("## Largest dollar amounts on any agenda\n\n")
	type moneyItem struct {
		amount float64
		text   string
		title  string
		date   string
	}
	var monies []moneyItem
	rows, err = db.Query(`SELECT i.text, m.title, m.start FROM items_fts i
		JOIN meetings m ON m.id = i.meeting_id WHERE i.kind = 'item' AND i.text LIKE '%$%'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t, title, start string
		rows.Scan(&t, &title, &start)
		best := 0.0
		for _, ms := range reMoney.FindAllStringSubmatch(t, -1) {
			v, err := strconv.ParseFloat(strings.ReplaceAll(ms[1], ",", ""), 64)
			if err == nil && v > best {
				best = v
			}
		}
		if best >= 100000 {
			d, _ := time.Parse(time.RFC3339, start)
			monies = append(monies, moneyItem{best, t, title, d.Format("2006-01-02")})
		}
	}
	rows.Close()
	sort.Slice(monies, func(i, j int) bool { return monies[i].amount > monies[j].amount })
	if len(monies) > 12 {
		monies = monies[:12]
	}
	for _, mi := range monies {
		w("- **$%s** (%s, %s) %s\n", humanAmount(mi.amount), mi.date, mi.title, publicText(mi.text, 220))
	}
	w("\n")

	if err := os.MkdirAll(dirOf(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("digest written to %s\n", *outPath)
	return nil
}

var (
	reWord  = regexp.MustCompile(`[a-z][a-z']+`)
	reMoney = regexp.MustCompile(`\$\s?([\d,]+(?:\.\d+)?)`)
)

func normalizeItem(s string) string {
	s = strings.ToLower(s)
	s = regexp.MustCompile(`[^a-z0-9 ]`).ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

func humanAmount(v float64) string {
	s := strconv.FormatFloat(v, 'f', 0, 64)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	return strings.Join(parts, ",")
}

var stopwords = map[string]bool{
	// procedural and boilerplate
	"consideration": true, "discussion": true, "possible": true, "action": true,
	"approve": true, "approval": true, "approving": true, "regarding": true,
	"minutes": true, "meeting": true, "meetings": true, "regular": true,
	"session": true, "city": true, "council": true, "texas": true,
	"item": true, "items": true, "agenda": true, "adjourn": true,
	"adjournment": true, "order": true, "quorum": true, "present": true,
	"call": true, "motion": true, "second": true, "vote": true, "member": true,
	"members": true, "mayor": true, "staff": true, "presentation": true,
	"update": true, "report": true, "hereby": true, "certify": true,
	"notice": true, "posted": true, "commission": true, "committee": true,
	"board": true, "authorize": true, "authorizing": true, "related": true,
	"take": true, "will": true, "shall": true, "this": true, "that": true,
	"with": true, "from": true, "upon": true, "into": true, "such": true,
	"section": true, "code": true, "chapter": true, "first": true,
	"reading": true, "adoption": true, "adopting": true, "amending": true,
	"amendment": true, "amendments": true, "between": true, "through": true,
	"following": true, "certain": true, "matters": true, "and/or": true,
	"pursuant": true, "government": true, "executive": true, "attorney": true,
	"consultation": true, "deliberation": true, "convene": true,
	"reconvene": true, "closed": true, "open": true, "public": true,
	"hearing": true, "hear": true, "comments": true, "citizen": true,
	"citizens": true, "date": true, "time": true, "location": true,
	"discuss": true, "receive": true, "recommendation": true,
	"consider": true, "acting": true, "behalf": true, "state": true,
	"submitted": true, "director": true, "being": true, "more": true,
	"less": true, "providing": true, "conduct": true, "manager": true,
	"applicant": true, "owner": true, "located": true, "generally": true,
	"known": true, "also": true, "interim": true,
}
