package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"strings"

	"github.com/nicholasrossi0530/civicwatch/internal/extract"
)

// cmdServe runs the minimal local search UI: one page, a search box, FTS5
// results across agendas and minutes. Local and personal by design; public
// hosting is explicitly out of scope for v0.1.
func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	addr := fs.String("addr", "127.0.0.1:8787", "listen address")
	redact := fs.Bool("redact", false, "withhold private individuals' names in results, as the committed reports do (for demos, screenshots, and projecting at a meeting)")
	fs.Parse(args)
	show, showSnippet := func(s string) string { return s }, func(s string) string { return s }
	if *redact {
		show, showSnippet = extract.RedactPrivateNames, redactSnippet
	}

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()

	tmpl := template.Must(template.New("page").Parse(pageTemplate))

	http.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		data := pageData{City: a.cfg.Name, Query: q}
		if q != "" {
			hits, err := a.st.Search(q, 50)
			if err != nil {
				// FTS5 syntax errors from user input are expected; show them.
				data.Error = err.Error()
			}
			for _, h := range hits {
				data.Hits = append(data.Hits, hitView{
					Date:    h.Meeting.Start.Format("2006-01-02"),
					Title:   show(h.Meeting.Title),
					Board:   h.Meeting.Board,
					Source:  h.Source,
					Snippet: highlight(showSnippet(h.Snippet)),
					Agenda:  h.Meeting.AgendaHTML,
					Minutes: h.Meeting.MinutesPDF,
				})
			}
		} else {
			recent, err := a.st.Meetings("start != ''")
			if err == nil {
				if len(recent) > 15 {
					recent = recent[:15]
				}
				for _, m := range recent {
					data.Recent = append(data.Recent, hitView{
						Date:   m.Start.Format("2006-01-02"),
						Title:  show(m.Title),
						Board:  m.Board,
						Agenda: m.AgendaHTML,
					})
				}
			}
		}
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		tmpl.Execute(rw, data)
	})

	http.HandleFunc("/map.geojson", func(rw http.ResponseWriter, r *http.Request) {
		fc, err := a.buildGeoJSON()
		if err != nil {
			http.Error(rw, err.Error(), 500)
			return
		}
		rw.Header().Set("Content-Type", "application/geo+json")
		json.NewEncoder(rw).Encode(fc)
	})
	http.HandleFunc("/map", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(rw, mapTemplate, template.HTMLEscapeString(a.cfg.Name))
	})

	fmt.Printf("civicwatch search UI on http://%s (map at /map)\n", *addr)
	return http.ListenAndServe(*addr, nil)
}

type hitView struct {
	Date    string
	Title   string
	Board   string
	Source  string
	Snippet template.HTML
	Agenda  string
	Minutes string
}

var reMatchMark = regexp.MustCompile(`>>(.*?)<<`)

// redactSnippet withholds private names in an FTS5 snippet. The match
// markers can sit inside a label ("<<Applicant>>: Jane Doe" when the query
// is "applicant"), which would hide the label from the redactor, so the
// markers come off first and the matched words are re-marked afterwards.
func redactSnippet(s string) string {
	terms := map[string]bool{}
	for _, m := range reMatchMark.FindAllStringSubmatch(s, -1) {
		if t := strings.TrimSpace(m[1]); t != "" {
			terms[t] = true
		}
	}
	plain := extract.RedactPrivateNames(reMatchMark.ReplaceAllString(s, "$1"))
	for t := range terms {
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(t) + `\b`)
		plain = re.ReplaceAllString(plain, ">>$0<<")
	}
	return plain
}

// highlight escapes the snippet text, then converts the FTS5 match markers
// to <mark> tags. Escaping first keeps scraped text from injecting HTML.
func highlight(s string) template.HTML {
	esc := template.HTMLEscapeString(s)
	esc = strings.ReplaceAll(esc, "&gt;&gt;", "<mark>")
	esc = strings.ReplaceAll(esc, "&lt;&lt;", "</mark>")
	return template.HTML(esc)
}

type pageData struct {
	City   string
	Query  string
	Error  string
	Hits   []hitView
	Recent []hitView
}

const pageTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>CivicWatch, {{.City}}</title>
<style>
 body { font-family: -apple-system, sans-serif; max-width: 780px; margin: 2rem auto; padding: 0 1rem; color: #1a1a1a; }
 h1 { font-size: 1.4rem; } h1 span { color: #888; font-weight: normal; font-size: 1rem; }
 form { margin: 1rem 0; }
 input[type=text] { width: 70%; padding: .5rem; font-size: 1rem; }
 button { padding: .5rem 1rem; font-size: 1rem; }
 .hit { margin: 1rem 0; padding: .75rem; border: 1px solid #ddd; border-radius: 6px; }
 .hit .meta { color: #666; font-size: .85rem; }
 .hit mark { background: #ffe98a; }
 .err { color: #a00; }
 a { color: #064; }
</style>
</head>
<body>
<h1>CivicWatch <span>search {{.City}}'s meeting record</span></h1>
<form action="/" method="get">
 <input type="text" name="q" value="{{.Query}}" placeholder="rezoning, impact fee, a street name..." autofocus>
 <button type="submit">Search</button>
</form>
{{if .Error}}<p class="err">{{.Error}}</p>{{end}}
{{if .Query}}
 <p>{{len .Hits}} result(s) for <b>{{.Query}}</b></p>
 {{range .Hits}}
 <div class="hit">
  <div class="meta">{{.Date}} | {{.Title}}{{if .Board}} | {{.Board}}{{end}} | {{.Source}}</div>
  <div>{{.Snippet}}</div>
  <div class="meta">
   {{if .Agenda}}<a href="{{.Agenda}}">agenda</a>{{end}}
   {{if .Minutes}}<a href="{{.Minutes}}">minutes (PDF)</a>{{end}}
  </div>
 </div>
 {{end}}
{{else}}
 <p>Recent meetings:</p>
 {{range .Recent}}
 <div class="hit">
  <div class="meta">{{.Date}}{{if .Board}} | {{.Board}}{{end}}</div>
  <div>{{.Title}} {{if .Agenda}}<a href="{{.Agenda}}">agenda</a>{{end}}</div>
 </div>
 {{end}}
{{end}}
</body>
</html>`

// mapTemplate renders every geocoded address on a Leaflet map fed by
// /map.geojson. Leaflet loads from its CDN, so the map page needs internet;
// the data never leaves the machine.
const mapTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>CivicWatch map, %s</title>
<link rel="stylesheet" href="https://unpkg.com/leaflet@1.9.4/dist/leaflet.css">
<script src="https://unpkg.com/leaflet@1.9.4/dist/leaflet.js"></script>
<style>html, body, #map { height: 100%%; margin: 0; }</style>
</head>
<body>
<div id="map"></div>
<script>
const map = L.map('map');
L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png',
  { attribution: '&copy; OpenStreetMap contributors' }).addTo(map);
fetch('/map.geojson').then(r => r.json()).then(fc => {
  const layer = L.geoJSON(fc, {
    pointToLayer: (f, latlng) => L.circleMarker(latlng, {
      radius: Math.min(4 + f.properties.mentions, 14),
      fillOpacity: 0.6, weight: 1
    }),
    onEachFeature: (f, l) => l.bindPopup(
      '<b>' + f.properties.address + '</b><br>' +
      f.properties.mentions + ' meeting(s), last ' + f.properties.last +
      '<br><small>' + (f.properties.sample || '') + '</small>')
  }).addTo(map);
  if (fc.features.length) map.fitBounds(layer.getBounds().pad(0.1));
  else map.setView([31, -97.5], 6);
});
</script>
</body>
</html>`
