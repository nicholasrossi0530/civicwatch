package extract

import (
	"strings"

	"github.com/nicholasrossi0530/civicwatch/internal/source"
)

// AgendaItems parses a plain-text agenda (a PDF's text layer) into sections
// and items, for portals that publish no structured agenda HTML (Prosper's
// portal serves only PDF agendas). Sections are all-caps or colon-terminated
// header lines; items are numbered or lettered lines, with wrapped
// continuation lines accumulated until a blank line or the next marker.
func AgendaItems(text string) []source.Item {
	var items []source.Item
	pos := 0
	section := ""
	var curLabel, curText string
	blank := false

	flush := func() {
		if curLabel == "" || len(strings.TrimSpace(curText)) < 5 {
			curLabel, curText = "", ""
			return
		}
		items = append(items, source.Item{
			Position: pos, Kind: "item", Section: section, Label: curLabel,
			Text: strings.Join(strings.Fields(curText), " "),
		})
		pos++
		curLabel, curText = "", ""
	}

	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			blank = true
			continue
		}
		if rePageNum.MatchString(line) || reItemMark.MatchString(line) {
			continue
		}
		if m := reMinItem.FindStringSubmatch(line); m != nil {
			flush()
			curLabel, curText = m[1], m[2]
			blank = false
			continue
		}
		// A colon-terminated header only counts when no item is open:
		// wrapped item text legitimately ends with ":" mid-sentence.
		isHeader := reAllCaps.MatchString(line) ||
			(curLabel == "" && len(line) < 70 && strings.HasSuffix(line, ":") && line == strings.TrimLeft(line, "abcdefghijklmnopqrstuvwxyz"))
		if isHeader {
			flush()
			section = strings.TrimSuffix(line, ":")
			items = append(items, source.Item{Position: pos, Kind: "section", Section: section, Text: section})
			pos++
			blank = false
			continue
		}
		if curLabel != "" && !blank && len(curText) < 1500 {
			curText += " " + line
			continue
		}
		blank = false
	}
	flush()
	return items
}
