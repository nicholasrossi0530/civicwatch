package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/nicholasrossi0530/civicwatch/internal/config"
	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

// cmdAddCity scaffolds a city config from its public Municode PublishPage
// URL, validates it against the live portal, and writes cities/<slug>.json.
// Onboarding a city is this command plus backfill: no code changes.
func cmdAddCity(args []string) error {
	fs := flag.NewFlagSet("add-city", flag.ExitOnError)
	portalURL := fs.String("url", "", "the portal URL: a Municode PublishPage link, or the city site's /AgendaCenter for CivicPlus")
	kind := fs.String("kind", "municode", "portal vendor: municode or civicplus")
	name := fs.String("name", "", "city name, e.g. \"Bay City\"")
	slug := fs.String("slug", "", "short slug, e.g. bay-city (default: name lowercased)")
	swagit := fs.String("swagit", "", "optional Swagit video host, e.g. citytx.new.swagit.com")
	tz := fs.String("tz", "America/Chicago", "IANA timezone of the city")
	fs.Parse(args)
	if *portalURL == "" || *name == "" {
		return fmt.Errorf("usage: civicwatch add-city -url <PublishPage url> -name <City Name> [-slug s] [-swagit host] [-tz zone]")
	}
	if *slug == "" {
		*slug = strings.ToLower(strings.Join(strings.Fields(*name), "-"))
	}
	var srcCfg config.Source
	switch *kind {
	case "municode":
		u, err := url.Parse(*portalURL)
		if err != nil {
			return err
		}
		cid, ppid := u.Query().Get("cid"), u.Query().Get("ppid")
		if cid == "" || ppid == "" {
			return fmt.Errorf("URL carries no cid/ppid query parameters; expected a meetings.municode.com/PublishPage link")
		}
		srcCfg = config.Source{Kind: "municode", CID: cid, PPID: ppid}
	case "civicplus":
		u, err := url.Parse(*portalURL)
		if err != nil {
			return err
		}
		srcCfg = config.Source{Kind: "civicplus", URL: u.Scheme + "://" + u.Host}
	default:
		return fmt.Errorf("unknown -kind %q (municode or civicplus)", *kind)
	}

	cfg := config.Config{
		Name:     *name,
		Slug:     *slug,
		Timezone: *tz,
		DBPath:   "data/" + *slug + ".db",
		Source:   srcCfg,
		Swagit:   *swagit,
		Keywords: []string{"impact fee", "ordinance", "rezoning", "public hearing", "annexation", "bond", "tax rate"},
	}

	// Validate against the live portal before writing anything.
	src, err := newSource(&cfg)
	if err != nil {
		return err
	}
	ctx := context.Background()
	boards, err := src.Boards(ctx)
	if err != nil {
		return fmt.Errorf("portal validation failed (boards): %w", err)
	}
	allRef := cfg.Source.PPID
	if allRef == "" && len(boards) > 0 {
		allRef = boards[0].Ref
	}
	var meetings []source.Meeting
	for page := 1; page <= 3 && len(meetings) == 0; page++ {
		var err error
		meetings, _, err = src.Meetings(ctx, source.Board{Name: boards[0].Name, Ref: allRef}, page)
		if err != nil {
			return fmt.Errorf("portal validation failed (meetings): %w", err)
		}
	}
	if len(meetings) == 0 {
		return fmt.Errorf("portal returned zero meetings on the first pages; check the URL")
	}
	for _, b := range boards {
		if b.Ref != cfg.Source.PPID {
			cfg.Boards = append(cfg.Boards, b.Name)
		}
	}

	path := config.CityPath(*slug)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists; edit it directly or remove it first", path)
	}
	if err := os.MkdirAll(dirOf(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("%s written and validated: %d meetings on page 1, %d boards\n", path, len(meetings), len(boards))
	fmt.Printf("latest meeting: %s (%s)\n", meetings[0].Title, meetings[0].Start.Format("2006-01-02"))
	fmt.Printf("next: ./civicwatch backfill -city %s\n", *slug)
	fmt.Printf("personal values (ntfy topic, home address) go in cities/%s.local.json, which is gitignored\n", *slug)
	return nil
}
