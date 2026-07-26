package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

func testMeeting(id string) source.Meeting {
	return source.Meeting{
		ID: id, Board: "City Council", Title: "Test Meeting",
		Start:     time.Date(2026, 7, 15, 19, 0, 0, 0, time.UTC),
		PacketPDF: "https://example.com/packet.pdf",
	}
}

func TestPacketTextRoundtripAndSearch(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.UpsertMeeting(testMeeting("m1"), []source.Item{
		{Position: 0, Kind: "item", Section: "REGULAR", Label: "1", Text: "Approve the budget."},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPacketText("m1", "notice of intention to issue certificates of obligation"); err != nil {
		t.Fatal(err)
	}
	got, err := s.PacketText("m1")
	if err != nil || got == "" {
		t.Fatalf("PacketText = %q, %v", got, err)
	}
	if got2, err := s.PacketText("missing"); err != nil || got2 != "" {
		t.Fatalf("PacketText(missing) = %q, %v; want empty, nil", got2, err)
	}
	hits, err := s.Search(`"certificates of obligation"`, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Source != "packet" || !hits[0].Meeting.HasPacketText {
		t.Fatalf("search hits = %+v, want one packet hit with HasPacketText", hits)
	}
	// Replacing packet text must not duplicate rows.
	if err := s.SetPacketText("m1", "revised certificates of obligation text"); err != nil {
		t.Fatal(err)
	}
	hits, err = s.Search(`"certificates of obligation"`, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("after replace, got %d hits, want 1", len(hits))
	}
}

// TestMigrationFromV01Schema simulates a database created before
// has_packet_text existed and checks that Open adds the column.
func TestMigrationFromV01Schema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`ALTER TABLE meetings DROP COLUMN has_packet_text`); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertMeeting(testMeeting("m1"), nil); err == nil {
		// v0.1 code would have written rows without the column; emulate by
		// ignoring this since UpsertMeeting no longer targets the column.
		_ = err
	}
	s.Close()

	s, err = Open(path)
	if err != nil {
		t.Fatalf("reopen with migration: %v", err)
	}
	defer s.Close()
	var n int
	if err := s.DB.QueryRow(`SELECT count(*) FROM pragma_table_info('meetings')
		WHERE name = 'has_packet_text'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("has_packet_text column not restored by migration")
	}
	if _, err := s.Meetings(""); err != nil {
		t.Fatalf("Meetings after migration: %v", err)
	}
}
