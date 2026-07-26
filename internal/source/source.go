// Package source defines the meeting-portal adapter interface.
//
// Municode Meetings (Manor's vendor) is the only implementation in v0.1.
// Legistar, Granicus, CivicClerk, and PrimeGov would be added later as new
// implementations of Source, nothing outside this package should know which
// vendor a city uses.
package source

import (
	"context"
	"time"
)

// Board is one body that holds meetings (a council, commission, or committee).
// Ref is the adapter-specific identifier for the board's meeting list.
type Board struct {
	Name string
	Ref  string
}

// Meeting is one meeting as listed on a portal. Document URLs are empty when
// the portal has not published that document.
type Meeting struct {
	ID         string
	Board      string
	Title      string
	Start      time.Time
	Location   string
	AgendaPDF  string
	AgendaHTML string
	PacketPDF  string
	PacketHTML string
	MinutesPDF string
	VideoURL   string
	// AgendaPosted is when the agenda was posted, when the adapter can
	// determine it (from the agenda's posting certification, for example).
	// Zero when unknown.
	AgendaPosted time.Time
}

// Item is one unit of agenda text: either a section heading (kind "section")
// or a lettered item within a section (kind "item").
type Item struct {
	Position int
	Kind     string
	Section  string
	Label    string
	Text     string
}

// Source is a meeting-portal adapter.
type Source interface {
	Name() string
	// Boards returns the portal's boards. The first entry is the
	// all-meetings view when the portal has one.
	Boards(ctx context.Context) ([]Board, error)
	// Meetings returns one page of a board's meeting list, newest first,
	// and whether more pages exist.
	Meetings(ctx context.Context, board Board, page int) ([]Meeting, bool, error)
	// Agenda fetches and parses the structured agenda for one meeting.
	// It may fill in m.Location and m.AgendaPosted from the document.
	Agenda(ctx context.Context, m *Meeting) ([]Item, error)
}
