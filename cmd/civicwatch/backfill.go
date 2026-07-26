package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/nicholasrossi0530/civicwatch/internal/pdftext"
	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

// cmdBackfill loads every meeting the portal lists: listing rows from each
// board's pages (so meetings get board attribution), then the all-meetings
// pages for anything not in a board list, then agenda text and minutes text
// for every meeting that has the documents. Re-running skips what is already
// stored, so an interrupted backfill resumes.
func cmdBackfill(args []string) error {
	fs := flag.NewFlagSet("backfill", flag.ExitOnError)
	configPath := fs.String("config", "civicwatch.json", "config file")
	skipMinutes := fs.Bool("skip-minutes", false, "do not download minutes PDFs")
	fs.Parse(args)

	a, err := newApp(*configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	ctx := context.Background()

	boards, err := a.src.Boards(ctx)
	if err != nil {
		return fmt.Errorf("list boards: %w", err)
	}
	fmt.Printf("%d boards found\n", len(boards))

	// Pass 1: listing rows. Board-specific lists first so meetings carry
	// their board name; the all-meetings list catches strays.
	seen := map[string]bool{}
	for _, b := range boards {
		name := b.Name
		if b.Ref == a.cfg.Source.PPID {
			name = ""
		}
		count := 0
		for page := 1; ; page++ {
			meetings, more, err := a.src.Meetings(ctx, source.Board{Name: name, Ref: b.Ref}, page)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s page %d: %v (skipping board)\n", b.Name, page, err)
				break
			}
			for _, m := range meetings {
				if name == "" && seen[m.ID] {
					continue
				}
				seen[m.ID] = true
				if err := a.st.UpsertMeeting(m, nil); err != nil {
					return err
				}
				count++
			}
			if !more {
				break
			}
		}
		fmt.Printf("  %-55s %d rows\n", b.Name, count)
	}

	// Pass 2: agenda text.
	stored, err := a.st.Meetings("agenda_html != ''")
	if err != nil {
		return err
	}
	fetched, skipped, failed := 0, 0, 0
	for _, sm := range stored {
		have, err := a.st.HasAgendaItems(sm.ID)
		if err != nil {
			return err
		}
		if have {
			skipped++
			continue
		}
		m := source.Meeting{
			ID: sm.ID, Board: sm.Board, Title: sm.Title, Start: sm.Start,
			AgendaHTML: sm.AgendaHTML,
		}
		items, err := a.src.Agenda(ctx, &m)
		if err != nil {
			failed++
			fmt.Fprintf(os.Stderr, "  agenda %s (%s): %v\n", sm.Title, sm.Start.Format("2006-01-02"), err)
			continue
		}
		if err := a.st.UpsertMeeting(m, items); err != nil {
			return err
		}
		fetched++
		if fetched%25 == 0 {
			fmt.Printf("  agendas: %d fetched\n", fetched)
		}
	}
	fmt.Printf("agendas: %d fetched, %d already stored, %d failed\n", fetched, skipped, failed)

	// Pass 3: minutes text.
	if *skipMinutes {
		return nil
	}
	if !pdftext.Available() {
		fmt.Fprintln(os.Stderr, "pdftotext not found on PATH; skipping minutes text (brew install poppler)")
		return nil
	}
	withMinutes, err := a.st.Meetings("minutes_pdf != '' AND has_minutes_text = 0")
	if err != nil {
		return err
	}
	mFetched, mFailed := 0, 0
	for _, sm := range withMinutes {
		pdf, err := a.src.FetchPDF(ctx, sm.MinutesPDF)
		if err != nil {
			mFailed++
			fmt.Fprintf(os.Stderr, "  minutes %s (%s): %v\n", sm.Title, sm.Start.Format("2006-01-02"), err)
			continue
		}
		text, err := pdftext.Extract(pdf)
		if err != nil {
			mFailed++
			fmt.Fprintf(os.Stderr, "  minutes %s (%s): %v\n", sm.Title, sm.Start.Format("2006-01-02"), err)
			continue
		}
		if strings.TrimSpace(text) == "" {
			mFailed++
			fmt.Fprintf(os.Stderr, "  minutes %s (%s): empty text layer (scanned?)\n", sm.Title, sm.Start.Format("2006-01-02"))
			continue
		}
		if err := a.st.SetMinutesText(sm.ID, text); err != nil {
			return err
		}
		mFetched++
		if mFetched%25 == 0 {
			fmt.Printf("  minutes: %d extracted\n", mFetched)
		}
	}
	fmt.Printf("minutes: %d extracted, %d failed or empty\n", mFetched, mFailed)
	return nil
}
