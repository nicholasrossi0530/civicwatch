package municode

import (
	"os"
	"testing"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

// The testdata pages were fetched from the live Manor portal on 2026-07-26:
// publishpage1.html is page 1 of the All Meetings list, agenda-sample.html is
// the adaHtmlDocument for the 2026-04-18 City Council Workshop.

const allPPID = "e12611c2-0cb3-4b57-8637-b359e513146c"

func TestParseList(t *testing.T) {
	body, err := os.ReadFile("testdata/publishpage1.html")
	if err != nil {
		t.Fatal(err)
	}
	c := New("MANORTX", allPPID, "America/Chicago")
	meetings, maxPage, err := c.parseList(string(body), source.Board{Ref: allPPID})
	if err != nil {
		t.Fatal(err)
	}
	if len(meetings) != 25 {
		t.Fatalf("got %d meetings, want 25", len(meetings))
	}
	if maxPage != 18 {
		t.Errorf("got maxPage %d, want 18", maxPage)
	}
	// The 2026-04-18 City Council Workshop row, verified by eye on the live
	// site: has agenda PDF, agenda HTML, packet, no minutes, no video.
	var ws *source.Meeting
	for i := range meetings {
		if meetings[i].ID == "00635fc3c57246049f3d5b1ddbb1b084" {
			ws = &meetings[i]
		}
	}
	if ws == nil {
		t.Fatal("2026-04-18 workshop row not found by meeting id")
	}
	if ws.Title != "City Council Workshop" {
		t.Errorf("title = %q", ws.Title)
	}
	wantStart := time.Date(2026, 4, 18, 9, 0, 0, 0, ws.Start.Location())
	if !ws.Start.Equal(wantStart) {
		t.Errorf("start = %v, want %v", ws.Start, wantStart)
	}
	if ws.AgendaPDF == "" || ws.AgendaHTML == "" || ws.PacketPDF == "" {
		t.Errorf("missing document links: %+v", ws)
	}
	if ws.MinutesPDF != "" {
		t.Errorf("workshop should have no minutes link, got %q", ws.MinutesPDF)
	}
	// Every row must get some stable id.
	for _, m := range meetings {
		if m.ID == "" {
			t.Errorf("meeting %q has empty id", m.Title)
		}
	}
}

func TestParseAgenda(t *testing.T) {
	body, err := os.ReadFile("testdata/agenda-sample.html")
	if err != nil {
		t.Fatal(err)
	}
	c := New("MANORTX", allPPID, "America/Chicago")
	m := &source.Meeting{ID: "00635fc3c57246049f3d5b1ddbb1b084"}
	items, err := c.parseAgenda(string(body), m)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("no items parsed")
	}
	// Verified by eye against the live document: one lettered item under
	// CALL TO ORDER, discussing charter amendments.
	var found *source.Item
	for i := range items {
		if items[i].Kind == "item" && items[i].Label == "A" {
			found = &items[i]
			break
		}
	}
	if found == nil {
		t.Fatal("item A not found")
	}
	if want := "Discussion of proposed City Charter Amendments."; found.Text != want {
		t.Errorf("item A text = %q, want %q", found.Text, want)
	}
	if found.Section == "" {
		t.Error("item A has no section")
	}
	// Location comes from the header's third line.
	if m.Location == "" {
		t.Error("location not parsed from header")
	}
	// The posting certification says Tuesday, April 14, 2026.
	want := time.Date(2026, 4, 14, 0, 0, 0, 0, m.AgendaPosted.Location())
	if !m.AgendaPosted.Equal(want) {
		t.Errorf("agenda posted = %v, want %v", m.AgendaPosted, want)
	}
}
