// Package legistar implements source.Source for Granicus Legistar
// jurisdictions (<client>.legistar.com), the third vendor after Municode
// and CivicPlus.
//
// Two modes, chosen per city in config:
//
//   - "api": the Legistar web API (webapi.legistar.com/v1/<client>), public
//     JSON, no key. Preferred where it works; it also serves exact agenda
//     posting timestamps (EventAgendaLastPublishedUtc).
//   - "html": the InSite Calendar.aspx, for jurisdictions whose events API
//     is server-side broken (Pflugerville 400s with an agenda-status
//     configuration error). History requires emulating the ASP.NET
//     WebForms year and pager postbacks, carrying __VIEWSTATE forward, so
//     HTML-mode paging must be sequential (backfill is).
//
// Verified live against Pflugerville (html) and Round Rock (api),
// 2026-07-27.
package legistar

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

const userAgent = "civicwatch/0.4 (personal civic monitoring; +https://github.com/nicholasrossi0530/civicwatch)"

const apiPageSize = 200

type Client struct {
	ClientID string // legistar client, e.g. "pflugerville"
	Mode     string // "api" or "html"
	HTTP     *http.Client
	Delay    time.Duration
	loc      *time.Location

	// html-mode sequential walk state.
	walk *htmlWalk
}

func New(clientID, mode, tz string) *Client {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	if mode == "" {
		mode = "api"
	}
	return &Client{
		ClientID: clientID, Mode: mode,
		HTTP:  &http.Client{Timeout: 5 * time.Minute},
		Delay: 300 * time.Millisecond, loc: loc,
	}
}

func (c *Client) Name() string { return "legistar:" + c.ClientID + ":" + c.Mode }

func (c *Client) baseURL() string { return "https://" + c.ClientID + ".legistar.com" }

func (c *Client) throttle(ctx context.Context) error {
	if c.Delay <= 0 {
		return nil
	}
	select {
	case <-time.After(c.Delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) get(ctx context.Context, u string) ([]byte, error) {
	if err := c.throttle(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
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
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("GET %s: %s: %.200s", u, resp.Status, body)
	}
	const maxBody = 20 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("GET %s: body exceeds cap", u)
	}
	return body, nil
}

// Boards: both modes present a single all-meetings view; per-row body names
// carry the attribution (richer than a board-list crawl).
func (c *Client) Boards(ctx context.Context) ([]source.Board, error) {
	return []source.Board{{Name: "", Ref: "all"}}, nil
}

// apiEvent is the subset of the Legistar events payload CivicWatch uses.
type apiEvent struct {
	EventId                      int
	EventBodyName                string
	EventDate                    string
	EventTime                    string
	EventLocation                string
	EventAgendaFile              string
	EventMinutesFile             string
	EventInSiteURL               string
	EventAgendaLastPublishedUTC  string `json:"EventAgendaLastPublishedUtc"`
	EventMinutesLastPublishedUTC string `json:"EventMinutesLastPublishedUtc"`
	EventVideoPath               string
}

func (c *Client) Meetings(ctx context.Context, board source.Board, page int) ([]source.Meeting, bool, error) {
	if c.Mode == "html" {
		return c.htmlMeetings(ctx, page)
	}
	u := fmt.Sprintf("https://webapi.legistar.com/v1/%s/events?$top=%d&$skip=%d&$orderby=EventDate%%20desc",
		c.ClientID, apiPageSize, (page-1)*apiPageSize)
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, false, err
	}
	var events []apiEvent
	if err := json.Unmarshal(body, &events); err != nil {
		return nil, false, fmt.Errorf("legistar api parse: %w", err)
	}
	meetings := make([]source.Meeting, 0, len(events))
	for _, e := range events {
		m, ok := c.apiMeeting(e)
		if ok {
			meetings = append(meetings, m)
		}
	}
	return meetings, len(events) == apiPageSize, nil
}

// ParseAPIEvents is the fixture-testable core of API-mode parsing.
func (c *Client) ParseAPIEvents(data []byte) ([]source.Meeting, error) {
	var events []apiEvent
	if err := json.Unmarshal(data, &events); err != nil {
		return nil, err
	}
	var out []source.Meeting
	for _, e := range events {
		if m, ok := c.apiMeeting(e); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func (c *Client) apiMeeting(e apiEvent) (source.Meeting, bool) {
	if e.EventId == 0 || e.EventDate == "" {
		return source.Meeting{}, false
	}
	datePart := strings.SplitN(e.EventDate, "T", 2)[0]
	start, err := time.ParseInLocation("2006-01-02 3:04 PM", datePart+" "+e.EventTime, c.loc)
	if err != nil {
		start, err = time.ParseInLocation("2006-01-02", datePart, c.loc)
		if err != nil {
			return source.Meeting{}, false
		}
	}
	m := source.Meeting{
		ID:         fmt.Sprintf("leg-%d", e.EventId),
		Board:      e.EventBodyName,
		Title:      strings.TrimSpace(e.EventBodyName),
		Start:      start,
		Location:   e.EventLocation,
		AgendaPDF:  e.EventAgendaFile,
		MinutesPDF: e.EventMinutesFile,
		VideoURL:   e.EventVideoPath,
	}
	if t, err := time.Parse("2006-01-02T15:04:05", strings.TrimSuffix(e.EventAgendaLastPublishedUTC, "Z")); err == nil {
		m.AgendaPosted = t
	}
	return m, true
}

// Agenda: Legistar serves agendas as PDFs; the caller's PDF-text fallback
// handles them.
func (c *Client) Agenda(ctx context.Context, m *source.Meeting) ([]source.Item, error) {
	return nil, nil
}

func (c *Client) FetchDocumentToFile(ctx context.Context, docURL, path string) error {
	if err := c.throttle(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, docURL, nil)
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
		return fmt.Errorf("GET %s: %s", docURL, resp.Status)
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

func (c *Client) DocumentLastModified(ctx context.Context, docURL string) (time.Time, error) {
	if err := c.throttle(ctx); err != nil {
		return time.Time{}, err
	}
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

// ---------- html mode ----------

type htmlWalk struct {
	years    []string // remaining years to walk, newest first
	page     string   // current page HTML (hidden fields carried forward)
	pageNum  int      // page within the current year
	curYear  string
	nextPage int // the virtual page number the walk expects next
}

var (
	reHidden     = regexp.MustCompile(`id="(__VIEWSTATE|__VIEWSTATEGENERATOR|__EVENTVALIDATION)" value="([^"]*)"`)
	reYearItem   = regexp.MustCompile(`<li class="rcbItem[^"]*">(\d{4})</li>`)
	reRow        = regexp.MustCompile(`(?s)<tr class="rg(?:Alt)?Row".*?</tr>`)
	reDeptLink   = regexp.MustCompile(`DepartmentDetail\.aspx[^"]*"><font[^>]*>([^<]+)`)
	reDateCell   = regexp.MustCompile(`rgSorted"><font[^>]*>([0-9/]+)`)
	reTimeCell   = regexp.MustCompile(`>(\d{1,2}:\d{2} [AP]M)<`)
	reDetailLink = regexp.MustCompile(`MeetingDetail\.aspx\?ID=(\d+)&amp;GUID=([A-F0-9-]+)`)
	reViewLink   = regexp.MustCompile(`href="(View\.ashx\?M=(A|M|PV|IC)[^"]*)"`)
	rePagerLink  = regexp.MustCompile(`__doPostBack\(&#39;(ctl00\$ContentPlaceHolder1\$gridCalendar[^&]*?)&#39;,&#39;&#39;\)"><span>(\d+)</span>`)
)

func hiddenFields(page string) map[string]string {
	out := map[string]string{}
	for _, m := range reHidden.FindAllStringSubmatch(page, -1) {
		v := strings.NewReplacer("&#43;", "+", "&#47;", "/", "&quot;", `"`, "&amp;", "&").Replace(m[2])
		out[m[1]] = v
	}
	return out
}

func (c *Client) postCalendar(ctx context.Context, prevPage string, form map[string]string) (string, error) {
	if err := c.throttle(ctx); err != nil {
		return "", err
	}
	data := url.Values{}
	for k, v := range hiddenFields(prevPage) {
		data.Set(k, v)
	}
	for k, v := range form {
		data.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/Calendar.aspx",
		strings.NewReader(data.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("POST Calendar.aspx: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 30<<20))
	return string(body), err
}

func yearForm(year string) map[string]string {
	cs, _ := json.Marshal(map[string]any{"logEntries": []any{}, "value": year, "text": year, "enabled": true})
	return map[string]string{
		"__EVENTTARGET":   "ctl00$ContentPlaceHolder1$lstYears",
		"__EVENTARGUMENT": `{"Command":"Select"}`,
		"ctl00_ContentPlaceHolder1_lstYears_ClientState": string(cs),
		"ctl00$ContentPlaceHolder1$lstYears":             year,
	}
}

// htmlMeetings walks the calendar sequentially: virtual page 1 is the
// default (current) view; subsequent pages iterate archive years newest
// first, walking each year's pager.
func (c *Client) htmlMeetings(ctx context.Context, page int) ([]source.Meeting, bool, error) {
	if page == 1 || c.walk == nil || page != c.walk.nextPage {
		if page != 1 {
			return nil, false, fmt.Errorf("legistar html mode pages sequentially; restart from page 1")
		}
		body, err := c.get(ctx, c.baseURL()+"/Calendar.aspx")
		if err != nil {
			return nil, false, err
		}
		pageHTML := string(body)
		years := []string{}
		seen := map[string]bool{}
		for _, m := range reYearItem.FindAllStringSubmatch(pageHTML, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				years = append(years, m[1])
			}
		}
		c.walk = &htmlWalk{years: years, page: pageHTML, nextPage: 2}
		meetings, err := c.ParseCalendar(pageHTML)
		return meetings, len(years) > 0, err
	}

	w := c.walk
	// More pages within the current year?
	if target := nextPagerTarget(w.page, w.pageNum+1); target != "" && w.curYear != "" {
		form := yearForm(w.curYear)
		form["__EVENTTARGET"] = target
		form["__EVENTARGUMENT"] = ""
		body, err := c.postCalendar(ctx, w.page, form)
		if err != nil {
			return nil, false, err
		}
		w.page, w.pageNum, w.nextPage = body, w.pageNum+1, page+1
		meetings, err := c.ParseCalendar(body)
		return meetings, true, err
	}
	// Next year.
	if len(w.years) == 0 {
		return nil, false, nil
	}
	year := w.years[0]
	w.years = w.years[1:]
	body, err := c.postCalendar(ctx, w.page, yearForm(year))
	if err != nil {
		return nil, false, err
	}
	w.page, w.curYear, w.pageNum, w.nextPage = body, year, 1, page+1
	meetings, err := c.ParseCalendar(body)
	return meetings, true, err
}

// nextPagerTarget finds the postback target for pager page n, or "".
func nextPagerTarget(page string, n int) string {
	for _, m := range rePagerLink.FindAllStringSubmatch(page, -1) {
		if m[2] == fmt.Sprint(n) {
			return m[1]
		}
	}
	return ""
}

// ParseCalendar parses one calendar page's rows. Exported for the golden
// fixtures.
func (c *Client) ParseCalendar(page string) ([]source.Meeting, error) {
	var out []source.Meeting
	for _, rowMatch := range reRow.FindAllString(page, -1) {
		m := source.Meeting{}
		if b := reDeptLink.FindStringSubmatch(rowMatch); b != nil {
			m.Board = strings.TrimSpace(b[1])
			m.Title = m.Board
		}
		d := reDateCell.FindStringSubmatch(rowMatch)
		if d == nil {
			continue
		}
		t := reTimeCell.FindStringSubmatch(rowMatch)
		var start time.Time
		var err error
		if t != nil {
			start, err = time.ParseInLocation("1/2/2006 3:04 PM", d[1]+" "+t[1], c.loc)
		} else {
			start, err = time.ParseInLocation("1/2/2006", d[1], c.loc)
		}
		if err != nil {
			continue
		}
		m.Start = start
		if id := reDetailLink.FindStringSubmatch(rowMatch); id != nil {
			m.ID = "leg-" + id[1]
		}
		for _, v := range reViewLink.FindAllStringSubmatch(rowMatch, -1) {
			u := c.baseURL() + "/" + strings.ReplaceAll(v[1], "&amp;", "&")
			switch v[2] {
			case "A":
				m.AgendaPDF = u
			case "M":
				m.MinutesPDF = u
			case "PV":
				m.VideoURL = u
			}
		}
		if m.ID == "" || m.Title == "" {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}
