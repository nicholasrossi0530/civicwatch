package main

import (
	"flag"
	"fmt"
	"html/template"
	"net/http"
	"strings"
)

// cmdServe runs the minimal local search UI: one page, a search box, FTS5
// results across agendas and minutes. Local and personal by design; public
// hosting is explicitly out of scope for v0.1.
func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	addr := fs.String("addr", "127.0.0.1:8787", "listen address")
	fs.Parse(args)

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
					Title:   h.Meeting.Title,
					Board:   h.Meeting.Board,
					Source:  h.Source,
					Snippet: highlight(h.Snippet),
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
						Title:  m.Title,
						Board:  m.Board,
						Agenda: m.AgendaHTML,
					})
				}
			}
		}
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		tmpl.Execute(rw, data)
	})

	fmt.Printf("civicwatch search UI on http://%s\n", *addr)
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
