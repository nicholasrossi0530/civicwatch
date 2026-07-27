package legistar

import (
	"os"
	"testing"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

// Contract: the adapter satisfies source.Source, listing rows carry stable
// ids, dates, and document links, mirroring the Municode and CivicPlus
// golden tests. Fixtures are live pages and API payloads saved 2026-07-27:
// Pflugerville's calendar (default view and the 2024 year postback) and
// Round Rock's events API.
var _ source.Source = (*Client)(nil)

func TestParseCalendarDefaultView(t *testing.T) {
	body, err := os.ReadFile("testdata/pflug-cal.html")
	if err != nil {
		t.Fatal(err)
	}
	c := New("pflugerville", "html", "America/Chicago")
	meetings, err := c.ParseCalendar(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(meetings) == 0 {
		t.Fatal("no rows parsed from the default calendar view")
	}
	for _, m := range meetings {
		if m.ID == "" || m.Title == "" || m.Start.IsZero() {
			t.Errorf("incomplete row: %+v", m)
		}
	}
}

func TestParseCalendarYearArchive(t *testing.T) {
	body, err := os.ReadFile("testdata/pflug-2024.html")
	if err != nil {
		t.Fatal(err)
	}
	c := New("pflugerville", "html", "America/Chicago")
	meetings, err := c.ParseCalendar(string(body))
	if err != nil {
		t.Fatal(err)
	}
	// The fixture holds 100 grid rows; one (a Parks and Recreation
	// Commission entry with no MeetingDetail link, hence no stable id) is
	// dropped for precision. Known noise, pinned here.
	if len(meetings) != 99 {
		t.Fatalf("got %d rows, want 99 (100 grid rows, 1 without a stable id)", len(meetings))
	}
	withAgenda, withMinutes := 0, 0
	for _, m := range meetings {
		if m.Start.Year() != 2024 {
			t.Errorf("row outside 2024: %v %s", m.Start, m.Title)
		}
		if m.AgendaPDF != "" {
			withAgenda++
		}
		if m.MinutesPDF != "" {
			withMinutes++
		}
	}
	if withAgenda < 50 || withMinutes < 30 {
		t.Errorf("document links look wrong: %d agendas, %d minutes of 100", withAgenda, withMinutes)
	}
	// Pager target extraction: page 2 must be discoverable for the walk.
	if nextPagerTarget(string(body), 2) == "" {
		t.Error("page-2 pager target not found")
	}
	// Year list extraction feeds the archive walk.
	years := reYearItem.FindAllStringSubmatch(string(body), -1)
	if len(years) < 8 {
		t.Errorf("year dropdown items: %d", len(years))
	}
}

func TestParseAPIEvents(t *testing.T) {
	body, err := os.ReadFile("testdata/roundrock-events.json")
	if err != nil {
		t.Fatal(err)
	}
	c := New("roundrock", "api", "America/Chicago")
	meetings, err := c.ParseAPIEvents(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(meetings) != 5 {
		t.Fatalf("got %d meetings, want 5", len(meetings))
	}
	m := meetings[0]
	if m.ID != "leg-3422" || m.Board != "City Council" {
		t.Errorf("row 0: %+v", m)
	}
	want := time.Date(2026, 7, 23, 18, 0, 0, 0, c.loc)
	if !m.Start.Equal(want) {
		t.Errorf("start = %v, want %v", m.Start, want)
	}
	if m.AgendaPDF == "" {
		t.Error("agenda pdf missing")
	}
}
