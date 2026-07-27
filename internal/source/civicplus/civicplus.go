// Package civicplus implements the source.Source adapter for CivicPlus
// AgendaCenter portals (<city site>/AgendaCenter), the second vendor after
// Municode Meetings.
//
// The portal is server rendered. The main page carries every category
// (board) with its year navigation; per-year archives come from
// /AgendaCenter/UpdateCategoryList?catID=N&year=Y. Listing rows carry the
// meeting date, the agenda posting timestamp (lead time for free), agenda
// PDF and HTML links, and minutes links when published. Verified against
// the live Elgin, TX portal on 2026-07-27.
package civicplus

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/nicholasrossi0530/civicwatch/internal/extract"
	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

const userAgent = "civicwatch/0.3 (civic meeting monitoring; +https://github.com/nicholasrossi0530/civicwatch)"

type Client struct {
	BaseURL string // e.g. https://www.elgintx.com
	HTTP    *http.Client
	Delay   time.Duration

	loc   *time.Location
	years map[string][]int // category id -> years, filled by Boards
}

func New(baseURL, tz string) *Client {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP:    &http.Client{Timeout: 5 * time.Minute},
		Delay:   300 * time.Millisecond,
		loc:     loc,
		years:   map[string][]int{},
	}
}

func (c *Client) Name() string { return "civicplus:" + c.BaseURL }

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

// "aria-label="City Council 2016" href="javascript:changeYear(2016, 2,'...')""
var reYearNav = regexp.MustCompile(`aria-label="(.+?) (\d{4})"\s+href="javascript:changeYear\((\d{4}),\s*(\d+)`)

// Boards parses categories and their archive years from /AgendaCenter.
func (c *Client) Boards(ctx context.Context) ([]source.Board, error) {
	body, err := c.get(ctx, c.BaseURL+"/AgendaCenter")
	if err != nil {
		return nil, err
	}
	boards, years, err := parseBoards(string(body))
	if err != nil {
		return nil, err
	}
	c.years = years
	return boards, nil
}

func parseBoards(body string) ([]source.Board, map[string][]int, error) {
	years := map[string][]int{}
	names := map[string]string{}
	var order []string
	for _, m := range reYearNav.FindAllStringSubmatch(body, -1) {
		name, catID := strings.TrimSpace(m[1]), m[4]
		y, _ := strconv.Atoi(m[3])
		if _, seen := names[catID]; !seen {
			order = append(order, catID)
			names[catID] = name
		}
		years[catID] = append(years[catID], y)
	}
	if len(order) == 0 {
		return nil, nil, fmt.Errorf("no AgendaCenter categories found; is this an AgendaCenter portal?")
	}
	current := time.Now().Year()
	var boards []source.Board
	for _, catID := range order {
		ys := years[catID]
		// The year nav lists archive years; the current year's rows ship on
		// the main page, so it belongs in the set too.
		ys = append(ys, current)
		seen := map[int]bool{}
		var dedup []int
		for _, y := range ys {
			if !seen[y] {
				seen[y] = true
				dedup = append(dedup, y)
			}
		}
		sort.Sort(sort.Reverse(sort.IntSlice(dedup)))
		years[catID] = dedup
		boards = append(boards, source.Board{Name: names[catID], Ref: catID})
	}
	return boards, years, nil
}

// Meetings returns one archive year of a category per page: page 1 is the
// newest year, and hasMore is true while older years remain.
func (c *Client) Meetings(ctx context.Context, board source.Board, page int) ([]source.Meeting, bool, error) {
	ys, ok := c.years[board.Ref]
	if !ok {
		if _, err := c.Boards(ctx); err != nil {
			return nil, false, err
		}
		ys = c.years[board.Ref]
	}
	if page < 1 || page > len(ys) {
		return nil, false, nil
	}
	year := ys[page-1]
	url := fmt.Sprintf("%s/AgendaCenter/UpdateCategoryList?catID=%s&year=%d", c.BaseURL, board.Ref, year)
	body, err := c.get(ctx, url)
	if err != nil {
		return nil, false, err
	}
	meetings, err := c.parseRows(string(body), board)
	if err != nil {
		return nil, false, err
	}
	return meetings, page < len(ys), nil
}

var (
	reDocID = regexp.MustCompile(`ViewFile/(Agenda|Minutes|Packet)/_(\d{8})-(\d+)`)
	// "Oct 24, 2023 — Posted Oct 20, 2023 11:51 AM" after tag stripping.
	reRowDate = regexp.MustCompile(`([A-Z][a-z]{2,8}) (\d{1,2}), (\d{4})`)
	rePosted  = regexp.MustCompile(`Posted\s+([A-Z][a-z]{2,8}) (\d{1,2}), (\d{4})\s+(\d{1,2}):(\d{2})\s*(AM|PM)`)
)

var monthAbbr = map[string]time.Month{
	"Jan": 1, "Feb": 2, "Mar": 3, "Apr": 4, "May": 5, "Jun": 6,
	"Jul": 7, "Aug": 8, "Sep": 9, "Oct": 10, "Nov": 11, "Dec": 12,
	"January": 1, "February": 2, "March": 3, "April": 4, "June": 6,
	"July": 7, "August": 8, "September": 9, "October": 10, "November": 11, "December": 12,
}

func (c *Client) parseRows(body string, board source.Board) ([]source.Meeting, error) {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	var meetings []source.Meeting
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "tr" || !strings.Contains(attr(n, "class"), "catAgendaRow") {
			return
		}
		m, ok := c.parseRow(n, board)
		if ok {
			meetings = append(meetings, m)
		}
	})
	return meetings, nil
}

func (c *Client) parseRow(tr *html.Node, board source.Board) (source.Meeting, bool) {
	m := source.Meeting{Board: board.Name}
	rowText := collapse(text(tr))

	// Every link in the row, classified by document kind and format.
	walk(tr, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "a" {
			return
		}
		href := attr(n, "href")
		dm := reDocID.FindStringSubmatch(href)
		if dm == nil {
			return
		}
		abs := href
		if strings.HasPrefix(abs, "/") {
			abs = c.BaseURL + abs
		}
		isHTML := strings.Contains(href, "html=true")
		isPacket := strings.Contains(href, "packet=true")
		switch dm[1] {
		case "Agenda":
			if m.ID == "" {
				m.ID = dm[2] + "-" + dm[3]
			}
			// The agenda packet is the agenda URL with packet=true.
			if isPacket {
				if m.PacketPDF == "" {
					m.PacketPDF = abs
				}
				return
			}
			if isHTML {
				m.AgendaHTML = abs
			} else if m.AgendaPDF == "" {
				m.AgendaPDF = abs
			}
			if m.Title == "" {
				if t := collapse(text(n)); t != "" && !strings.EqualFold(t, "download") {
					m.Title = t
				}
			}
		case "Minutes":
			if !isHTML && m.MinutesPDF == "" {
				m.MinutesPDF = abs
			}
		case "Packet":
			if !isHTML && m.PacketPDF == "" {
				m.PacketPDF = abs
			}
		}
	})
	if m.ID == "" {
		return m, false
	}
	// The document id encodes MMDDYYYY; the row text confirms it.
	if t, err := time.ParseInLocation("01022006", m.ID[:8], c.loc); err == nil {
		m.Start = t
	} else if dm := reRowDate.FindStringSubmatch(rowText); dm != nil {
		day, _ := strconv.Atoi(dm[2])
		year, _ := strconv.Atoi(dm[3])
		m.Start = time.Date(year, monthAbbr[dm[1]], day, 0, 0, 0, 0, c.loc)
	} else {
		return m, false
	}
	if pm := rePosted.FindStringSubmatch(rowText); pm != nil {
		day, _ := strconv.Atoi(pm[2])
		year, _ := strconv.Atoi(pm[3])
		hour, _ := strconv.Atoi(pm[4])
		minute, _ := strconv.Atoi(pm[5])
		if pm[6] == "PM" && hour != 12 {
			hour += 12
		}
		if pm[6] == "AM" && hour == 12 {
			hour = 0
		}
		m.AgendaPosted = time.Date(year, monthAbbr[pm[1]], day, hour, minute, 0, 0, c.loc)
	}
	if m.Title == "" {
		m.Title = board.Name + " Meeting"
	}
	return m, true
}

// Agenda fetches the HTML rendering of the agenda and parses items from its
// text. AgendaCenter's html=true view is a rendered document, not a
// structured one, so the shared plain-text agenda parser applies.
func (c *Client) Agenda(ctx context.Context, m *source.Meeting) ([]source.Item, error) {
	if m.AgendaHTML == "" {
		return nil, nil
	}
	body, err := c.get(ctx, m.AgendaHTML)
	if err != nil {
		return nil, err
	}
	return parseAgendaHTML(string(body))
}

func parseAgendaHTML(body string) ([]source.Item, error) {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	walk(doc, func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteString("\n")
		}
	})
	return extract.AgendaItems(b.String()), nil
}

// FetchDocumentToFile streams a document to path.
func (c *Client) FetchDocumentToFile(ctx context.Context, url, path string) error {
	if c.Delay > 0 {
		select {
		case <-time.After(c.Delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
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

// DocumentLastModified returns a document's Last-Modified header.
func (c *Client) DocumentLastModified(ctx context.Context, docURL string) (time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, docURL, nil)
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
		return time.Time{}, fmt.Errorf("HEAD %s: %s, Last-Modified %q", docURL, resp.Status, lm)
	}
	return http.ParseTime(lm)
}

// HTML helpers (same shapes as the municode adapter's).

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
	return strings.Join(strings.Fields(strings.ReplaceAll(s, " ", " ")), " ")
}
