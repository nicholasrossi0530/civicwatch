// Package store persists meetings, agenda text, minutes text, and sent
// alerts in a single SQLite database with FTS5 full-text indexes.
package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

type Store struct {
	DB *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS meetings (
	id            TEXT PRIMARY KEY,
	board         TEXT NOT NULL,
	title         TEXT NOT NULL,
	start         TEXT NOT NULL,
	location      TEXT NOT NULL DEFAULT '',
	agenda_pdf    TEXT NOT NULL DEFAULT '',
	agenda_html   TEXT NOT NULL DEFAULT '',
	packet_pdf    TEXT NOT NULL DEFAULT '',
	packet_html   TEXT NOT NULL DEFAULT '',
	minutes_pdf   TEXT NOT NULL DEFAULT '',
	video_url     TEXT NOT NULL DEFAULT '',
	agenda_posted TEXT NOT NULL DEFAULT '',
	has_minutes_text INTEGER NOT NULL DEFAULT 0,
	ingested_at   TEXT NOT NULL
);
CREATE VIRTUAL TABLE IF NOT EXISTS items_fts USING fts5(
	meeting_id UNINDEXED, position UNINDEXED, kind UNINDEXED,
	section, label UNINDEXED, text
);
CREATE VIRTUAL TABLE IF NOT EXISTS minutes_fts USING fts5(
	meeting_id UNINDEXED, text
);
CREATE VIRTUAL TABLE IF NOT EXISTS packets_fts USING fts5(
	meeting_id UNINDEXED, text
);
CREATE TABLE IF NOT EXISTS entities (
	id         INTEGER PRIMARY KEY,
	meeting_id TEXT NOT NULL,
	source     TEXT NOT NULL,
	kind       TEXT NOT NULL,
	value      TEXT NOT NULL,
	norm       TEXT NOT NULL,
	amount     REAL,
	UNIQUE(meeting_id, source, kind, norm)
);
CREATE INDEX IF NOT EXISTS entities_kind_norm ON entities(kind, norm);
CREATE TABLE IF NOT EXISTS threads (
	id          INTEGER PRIMARY KEY,
	key         TEXT NOT NULL UNIQUE,
	sample      TEXT NOT NULL,
	meetings    INTEGER NOT NULL,
	first_start TEXT NOT NULL,
	last_start  TEXT NOT NULL,
	span_days   INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS thread_meetings (
	thread_id  INTEGER NOT NULL,
	meeting_id TEXT NOT NULL,
	UNIQUE(thread_id, meeting_id)
);
CREATE TABLE IF NOT EXISTS decisions (
	id                INTEGER PRIMARY KEY,
	meeting_id        TEXT NOT NULL,
	source_meeting_id TEXT NOT NULL,
	agenda_ref        TEXT NOT NULL,
	item_position     INTEGER,
	thread_key        TEXT NOT NULL DEFAULT '',
	disposition       TEXT NOT NULL,
	vote_for          INTEGER,
	vote_against      INTEGER,
	mover             TEXT NOT NULL DEFAULT '',
	seconder          TEXT NOT NULL DEFAULT '',
	source_span       TEXT NOT NULL,
	UNIQUE(meeting_id, agenda_ref, disposition)
);
CREATE INDEX IF NOT EXISTS decisions_thread_key ON decisions(thread_key);
CREATE TABLE IF NOT EXISTS geo (
	id          INTEGER PRIMARY KEY,
	norm        TEXT NOT NULL UNIQUE,
	query       TEXT NOT NULL,
	status      TEXT NOT NULL,
	matched     TEXT NOT NULL DEFAULT '',
	lat         REAL NOT NULL DEFAULT 0,
	lon         REAL NOT NULL DEFAULT 0,
	exact       INTEGER NOT NULL DEFAULT 0,
	resolved_at TEXT NOT NULL
);
CREATE VIRTUAL TABLE IF NOT EXISTS geo_rtree USING rtree(id, min_lat, max_lat, min_lon, max_lon);
CREATE TABLE IF NOT EXISTS agenda_posted_blob (
	meeting_id    TEXT PRIMARY KEY,
	last_modified TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS alerts (
	id         INTEGER PRIMARY KEY,
	meeting_id TEXT NOT NULL,
	keyword    TEXT NOT NULL,
	channel    TEXT NOT NULL,
	sent_at    TEXT NOT NULL,
	UNIQUE(meeting_id, keyword, channel)
);
`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	// Additive column migrations for databases created by older versions.
	migrations := []struct{ table, column, ddl string }{
		{"meetings", "has_packet_text", `ALTER TABLE meetings ADD COLUMN has_packet_text INTEGER NOT NULL DEFAULT 0`},
		{"entities", "context_tag", `ALTER TABLE entities ADD COLUMN context_tag TEXT NOT NULL DEFAULT ''`},
	}
	for _, mig := range migrations {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`,
			mig.table, mig.column).Scan(&n); err != nil {
			db.Close()
			return nil, err
		}
		if n == 0 {
			if _, err := db.Exec(mig.ddl); err != nil {
				db.Close()
				return nil, fmt.Errorf("migrate %s.%s: %w", mig.table, mig.column, err)
			}
		}
	}
	return &Store{DB: db}, nil
}

func (s *Store) Close() error { return s.DB.Close() }

// UpsertMeeting writes the meeting row and replaces its agenda items.
// Items may be nil when only the listing row is known.
func (s *Store) UpsertMeeting(m source.Meeting, items []source.Item) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	posted := ""
	if !m.AgendaPosted.IsZero() {
		posted = m.AgendaPosted.Format(time.RFC3339)
	}
	_, err = tx.Exec(`
		INSERT INTO meetings (id, board, title, start, location, agenda_pdf, agenda_html,
			packet_pdf, packet_html, minutes_pdf, video_url, agenda_posted, ingested_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			board = CASE WHEN excluded.board != '' THEN excluded.board ELSE meetings.board END,
			title = excluded.title,
			start = excluded.start,
			location = CASE WHEN excluded.location != '' THEN excluded.location ELSE meetings.location END,
			agenda_pdf = CASE WHEN excluded.agenda_pdf != '' THEN excluded.agenda_pdf ELSE meetings.agenda_pdf END,
			agenda_html = CASE WHEN excluded.agenda_html != '' THEN excluded.agenda_html ELSE meetings.agenda_html END,
			packet_pdf = CASE WHEN excluded.packet_pdf != '' THEN excluded.packet_pdf ELSE meetings.packet_pdf END,
			packet_html = CASE WHEN excluded.packet_html != '' THEN excluded.packet_html ELSE meetings.packet_html END,
			minutes_pdf = CASE WHEN excluded.minutes_pdf != '' THEN excluded.minutes_pdf ELSE meetings.minutes_pdf END,
			video_url = CASE WHEN excluded.video_url != '' THEN excluded.video_url ELSE meetings.video_url END,
			agenda_posted = CASE WHEN excluded.agenda_posted != '' THEN excluded.agenda_posted ELSE meetings.agenda_posted END,
			ingested_at = excluded.ingested_at`,
		m.ID, m.Board, m.Title, m.Start.Format(time.RFC3339), m.Location,
		m.AgendaPDF, m.AgendaHTML, m.PacketPDF, m.PacketHTML, m.MinutesPDF,
		m.VideoURL, posted, time.Now().Format(time.RFC3339))
	if err != nil {
		return err
	}
	if items != nil {
		if _, err := tx.Exec(`DELETE FROM items_fts WHERE meeting_id = ?`, m.ID); err != nil {
			return err
		}
		for _, it := range items {
			if _, err := tx.Exec(`INSERT INTO items_fts (meeting_id, position, kind, section, label, text)
				VALUES (?, ?, ?, ?, ?, ?)`,
				m.ID, it.Position, it.Kind, it.Section, it.Label, it.Text); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// HasAgendaItems reports whether agenda text is already stored for a meeting.
func (s *Store) HasAgendaItems(meetingID string) (bool, error) {
	var n int
	err := s.DB.QueryRow(`SELECT count(*) FROM items_fts WHERE meeting_id = ?`, meetingID).Scan(&n)
	return n > 0, err
}

// SetMinutesText replaces the stored minutes text for a meeting.
func (s *Store) SetMinutesText(meetingID, text string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM minutes_fts WHERE meeting_id = ?`, meetingID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO minutes_fts (meeting_id, text) VALUES (?, ?)`, meetingID, text); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE meetings SET has_minutes_text = 1 WHERE id = ?`, meetingID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetPacketText replaces the stored packet text for a meeting.
func (s *Store) SetPacketText(meetingID, text string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM packets_fts WHERE meeting_id = ?`, meetingID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO packets_fts (meeting_id, text) VALUES (?, ?)`, meetingID, text); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE meetings SET has_packet_text = 1 WHERE id = ?`, meetingID); err != nil {
		return err
	}
	return tx.Commit()
}

// MinutesText returns the stored minutes text for a meeting, or "" when none.
func (s *Store) MinutesText(meetingID string) (string, error) {
	var text string
	err := s.DB.QueryRow(`SELECT text FROM minutes_fts WHERE meeting_id = ?`, meetingID).Scan(&text)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return text, err
}

// PacketText returns the stored packet text for a meeting, or "" when none.
func (s *Store) PacketText(meetingID string) (string, error) {
	var text string
	err := s.DB.QueryRow(`SELECT text FROM packets_fts WHERE meeting_id = ?`, meetingID).Scan(&text)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return text, err
}

// Meeting is a stored meeting row.
type Meeting struct {
	ID             string
	Board          string
	Title          string
	Start          time.Time
	Location       string
	AgendaPDF      string
	AgendaHTML     string
	PacketPDF      string
	PacketHTML     string
	MinutesPDF     string
	VideoURL       string
	AgendaPosted   time.Time
	HasMinutesText bool
	HasPacketText  bool
}

func scanMeeting(rows *sql.Rows) (Meeting, error) {
	var m Meeting
	var start, posted string
	err := rows.Scan(&m.ID, &m.Board, &m.Title, &start, &m.Location, &m.AgendaPDF,
		&m.AgendaHTML, &m.PacketPDF, &m.PacketHTML, &m.MinutesPDF, &m.VideoURL,
		&posted, &m.HasMinutesText, &m.HasPacketText)
	if err != nil {
		return m, err
	}
	m.Start, _ = time.Parse(time.RFC3339, start)
	if posted != "" {
		m.AgendaPosted, _ = time.Parse(time.RFC3339, posted)
	}
	return m, nil
}

const meetingCols = `id, board, title, start, location, agenda_pdf, agenda_html, packet_pdf, packet_html, minutes_pdf, video_url, agenda_posted, has_minutes_text, has_packet_text`

// Meetings returns stored meetings matching the given WHERE clause.
func (s *Store) Meetings(where string, args ...any) ([]Meeting, error) {
	q := `SELECT ` + meetingCols + ` FROM meetings`
	if where != "" {
		q += ` WHERE ` + where
	}
	q += ` ORDER BY start DESC`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Meeting
	for rows.Next() {
		m, err := scanMeeting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ItemText is stored agenda text for one meeting.
type ItemText struct {
	Position int
	Kind     string
	Section  string
	Label    string
	Text     string
}

// Items returns the stored agenda text of a meeting in document order.
func (s *Store) Items(meetingID string) ([]ItemText, error) {
	rows, err := s.DB.Query(`SELECT CAST(position AS INTEGER), kind, section, label, text FROM items_fts
		WHERE meeting_id = ? ORDER BY CAST(position AS INTEGER)`, meetingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ItemText
	for rows.Next() {
		var it ItemText
		if err := rows.Scan(&it.Position, &it.Kind, &it.Section, &it.Label, &it.Text); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SearchHit is one full-text match.
type SearchHit struct {
	Meeting Meeting
	Source  string // agenda, minutes, or packet
	Snippet string
}

// Search runs an FTS5 query over agenda items, minutes, and packets.
func (s *Store) Search(query string, limit int) ([]SearchHit, error) {
	q := `
		SELECT m.` + strings.ReplaceAll(meetingCols, ", ", ", m.") + `, hits.src, hits.snip
		FROM (
			SELECT meeting_id, 'agenda' AS src,
				snippet(items_fts, 5, '>>', '<<', ' ... ', 20) AS snip,
				rank AS r
			FROM items_fts WHERE items_fts MATCH ?1
			UNION ALL
			SELECT meeting_id, 'minutes' AS src,
				snippet(minutes_fts, 1, '>>', '<<', ' ... ', 20) AS snip,
				rank AS r
			FROM minutes_fts WHERE minutes_fts MATCH ?1
			UNION ALL
			SELECT meeting_id, 'packet' AS src,
				snippet(packets_fts, 1, '>>', '<<', ' ... ', 20) AS snip,
				rank AS r
			FROM packets_fts WHERE packets_fts MATCH ?1
		) hits
		JOIN meetings m ON m.id = hits.meeting_id
		ORDER BY hits.r LIMIT ?2`
	rows, err := s.DB.Query(q, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SearchHit
	for rows.Next() {
		var h SearchHit
		var start, posted string
		err := rows.Scan(&h.Meeting.ID, &h.Meeting.Board, &h.Meeting.Title, &start,
			&h.Meeting.Location, &h.Meeting.AgendaPDF, &h.Meeting.AgendaHTML,
			&h.Meeting.PacketPDF, &h.Meeting.PacketHTML, &h.Meeting.MinutesPDF,
			&h.Meeting.VideoURL, &posted, &h.Meeting.HasMinutesText,
			&h.Meeting.HasPacketText, &h.Source, &h.Snippet)
		if err != nil {
			return nil, err
		}
		h.Meeting.Start, _ = time.Parse(time.RFC3339, start)
		if posted != "" {
			h.Meeting.AgendaPosted, _ = time.Parse(time.RFC3339, posted)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// EntityRow is one extracted entity to persist.
type EntityRow struct {
	Kind   string
	Value  string
	Norm   string
	Amount float64
	Tag    string
}

// ReplaceEntities swaps a meeting's entities for one source (agenda or
// packet). Idempotent, so extraction reruns cleanly.
func (s *Store) ReplaceEntities(meetingID, source string, rows []EntityRow) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM entities WHERE meeting_id = ? AND source = ?`, meetingID, source); err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO entities (meeting_id, source, kind, value, norm, amount, context_tag)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, meetingID, source, r.Kind, r.Value, r.Norm, r.Amount, r.Tag); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DecisionRow is one resolved decision to persist.
type DecisionRow struct {
	MeetingID    string
	AgendaRef    string
	ItemPosition int // -1 when unmatched
	ThreadKey    string
	Disposition  string
	VoteFor      int // -1 when not stated
	VoteAgainst  int
	Mover        string
	Seconder     string
	SourceSpan   string
}

// ReplaceDecisions swaps all decisions recorded by one source meeting's
// packet. INSERT OR IGNORE tolerates the same minutes being reproduced in
// two packets.
func (s *Store) ReplaceDecisions(sourceMeetingID string, rows []DecisionRow) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM decisions WHERE source_meeting_id = ?`, sourceMeetingID); err != nil {
		return err
	}
	for _, r := range rows {
		pos := any(r.ItemPosition)
		if r.ItemPosition < 0 {
			pos = nil
		}
		vf, va := any(r.VoteFor), any(r.VoteAgainst)
		if r.VoteFor < 0 {
			vf, va = nil, nil
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO decisions
			(meeting_id, source_meeting_id, agenda_ref, item_position, thread_key,
			 disposition, vote_for, vote_against, mover, seconder, source_span)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.MeetingID, sourceMeetingID, r.AgendaRef, pos, r.ThreadKey,
			r.Disposition, vf, va, r.Mover, r.Seconder, r.SourceSpan); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MeetingItemText is one agenda item with its meeting id.
type MeetingItemText struct {
	MeetingID string
	Text      string
}

// AllItemTexts returns every stored agenda item (kind 'item') across all
// meetings.
func (s *Store) AllItemTexts() ([]MeetingItemText, error) {
	rows, err := s.DB.Query(`SELECT meeting_id, text FROM items_fts WHERE kind = 'item'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MeetingItemText
	for rows.Next() {
		var it MeetingItemText
		if err := rows.Scan(&it.MeetingID, &it.Text); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ThreadRow is one recurring-item thread to persist.
type ThreadRow struct {
	Key        string
	Sample     string
	MeetingIDs []string
	FirstStart time.Time
	LastStart  time.Time
}

// ReplaceThreads rebuilds the threads tables from scratch.
func (s *Store) ReplaceThreads(threads []ThreadRow) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM threads`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM thread_meetings`); err != nil {
		return err
	}
	for _, t := range threads {
		span := int(t.LastStart.Sub(t.FirstStart).Hours() / 24)
		res, err := tx.Exec(`INSERT INTO threads (key, sample, meetings, first_start, last_start, span_days)
			VALUES (?, ?, ?, ?, ?, ?)`, t.Key, t.Sample, len(t.MeetingIDs),
			t.FirstStart.Format(time.RFC3339), t.LastStart.Format(time.RFC3339), span)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, mid := range t.MeetingIDs {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO thread_meetings (thread_id, meeting_id) VALUES (?, ?)`, id, mid); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// PendingAddress is an extracted address norm not yet geocoded.
type PendingAddress struct {
	Norm  string
	Value string
}

// GeoPending returns address norms with no geocoding attempt yet. The cache
// is by norm, so an address is never re-geocoded.
func (s *Store) GeoPending() ([]PendingAddress, error) {
	rows, err := s.DB.Query(`SELECT e.norm, max(e.value) FROM entities e
		LEFT JOIN geo g ON g.norm = e.norm
		WHERE e.kind = 'address' AND g.norm IS NULL GROUP BY e.norm`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingAddress
	for rows.Next() {
		var p PendingAddress
		if err := rows.Scan(&p.Norm, &p.Value); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GeoRow is one stored geocoding outcome.
type GeoRow struct {
	Norm    string
	Query   string
	Status  string
	Matched string
	Lat     float64
	Lon     float64
	Exact   bool
}

// SaveGeo stores geocoding outcomes and indexes matches in the R*Tree.
func (s *Store) SaveGeo(rowsIn []GeoRow) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, g := range rowsIn {
		res, err := tx.Exec(`INSERT OR REPLACE INTO geo (norm, query, status, matched, lat, lon, exact, resolved_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			g.Norm, g.Query, g.Status, g.Matched, g.Lat, g.Lon, g.Exact, time.Now().Format(time.RFC3339))
		if err != nil {
			return err
		}
		if g.Status == "match" {
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO geo_rtree (id, min_lat, max_lat, min_lon, max_lon)
				VALUES (?, ?, ?, ?, ?)`, id, g.Lat, g.Lat, g.Lon, g.Lon); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// GeoCandidates returns matched addresses inside a bounding box (the R*Tree
// prefilter); the caller refines with haversine.
func (s *Store) GeoCandidates(minLat, maxLat, minLon, maxLon float64) ([]GeoRow, error) {
	rows, err := s.DB.Query(`SELECT g.norm, g.query, g.status, g.matched, g.lat, g.lon, g.exact
		FROM geo_rtree r JOIN geo g ON g.id = r.id
		WHERE r.min_lat >= ? AND r.max_lat <= ? AND r.min_lon >= ? AND r.max_lon <= ?`,
		minLat, maxLat, minLon, maxLon)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GeoRow
	for rows.Next() {
		var g GeoRow
		if err := rows.Scan(&g.Norm, &g.Query, &g.Status, &g.Matched, &g.Lat, &g.Lon, &g.Exact); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GeoMatchedAll returns every matched address, for the GeoJSON export.
func (s *Store) GeoMatchedAll() ([]GeoRow, error) {
	rows, err := s.DB.Query(`SELECT norm, query, status, matched, lat, lon, exact FROM geo WHERE status = 'match'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GeoRow
	for rows.Next() {
		var g GeoRow
		if err := rows.Scan(&g.Norm, &g.Query, &g.Status, &g.Matched, &g.Lat, &g.Lon, &g.Exact); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// AlertedKeywords returns the lowercased keywords already alerted on for a
// meeting over the given channel.
func (s *Store) AlertedKeywords(meetingID, channel string) (map[string]bool, error) {
	rows, err := s.DB.Query(`SELECT keyword FROM alerts WHERE meeting_id = ? AND channel = ?`,
		meetingID, channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var kw string
		if err := rows.Scan(&kw); err != nil {
			return nil, err
		}
		out[strings.ToLower(kw)] = true
	}
	return out, rows.Err()
}

// AlertSent records that an alert went out; it returns false when an alert
// for this meeting, keyword, and channel was already recorded.
func (s *Store) AlertSent(meetingID, keyword, channel string) (bool, error) {
	res, err := s.DB.Exec(`INSERT OR IGNORE INTO alerts (meeting_id, keyword, channel, sent_at)
		VALUES (?, ?, ?, ?)`, meetingID, keyword, channel, time.Now().Format(time.RFC3339))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
