// civicwatch makes a city's public meeting records searchable and alerts a
// resident when something they care about hits an upcoming agenda, before
// the vote instead of after. Built first for Manor, TX.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/alert"
	"github.com/nicholasrossi0530/civicwatch/internal/config"
	"github.com/nicholasrossi0530/civicwatch/internal/extract"
	"github.com/nicholasrossi0530/civicwatch/internal/pdftext"
	"github.com/nicholasrossi0530/civicwatch/internal/source"
	"github.com/nicholasrossi0530/civicwatch/internal/source/civicplus"
	"github.com/nicholasrossi0530/civicwatch/internal/source/municode"
	"github.com/nicholasrossi0530/civicwatch/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "watch":
		err = cmdWatch(args)
	case "backfill":
		err = cmdBackfill(args)
	case "digest":
		err = cmdDigest(args)
	case "leadtime":
		err = cmdLeadtime(args)
	case "extract":
		err = cmdExtract(args)
	case "threads":
		err = cmdThreads(args)
	case "search":
		err = cmdSearch(args)
	case "serve":
		err = cmdServe(args)
	case "geocode":
		err = cmdGeocode(args)
	case "near":
		err = cmdNear(args)
	case "geojson":
		err = cmdGeoJSON(args)
	case "add-city":
		err = cmdAddCity(args)
	case "coverage":
		err = cmdCoverage(args)
	case "notify-test":
		err = cmdNotifyTest(args)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "civicwatch:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: civicwatch <command> [flags]

commands:
  watch        poll the portal once: ingest new agendas and packets, alert on keyword matches
  backfill     load every listed meeting: rows, agenda text, minutes text, packet text
  digest       write the archive digest report (reports/manor-archive-digest.md)
  leadtime     measure agenda-posting lead time (reports/agenda-leadtime.md)
  extract      rebuild the entities table (reports/entities.md)
  threads      rebuild recurring-item threads (reports/recurring-threads.md)
  search       full-text search stored agendas and minutes
  serve        run the local search UI (http://127.0.0.1:8787)
  geocode      resolve extracted addresses to coordinates (Census geocoder, cached)
  near         what is happening near an address or subdivision (-radius 0.5mi)
  geojson      export geocoded activity as GeoJSON for any map tool
  add-city     scaffold and validate a new city config from its portal URL
  coverage     write the per-city coverage report
  notify-test  send a test notification to the configured channel

Every command takes -city <slug> (default manor). Configs live in
cities/<slug>.json with personal overrides in cities/<slug>.local.json.
`)
}

type app struct {
	cfg *config.Config
	st  *store.Store
	src source.Source
}

// cityFlags adds the shared -city / -config pair to a command's FlagSet.
func cityFlags(fs *flag.FlagSet) (city, configPath *string) {
	city = fs.String("city", "manor", "city slug (loads cities/<slug>.json)")
	configPath = fs.String("config", "", "explicit config file path (overrides -city)")
	return
}

// loadConfig resolves -config, then cities/<slug>.json, then the legacy
// single-city civicwatch.json for manor.
func loadConfig(city, configPath string) (*config.Config, error) {
	if configPath != "" {
		return config.Load(configPath)
	}
	if _, err := os.Stat(config.CityPath(city)); err == nil {
		return config.LoadCity(city)
	}
	if city == "manor" {
		if _, err := os.Stat("civicwatch.json"); err == nil {
			return config.Load("civicwatch.json")
		}
	}
	return nil, fmt.Errorf("no config for city %q: expected %s (create one with add-city)", city, config.CityPath(city))
}

// newSource is the vendor registry. Adding a vendor means implementing
// source.Source and adding a case here.
func newSource(cfg *config.Config) (source.Source, error) {
	switch cfg.Source.Kind {
	case "municode":
		return municode.New(cfg.Source.CID, cfg.Source.PPID, cfg.Timezone), nil
	case "civicplus":
		return civicplus.New(cfg.Source.URL, cfg.Timezone), nil
	default:
		return nil, fmt.Errorf("unknown source kind %q", cfg.Source.Kind)
	}
}

func newAppFor(city, configPath string) (*app, error) {
	cfg, err := loadConfig(city, configPath)
	if err != nil {
		return nil, err
	}
	src, err := newSource(cfg)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dirOf(cfg.DBPath), 0o755); err != nil {
		return nil, err
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	return &app{cfg: cfg, st: st, src: src}, nil
}

func dirOf(p string) string {
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "."
	}
	return p[:i]
}

func (a *app) notifier() alert.Notifier {
	return &alert.Ntfy{Server: a.cfg.Ntfy.Server, Topic: a.cfg.Ntfy.Topic}
}

// cmdWatch runs one poll pass. The scheduler (launchd) invokes this
// repeatedly; the command itself does not loop.
func cmdWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	dryRun := fs.Bool("dry-run", false, "match and print but send no notifications")
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	ctx := context.Background()

	// Municode has an all-meetings view; other vendors poll each board's
	// newest page.
	var polls []source.Board
	if a.cfg.Source.PPID != "" {
		polls = []source.Board{{Ref: a.cfg.Source.PPID}}
	} else {
		boards, err := a.src.Boards(ctx)
		if err != nil {
			return fmt.Errorf("list boards: %w", err)
		}
		polls = boards
	}
	var meetings []source.Meeting
	for _, board := range polls {
		page, _, err := a.src.Meetings(ctx, board, 1)
		if err != nil {
			return fmt.Errorf("fetch meeting list (%s): %w", board.Name, err)
		}
		meetings = append(meetings, page...)
	}
	now := time.Now()
	fmt.Printf("polled %d board list(s): %d meetings\n", len(polls), len(meetings))

	for i := range meetings {
		m := &meetings[i]
		upcoming := !m.Start.Before(now.Truncate(24 * time.Hour))
		var items []source.Item
		if m.AgendaHTML != "" || m.AgendaPDF != "" {
			have, err := a.st.HasAgendaItems(m.ID)
			if err != nil {
				return err
			}
			if !have && upcoming {
				items, err = a.ingestAgendaItems(ctx, m)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  agenda fetch failed for %s: %v\n", m.Title, err)
				} else {
					fmt.Printf("  ingested agenda: %s (%s, %d items)\n",
						m.Title, m.Start.Format("2006-01-02"), len(items))
				}
			}
		}
		if err := a.st.UpsertMeeting(*m, items); err != nil {
			return err
		}
		if !upcoming {
			continue
		}
		// Packet text carries the staff reports and ordinance drafts, which
		// is where the substance lives; match keywords there too.
		if m.PacketPDF != "" && pdftext.Available() {
			have, err := a.st.PacketText(m.ID)
			if err != nil {
				return err
			}
			if have == "" {
				if err := a.ingestPacket(ctx, m); err != nil {
					fmt.Fprintf(os.Stderr, "  packet fetch failed for %s: %v\n", m.Title, err)
				}
			}
		}
		if err := a.alertOnMatches(ctx, *m, *dryRun); err != nil {
			return err
		}
	}
	return nil
}

// ingestAgendaItems fetches a meeting's agenda items: structured HTML when
// the portal serves it, otherwise the agenda PDF's text layer.
func (a *app) ingestAgendaItems(ctx context.Context, m *source.Meeting) ([]source.Item, error) {
	if m.AgendaHTML != "" {
		return a.src.Agenda(ctx, m)
	}
	if m.AgendaPDF != "" && pdftext.Available() {
		text, err := a.fetchPDFText(ctx, m.AgendaPDF)
		if err != nil {
			return nil, err
		}
		return extract.AgendaItems(text), nil
	}
	return nil, nil
}

func (a *app) ingestPacket(ctx context.Context, m *source.Meeting) error {
	text, err := a.fetchPDFText(ctx, m.PacketPDF)
	if err != nil {
		return err
	}
	if err := a.st.SetPacketText(m.ID, text); err != nil {
		return err
	}
	fmt.Printf("  ingested packet: %s (%s, %d chars)\n", m.Title, m.Start.Format("2006-01-02"), len(text))
	return nil
}

// alertOnMatches sends one notification per meeting covering all newly
// matched keywords, checking agenda items first and packet text (staff
// reports, ordinance drafts) second. Already-alerted keywords (per channel)
// are skipped, so a re-poll is quiet unless the meeting gained a new match.
func (a *app) alertOnMatches(ctx context.Context, m source.Meeting, dryRun bool) error {
	items, err := a.st.Items(m.ID)
	if err != nil {
		return err
	}
	packetText, err := a.st.PacketText(m.ID)
	if err != nil {
		return err
	}
	if len(items) == 0 && packetText == "" {
		return nil
	}
	n := a.notifier()
	sent, err := a.st.AlertedKeywords(m.ID, n.Name())
	if err != nil {
		return err
	}
	var matched []string
	snippet := ""
	for _, kw := range a.cfg.Keywords {
		if sent[strings.ToLower(kw)] {
			continue
		}
		hit := false
		for _, it := range items {
			if containsFold(it.Text, kw) {
				hit = true
				if snippet == "" && it.Kind == "item" {
					snippet = truncate(it.Text, 300)
				}
				break
			}
		}
		if !hit && containsFold(packetText, kw) {
			hit = true
			if snippet == "" {
				snippet = "In packet: " + packetSnippet(packetText, kw, 260)
			}
		}
		if hit {
			matched = append(matched, kw)
		}
	}
	if len(matched) == 0 {
		return nil
	}
	al := alert.Alert{
		MeetingTitle:  m.Title,
		Board:         m.Board,
		Start:         m.Start,
		DaysRemaining: daysUntil(m.Start),
		Keywords:      matched,
		Snippet:       snippet,
		Link:          m.AgendaHTML,
	}
	if dryRun {
		fmt.Printf("  DRY RUN alert: %s | %s\n", al.Title(), strings.Join(matched, ", "))
		return nil
	}
	if err := n.Send(ctx, al); err != nil {
		return fmt.Errorf("send alert for %s: %w", m.Title, err)
	}
	for _, kw := range matched {
		if _, err := a.st.AlertSent(m.ID, strings.ToLower(kw), n.Name()); err != nil {
			return err
		}
	}
	fmt.Printf("  ALERT sent (%s): %s | matched %s\n", n.Name(), al.Title(), strings.Join(matched, ", "))
	return nil
}

func cmdSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	limit := fs.Int("n", 20, "max results")
	fs.Parse(args)
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: civicwatch search <query>")
	}
	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	hits, err := a.st.Search(strings.Join(fs.Args(), " "), *limit)
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		fmt.Println("no matches")
		return nil
	}
	for _, h := range hits {
		fmt.Printf("%s  %s [%s]\n    %s\n",
			h.Meeting.Start.Format("2006-01-02"), h.Meeting.Title, h.Source,
			strings.ReplaceAll(h.Snippet, "\n", " "))
	}
	return nil
}

func cmdNotifyTest(args []string) error {
	fs := flag.NewFlagSet("notify-test", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	fs.Parse(args)
	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	n := a.notifier()
	err = n.Send(context.Background(), alert.Alert{
		MeetingTitle:  "CivicWatch test",
		Start:         time.Now().Add(48 * time.Hour),
		DaysRemaining: 2,
		Keywords:      []string{"test"},
		Snippet:       "If you can read this, the alert channel works.",
	})
	if err != nil {
		return err
	}
	fmt.Printf("test notification sent via %s\n", n.Name())
	return nil
}

func containsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

// packetSnippet returns a whitespace-collapsed window of packet text around
// the first occurrence of the keyword.
func packetSnippet(text, kw string, width int) string {
	i := strings.Index(strings.ToLower(text), strings.ToLower(kw))
	if i < 0 {
		return ""
	}
	start := i - width/3
	if start < 0 {
		start = 0
	}
	end := i + len(kw) + 2*width/3
	if end > len(text) {
		end = len(text)
	}
	return strings.Join(strings.Fields(text[start:end]), " ")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// daysUntil counts calendar days from today to the meeting date in the
// meeting's own timezone, so "1" always means tomorrow.
func daysUntil(start time.Time) int {
	loc := start.Location()
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	day := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	return int(day.Sub(today).Hours() / 24)
}
