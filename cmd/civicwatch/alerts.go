package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/alert"
	"github.com/nicholasrossi0530/civicwatch/internal/geo"
	"github.com/nicholasrossi0530/civicwatch/internal/store"
)

// firedAlert is one alert produced by a trigger, with the structured key
// the alerts table dedupes on.
type firedAlert struct {
	key     string // e.g. "kw:impact fee", "decision:[home subdivision]", "near:rezoning", "money:20300000"
	meeting store.Meeting
	al      alert.Alert
	trigger string
}

// urgency renders the lead-time context the round asked for: how much
// warning the posting gave, and how much acting time remains.
func urgency(m store.Meeting, now time.Time) string {
	parts := []string{}
	if !m.AgendaPosted.IsZero() {
		parts = append(parts, fmt.Sprintf("posted %d days before a meeting on %s",
			int(m.Start.Sub(m.AgendaPosted).Hours()/24), m.Start.Format("Jan 2")))
	} else {
		parts = append(parts, "meeting on "+m.Start.Format("Jan 2"))
	}
	days := int(m.Start.Sub(now).Hours() / 24)
	switch {
	case days < 0:
		parts = append(parts, "already held")
	case days == 0:
		parts = append(parts, "comment window closes TODAY")
	default:
		parts = append(parts, fmt.Sprintf("comment window closes in %d day(s)", days))
	}
	return strings.Join(parts, "; ")
}

// evaluateTriggers runs the four watch-set triggers over meetings inside
// the window (upcoming plus lookback days of history) and returns deduped,
// not-yet-sent alerts.
func (a *app) evaluateTriggers(ctx context.Context, lookbackDays int, now time.Time) ([]firedAlert, []string, error) {
	var fired []firedAlert
	var notes []string
	horizon := now.AddDate(0, 0, -lookbackDays)

	meetings, err := a.st.Meetings("start >= ?", horizon.Format(time.RFC3339))
	if err != nil {
		return nil, nil, err
	}

	// Watched case numbers are automatic: every cause number in the record.
	caseNorms := map[string]bool{}
	crows, err := a.st.DB.Query(`SELECT DISTINCT norm FROM entities WHERE kind = 'case'`)
	if err != nil {
		return nil, nil, err
	}
	for crows.Next() {
		var n string
		crows.Scan(&n)
		caseNorms[n] = true
	}
	crows.Close()

	// The near-home anchor, when configured and resolvable from cache.
	var homeLat, homeLon float64
	homeSet := false
	radiusKm := 1.609344
	if r := a.cfg.Watch.HomeRadius; r != "" {
		if v, err := parseRadiusKm(r); err == nil {
			radiusKm = v
		}
	}
	if q := firstNonEmpty(a.cfg.Watch.HomeAddress, a.cfg.Watch.HomeSubdivision); q != "" {
		lat, lon, how, err := a.resolvePoint(ctx, q)
		if err == nil {
			homeLat, homeLon, homeSet = lat, lon, true
			notes = append(notes, "home anchor: "+how)
		} else {
			notes = append(notes, "home anchor unresolvable: "+err.Error())
		}
	}

	watchTerms := append([]string{}, a.cfg.Keywords...)
	watchTerms = append(watchTerms, a.cfg.Watch.Developments...)
	watchTerms = append(watchTerms, a.cfg.Watch.Addresses...)

	moneyTags := a.cfg.Watch.MoneyTags
	if len(moneyTags) == 0 {
		moneyTags = []string{"bond/CO", "spend/contract"}
	}
	tagSet := map[string]bool{}
	for _, t := range moneyTags {
		tagSet[t] = true
	}

	for _, m := range meetings {
		items, err := a.st.Items(m.ID)
		if err != nil {
			return nil, nil, err
		}
		packetText, err := a.st.PacketText(m.ID)
		if err != nil {
			return nil, nil, err
		}
		if len(items) == 0 && packetText == "" {
			continue
		}
		var allText strings.Builder
		for _, it := range items {
			allText.WriteString(it.Text)
			allText.WriteString("\n")
		}
		allText.WriteString(packetText)
		text := allText.String()

		// Trigger 1: watch-set term on the agenda or in the packet.
		for _, term := range watchTerms {
			if !containsFold(text, term) {
				continue
			}
			snippet := firstItemMatching(items, term)
			if snippet == "" {
				snippet = "In packet: " + packetSnippet(text, term, 220)
			}
			fired = append(fired, firedAlert{
				key: "kw:" + strings.ToLower(term), meeting: m, trigger: "watch term",
				al: alert.Alert{
					MeetingTitle: m.Title, Start: m.Start, DaysRemaining: daysUntil(m.Start),
					Keywords: []string{term}, Snippet: snippet, Link: firstNonEmpty(m.AgendaHTML, m.AgendaPDF),
				},
			})
		}
		// Case numbers ride the same trigger with their own keys.
		for cn := range caseNorms {
			if strings.Contains(text, cn) {
				fired = append(fired, firedAlert{
					key: "case:" + cn, meeting: m, trigger: "case number",
					al: alert.Alert{
						MeetingTitle: m.Title, Start: m.Start, DaysRemaining: daysUntil(m.Start),
						Keywords: []string{cn}, Snippet: packetSnippet(text, cn, 220),
						Link: firstNonEmpty(m.AgendaHTML, m.AgendaPDF),
					},
				})
			}
		}

		// Trigger 2: a recorded decision touching a watched development or
		// address.
		if len(a.cfg.Watch.Developments)+len(a.cfg.Watch.Addresses) > 0 {
			drows, err := a.st.DB.Query(`SELECT d.disposition, d.vote_for, d.vote_against, d.item_position, d.source_span
				FROM decisions d WHERE d.meeting_id = ?`, m.ID)
			if err != nil {
				return nil, nil, err
			}
			type drec struct {
				disp, span string
				vf, va     any
				pos        any
			}
			var drecs []drec
			for drows.Next() {
				var r drec
				drows.Scan(&r.disp, &r.vf, &r.va, &r.pos, &r.span)
				drecs = append(drecs, r)
			}
			drows.Close()
			for _, r := range drecs {
				target := r.span
				if p, ok := r.pos.(int64); ok {
					for _, it := range items {
						if it.Position == int(p) {
							target = it.Text + " " + r.span
						}
					}
				}
				for _, w := range append(a.cfg.Watch.Developments, a.cfg.Watch.Addresses...) {
					if !containsFold(target, w) {
						continue
					}
					vote := ""
					if vf, ok := r.vf.(int64); ok {
						vote = fmt.Sprintf(" %d-%d", vf, r.va.(int64))
					}
					fired = append(fired, firedAlert{
						key: "decision:" + strings.ToLower(w) + ":" + r.disp, meeting: m, trigger: "decision on watched",
						al: alert.Alert{
							MeetingTitle: fmt.Sprintf("DECIDED %s%s: %s", strings.ToUpper(r.disp), vote, w),
							Start:        m.Start, DaysRemaining: daysUntil(m.Start),
							Keywords: []string{w}, Snippet: truncate(r.span, 260),
							Link: firstNonEmpty(m.AgendaHTML, m.AgendaPDF),
						},
					})
				}
			}
		}

		// Trigger 3: rezoning, SUP, or industrial item near home.
		if homeSet {
			for _, it := range items {
				if it.Kind != "item" || !containsFold(it.Text, "rezon") &&
					!containsFold(it.Text, "specific use permit") && !containsFold(it.Text, "industrial") {
					continue
				}
				for _, e := range a.extractor().Text(it.Text) {
					if e.Kind != "address" {
						continue
					}
					var lat, lon float64
					err := a.st.DB.QueryRow(`SELECT lat, lon FROM geo WHERE norm = ? AND status = 'match'`,
						e.Norm).Scan(&lat, &lon)
					if err != nil {
						continue // ungeocoded; the digest notes the gap
					}
					d := geo.HaversineKm(homeLat, homeLon, lat, lon)
					if d > radiusKm {
						continue
					}
					fired = append(fired, firedAlert{
						key: "near:" + e.Norm + ":" + m.ID, meeting: m, trigger: "near home",
						al: alert.Alert{
							MeetingTitle: fmt.Sprintf("NEAR HOME (%.1f km): %s", d, m.Title),
							Start:        m.Start, DaysRemaining: daysUntil(m.Start),
							Keywords: []string{e.Value}, Snippet: truncate(it.Text, 260),
							Link: firstNonEmpty(m.AgendaHTML, m.AgendaPDF),
						},
					})
				}
			}
		}

		// Trigger 4: a money figure at or over threshold with a watched tag.
		if a.cfg.Watch.MoneyThreshold > 0 {
			for _, e := range a.extractor().Text(text) {
				if e.Kind != "money" || e.Amount < a.cfg.Watch.MoneyThreshold || !tagSet[e.Tag] {
					continue
				}
				fired = append(fired, firedAlert{
					key: fmt.Sprintf("money:%s:%s", e.Norm, e.Tag), meeting: m, trigger: "money threshold",
					al: alert.Alert{
						MeetingTitle: fmt.Sprintf("%s (%s): %s", e.Value, e.Tag, m.Title),
						Start:        m.Start, DaysRemaining: daysUntil(m.Start),
						Keywords: []string{e.Value}, Snippet: packetSnippet(text, e.Value, 240),
						Link: firstNonEmpty(m.AgendaHTML, m.AgendaPDF),
					},
				})
			}
		}
	}

	// Dedupe within the run, then against the alerts table.
	n := a.notifier()
	seen := map[string]bool{}
	var out []firedAlert
	for _, f := range fired {
		id := f.meeting.ID + "\x00" + f.key
		if seen[id] {
			continue
		}
		seen[id] = true
		sent, err := a.st.AlertedKeywords(f.meeting.ID, n.Name())
		if err != nil {
			return nil, nil, err
		}
		if sent[strings.ToLower(f.key)] {
			continue
		}
		// Pre-round-3 alerts recorded bare keyword keys; honor them so old
		// matches do not re-fire under the new key scheme.
		if strings.HasPrefix(f.key, "kw:") && sent[strings.TrimPrefix(strings.ToLower(f.key), "kw:")] {
			continue
		}
		f.al.Body()
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].meeting.Start.After(out[j].meeting.Start) })
	return out, notes, nil
}

func firstItemMatching(items []store.ItemText, term string) string {
	for _, it := range items {
		if it.Kind == "item" && containsFold(it.Text, term) {
			return truncate(it.Text, 260)
		}
	}
	return ""
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// deliverAlerts sends fired alerts (unless dryRun), records them for
// dedupe, and writes the per-run digest file.
func (a *app) deliverAlerts(ctx context.Context, fired []firedAlert, notes []string, dryRun bool, now time.Time) error {
	n := a.notifier()
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	w("# CivicWatch run digest, %s\n\n", a.cfg.Name)
	w("Run at %s. %d new alert(s) since the last run (dedupe via the alerts table).\n\n",
		now.Format("2006-01-02 15:04"), len(fired))
	for _, note := range notes {
		w("- note: %s\n", note)
	}
	if len(notes) > 0 {
		w("\n")
	}
	for _, f := range fired {
		w("## [%s] %s\n\n", f.trigger, f.al.Title())
		w("%s\n\nUrgency: %s\n\n", f.al.Body(), urgency(f.meeting, now))
	}
	if len(fired) == 0 {
		w("Nothing new matched the watch set.\n")
	}
	digestPath := a.cfg.ReportDir() + "/watch-digest.md"
	if err := os.MkdirAll(dirOf(digestPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(digestPath, []byte(b.String()), 0o644); err != nil {
		return err
	}

	pushed := 0
	for _, f := range fired {
		f.al.Snippet = f.al.Snippet + "\n" + urgency(f.meeting, now)
		if dryRun {
			fmt.Printf("DRY RUN [%s] %s | key=%s\n", f.trigger, f.al.Title(), f.key)
			continue
		}
		// Alerts about already-held meetings (lookback finds) go to the
		// digest and the dedupe log only; pushes are for meetings you can
		// still act on.
		if f.al.DaysRemaining >= 0 {
			if err := n.Send(ctx, f.al); err != nil {
				return fmt.Errorf("send %s: %w", f.key, err)
			}
			pushed++
			fmt.Printf("ALERT [%s] %s\n", f.trigger, f.al.Title())
		} else {
			fmt.Printf("digest-only [%s] %s\n", f.trigger, f.al.Title())
		}
		if _, err := a.st.AlertSent(f.meeting.ID, strings.ToLower(f.key), n.Name()); err != nil {
			return err
		}
	}
	if !dryRun {
		fmt.Printf("%d pushed, %d digest-only\n", pushed, len(fired)-pushed)
	}
	fmt.Printf("digest written to %s (%d alerts)\n", digestPath, len(fired))
	return nil
}
