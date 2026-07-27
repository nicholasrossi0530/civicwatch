package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/nicholasrossi0530/civicwatch/internal/pdftext"
	"github.com/nicholasrossi0530/civicwatch/internal/source"
	"github.com/nicholasrossi0530/civicwatch/internal/store"
)

// cmdBackfill loads every meeting the portal lists: listing rows from each
// board's pages (so meetings get board attribution), then the all-meetings
// pages for anything not in a board list, then agenda text, minutes text,
// and packet text for every meeting that has the documents. Re-running skips
// what is already stored, so an interrupted backfill resumes.
func cmdBackfill(args []string) error {
	fs := flag.NewFlagSet("backfill", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	skipMinutes := fs.Bool("skip-minutes", false, "do not download minutes PDFs")
	skipPackets := fs.Bool("skip-packets", false, "do not download packet PDFs")
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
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

	// Pass 2: agenda text (structured HTML when the portal serves it, the
	// agenda PDF's text layer otherwise).
	stored, err := a.st.Meetings("agenda_html != '' OR agenda_pdf != ''")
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
			AgendaHTML: sm.AgendaHTML, AgendaPDF: sm.AgendaPDF,
		}
		items, err := a.ingestAgendaItems(ctx, &m)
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

	// Pass 3: minutes text. Pass 4: packet text.
	if !*skipMinutes {
		if err := a.extractPDFTexts(ctx, "minutes", "minutes_pdf != '' AND has_minutes_text = 0",
			func(m store.Meeting) string { return m.MinutesPDF }, a.st.SetMinutesText); err != nil {
			return err
		}
	}
	if !*skipPackets {
		if err := a.extractPDFTexts(ctx, "packet", "packet_pdf != '' AND has_packet_text = 0",
			func(m store.Meeting) string { return m.PacketPDF }, a.st.SetPacketText); err != nil {
			return err
		}
	}
	return nil
}

// extractPDFTexts downloads each matching meeting's PDF, extracts its text
// layer, and stores it. Failures skip the meeting rather than aborting the
// pass; a re-run retries only what is still missing.
func (a *app) extractPDFTexts(ctx context.Context, kind, where string,
	url func(store.Meeting) string, save func(id, text string) error) error {
	if !pdftext.Available() {
		fmt.Fprintf(os.Stderr, "pdftotext not found on PATH; skipping %s text (brew install poppler)\n", kind)
		return nil
	}
	pending, err := a.st.Meetings(where)
	if err != nil {
		return err
	}
	fetched, failed := 0, 0
	for _, sm := range pending {
		text, err := a.fetchPDFText(ctx, url(sm))
		if err != nil {
			failed++
			fmt.Fprintf(os.Stderr, "  %s %s (%s): %v\n", kind, sm.Title, sm.Start.Format("2006-01-02"), err)
			continue
		}
		if err := save(sm.ID, text); err != nil {
			return err
		}
		fetched++
		if fetched%25 == 0 {
			fmt.Printf("  %s: %d of %d extracted\n", kind, fetched, len(pending))
		}
	}
	fmt.Printf("%s: %d extracted, %d failed or empty\n", kind, fetched, failed)
	return nil
}

// fetchPDFText streams a PDF to a temp file and extracts its text layer.
func (a *app) fetchPDFText(ctx context.Context, url string) (string, error) {
	tmp, err := os.CreateTemp("", "civicwatch-*.pdf")
	if err != nil {
		return "", err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := a.src.FetchDocumentToFile(ctx, url, tmp.Name()); err != nil {
		return "", err
	}
	text, err := pdftext.ExtractFile(tmp.Name())
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("empty text layer (scanned?)")
	}
	return text, nil
}
