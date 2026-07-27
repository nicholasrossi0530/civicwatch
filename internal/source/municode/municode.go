// Package municode implements the source.Source adapter for Municode
// Meetings portals (meetings.municode.com), the vendor Manor, TX uses.
//
// The portal's public PublishPage is fully server rendered, so ingestion is
// plain HTTP GETs plus HTML parsing. No authentication, no JS execution.
// Verified against the live Manor portal on 2026-07-26.
package municode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

const userAgent = "civicwatch/0.1 (personal civic monitoring; +https://github.com/nicholasrossi0530/civicwatch)"

// Client scrapes one city's Municode Meetings portal.
type Client struct {
	BaseURL string // https://meetings.municode.com
	CID     string // client id, e.g. MANORTX
	AllPPID string // ppid of the "All Meetings" publish page
	HTTP    *http.Client
	// Delay between requests, to stay polite on bulk pulls.
	Delay time.Duration

	loc *time.Location
}

// New builds a client for one city's portal. tz is the city's IANA
// timezone (meeting times on the portal are local).
func New(cid, allPPID, tz string) *Client {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return &Client{
		BaseURL: "https://meetings.municode.com",
		CID:     cid,
		AllPPID: allPPID,
		HTTP:    &http.Client{Timeout: 5 * time.Minute}, // packet PDFs run past 15 MB
		Delay:   300 * time.Millisecond,
		loc:     loc,
	}
}

func (c *Client) Name() string { return "municode:" + c.CID }

func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	if c.Delay > 0 {
		select {
		case <-time.After(c.Delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	// Only HTML pages flow through here (PDFs stream to disk via
	// FetchPDFToFile), so the cap is generous. Exceeding it is an error,
	// never a silent truncation.
	const maxBody = 20 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("GET %s: body exceeds %d MB cap", url, maxBody>>20)
	}
	return body, nil
}

func (c *Client) listURL(ppid string, page int) string {
	return fmt.Sprintf("%s/PublishPage/index?cid=%s&ppid=%s&p=%d", c.BaseURL, c.CID, ppid, page)
}

// Boards parses the board navigation from the all-meetings page.
func (c *Client) Boards(ctx context.Context) ([]source.Board, error) {
	body, err := c.get(ctx, c.listURL(c.AllPPID, 1))
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	var boards []source.Board
	seen := map[string]bool{}
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "a" {
			return
		}
		href := attr(n, "href")
		m := rePPID.FindStringSubmatch(href)
		if m == nil {
			return
		}
		name := collapse(text(n))
		// Skip pager links (page numbers and arrows) and empty labels.
		if name == "" || rePagerLabel.MatchString(name) {
			return
		}
		if seen[m[1]] {
			return
		}
		seen[m[1]] = true
		boards = append(boards, source.Board{Name: name, Ref: m[1]})
	})
	// Put the all-meetings view first. Some portals (Prosper) publish a
	// single page with no board navigation at all, so the configured
	// all-meetings view must always be present even when nothing parsed.
	for i, b := range boards {
		if b.Ref == c.AllPPID && i != 0 {
			boards[0], boards[i] = boards[i], boards[0]
		}
	}
	if len(boards) == 0 || boards[0].Ref != c.AllPPID {
		boards = append([]source.Board{{Name: "All Meetings", Ref: c.AllPPID}}, boards...)
	}
	return boards, nil
}

var (
	rePPID       = regexp.MustCompile(`[?&]ppid=([0-9a-f-]{36})`)
	rePage       = regexp.MustCompile(`[?&]p=(\d+)`)
	rePagerLabel = regexp.MustCompile(`^(\d+|<<?|>>?)$`)
	reMeetingID  = regexp.MustCompile(`[?&]me=([0-9a-f]{32})`)
	rePDFDocID   = regexp.MustCompile(`MEET-(?:Agenda|Packet)-([0-9a-f]{32})\.pdf`)
	rePostedDate = regexp.MustCompile(`posted on the following date and time:\s*\D*?((?:January|February|March|April|May|June|July|August|September|October|November|December)\s+\d{1,2},\s+\d{4})`)
)

// Meetings returns one page of a board's list, and whether more pages exist.
func (c *Client) Meetings(ctx context.Context, board source.Board, page int) ([]source.Meeting, bool, error) {
	body, err := c.get(ctx, c.listURL(board.Ref, page))
	if err != nil {
		return nil, false, err
	}
	meetings, maxPage, err := c.parseList(string(body), board)
	if err != nil {
		return nil, false, err
	}
	return meetings, page < maxPage, nil
}

func (c *Client) parseList(body string, board source.Board) ([]source.Meeting, int, error) {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	var meetings []source.Meeting
	maxPage := 1
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		if n.Data == "a" {
			href := attr(n, "href")
			if m := rePPID.FindStringSubmatch(href); m != nil && m[1] == board.Ref {
				if pm := rePage.FindStringSubmatch(href); pm != nil {
					if p, err := strconv.Atoi(pm[1]); err == nil && p > maxPage {
						maxPage = p
					}
				}
			}
			return
		}
		if n.Data != "tr" {
			return
		}
		m, ok := c.parseRow(n, board)
		if ok {
			meetings = append(meetings, m)
		}
	})
	return meetings, maxPage, nil
}

func (c *Client) parseRow(tr *html.Node, board source.Board) (source.Meeting, bool) {
	m := source.Meeting{Board: board.Name}
	var dateStr, timeStr string
	for td := tr.FirstChild; td != nil; td = td.NextSibling {
		if td.Type != html.ElementNode || td.Data != "td" {
			continue
		}
		classes := strings.Fields(attr(td, "class"))
		link := firstHref(td)
		switch {
		case hasToken(classes, "meeting"):
			m.Title = collapse(text(td))
		case hasToken(classes, "venue"):
			m.Location = collapse(text(td))
		case hasToken(classes, "date"):
			dateStr = collapse(text(td))
		case hasToken(classes, "time"):
			timeStr = collapse(text(td))
		case hasToken(classes, "adahtmlagenda"):
			m.AgendaHTML = link
		case hasToken(classes, "adahtmlpacket"):
			m.PacketHTML = link
		case hasToken(classes, "agenda"):
			m.AgendaPDF = link
		case hasToken(classes, "packet"):
			m.PacketPDF = link
		case hasToken(classes, "minutes"):
			m.MinutesPDF = link
		case hasToken(classes, "multimedia"):
			m.VideoURL = link
		}
	}
	if m.Title == "" || dateStr == "" {
		return m, false
	}
	start, err := time.ParseInLocation("1/2/2006 3:04 PM", dateStr+" "+timeStr, c.loc)
	if err != nil {
		// Some rows omit the time; keep the date alone rather than drop the row.
		start, err = time.ParseInLocation("1/2/2006", dateStr, c.loc)
		if err != nil {
			return m, false
		}
	}
	m.Start = start
	m.ID = meetingID(m)
	return m, true
}

// meetingID prefers the portal's 32-hex meeting id, present in the agenda and
// packet URLs. Rows with no documents yet get a stable hash of their identity.
func meetingID(m source.Meeting) string {
	for _, u := range []string{m.AgendaHTML, m.PacketHTML} {
		if s := reMeetingID.FindStringSubmatch(u); s != nil {
			return s[1]
		}
	}
	for _, u := range []string{m.AgendaPDF, m.PacketPDF} {
		if s := rePDFDocID.FindStringSubmatch(u); s != nil {
			return s[1]
		}
	}
	h := sha256.Sum256([]byte(m.Title + "|" + m.Start.Format(time.RFC3339)))
	return "x" + hex.EncodeToString(h[:15])
}

// Agenda fetches the meeting's adaHtmlDocument and parses its sections and
// items. It also fills in m.Location and m.AgendaPosted when the document
// states them.
func (c *Client) Agenda(ctx context.Context, m *source.Meeting) ([]source.Item, error) {
	if m.AgendaHTML == "" {
		return nil, nil
	}
	body, err := c.get(ctx, m.AgendaHTML)
	if err != nil {
		return nil, err
	}
	return c.parseAgenda(string(body), m)
}

func (c *Client) parseAgenda(body string, m *source.Meeting) ([]source.Item, error) {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	var items []source.Item
	pos := 0
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		if n.Data == "span" && strings.Contains(attr(n, "class"), "h1-line-three") {
			if loc := collapse(text(n)); loc != "" {
				m.Location = loc
			}
			return
		}
		if n.Data != "section" || !strings.Contains(attr(n, "class"), "agenda-section") {
			return
		}
		sectionTitle := ""
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type != html.ElementNode {
				continue
			}
			switch {
			case ch.Data == "h2":
				full := collapse(text(ch))
				if full == "" {
					continue
				}
				sectionTitle = full
				items = append(items, source.Item{
					Position: pos, Kind: "section", Section: full, Text: full,
				})
				pos++
			case ch.Data == "ul" || ch.Data == "ol":
				for li := ch.FirstChild; li != nil; li = li.NextSibling {
					if li.Type != html.ElementNode || li.Data != "li" {
						continue
					}
					label := ""
					walk(li, func(x *html.Node) {
						if x.Type == html.ElementNode && x.Data == "num" && label == "" {
							label = strings.TrimSuffix(collapse(text(x)), ".")
						}
					})
					full := collapse(text(li))
					if label != "" {
						full = strings.TrimSpace(strings.TrimPrefix(full, label+"."))
					}
					if full == "" {
						continue
					}
					items = append(items, source.Item{
						Position: pos, Kind: "item", Section: sectionTitle, Label: label, Text: full,
					})
					pos++
				}
			}
		}
	})
	// The posting certification carries the official posting date.
	var all strings.Builder
	for _, it := range items {
		all.WriteString(it.Text)
		all.WriteString("\n")
	}
	if pm := rePostedDate.FindStringSubmatch(all.String()); pm != nil {
		if t, err := time.ParseInLocation("January 2, 2006", pm[1], c.loc); err == nil {
			m.AgendaPosted = t
		}
	}
	return items, nil
}

// DocumentLastModified issues a HEAD request for a document and returns its
// Last-Modified time. Used as the lead-time fallback when an agenda has no
// parseable posting certification.
func (c *Client) DocumentLastModified(ctx context.Context, docURL string) (time.Time, error) {
	u := unwrapDoc(docURL)
	if u == "" {
		return time.Time{}, fmt.Errorf("no document URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return time.Time{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()
	lm := resp.Header.Get("Last-Modified")
	if resp.StatusCode != http.StatusOK || lm == "" {
		return time.Time{}, fmt.Errorf("HEAD %s: %s, Last-Modified %q", u, resp.Status, lm)
	}
	return http.ParseTime(lm)
}

// FetchDocumentToFile streams a document PDF (minutes, agenda, packet) to
// path. Packets run past 500 MB, so bodies never go through memory.
func (c *Client) FetchDocumentToFile(ctx context.Context, url, path string) error {
	if c.Delay > 0 {
		select {
		case <-time.After(c.Delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, unwrapDoc(url), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

// unwrapDoc extracts the blob URL from the portal's /d/f?u=<blob>&n=<name>
// download redirector. The n= display name contains literal spaces that make
// the redirector URL invalid for direct requests; the blob URL is clean.
func unwrapDoc(u string) string {
	if i := strings.Index(u, "?u="); i >= 0 {
		u = u[i+3:]
		if j := strings.Index(u, "&n="); j >= 0 {
			u = u[:j]
		}
	}
	return u
}

// HTML helpers.

func walk(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		walk(ch, fn)
	}
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func hasToken(classes []string, token string) bool {
	for _, c := range classes {
		if c == token {
			return true
		}
	}
	return false
}

func firstHref(n *html.Node) string {
	href := ""
	walk(n, func(x *html.Node) {
		if href == "" && x.Type == html.ElementNode && x.Data == "a" {
			href = attr(x, "href")
		}
	})
	return href
}

func text(n *html.Node) string {
	var b strings.Builder
	walk(n, func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
			b.WriteString(" ")
		}
	})
	return b.String()
}

func collapse(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\u00a0", " ")), " ")
}
