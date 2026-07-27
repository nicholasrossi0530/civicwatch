package civicplus

import (
	"os"
	"testing"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

// The contract every adapter's golden tests assert: it satisfies
// source.Source, listing rows carry stable IDs, dates, and document links,
// and agenda parsing yields items. Testdata is the live Elgin, TX portal
// fetched 2026-07-27.

var _ source.Source = (*Client)(nil)

func TestParseBoards(t *testing.T) {
	body, err := os.ReadFile("testdata/agendacenter.html")
	if err != nil {
		t.Fatal(err)
	}
	boards, years, err := parseBoards(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(boards) < 8 {
		t.Fatalf("got %d boards, want at least 8: %+v", len(boards), boards)
	}
	var council source.Board
	for _, b := range boards {
		if b.Name == "City Council" {
			council = b
		}
	}
	if council.Ref == "" {
		t.Fatal("City Council category not found")
	}
	if len(years[council.Ref]) < 5 {
		t.Fatalf("council years too few: %v", years[council.Ref])
	}
	for i := 1; i < len(years[council.Ref]); i++ {
		if years[council.Ref][i] >= years[council.Ref][i-1] {
			t.Fatal("years must be descending and unique")
		}
	}
}

func TestParseRows(t *testing.T) {
	body, err := os.ReadFile("testdata/year2022.html")
	if err != nil {
		t.Fatal(err)
	}
	c := New("https://www.elgintx.com", "America/Chicago")
	meetings, err := c.parseRows(string(body), source.Board{Name: "City Council", Ref: "2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(meetings) < 30 {
		t.Fatalf("got %d meetings, want the 2022 archive (35 rows)", len(meetings))
	}
	withPosted, withMinutes, withHTML := 0, 0, 0
	for _, m := range meetings {
		if m.ID == "" {
			t.Fatalf("meeting without id: %+v", m)
		}
		if m.Start.Year() != 2022 {
			t.Fatalf("meeting outside requested year: %+v", m)
		}
		if !m.AgendaPosted.IsZero() {
			withPosted++
			if !m.AgendaPosted.Before(m.Start.Add(24 * time.Hour)) {
				t.Errorf("posted after meeting day: %+v", m)
			}
		}
		if m.MinutesPDF != "" {
			withMinutes++
		}
		if m.AgendaHTML != "" {
			withHTML++
		}
	}
	if withPosted < 25 {
		t.Errorf("posted timestamps parsed for only %d rows", withPosted)
	}
	if withHTML < 25 {
		t.Errorf("html agendas found for only %d rows", withHTML)
	}
	if withMinutes == 0 {
		t.Error("no minutes links parsed from the 2022 archive")
	}
	withPacket := 0
	for _, m := range meetings {
		if m.PacketPDF != "" {
			withPacket++
		}
	}
	if withPacket < 20 {
		t.Errorf("packet links (?packet=true) parsed for only %d rows", withPacket)
	}
}
