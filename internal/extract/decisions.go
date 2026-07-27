package extract

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Decision is one vote or disposition recorded in minutes text reproduced
// inside a packet. MinutesDate is the date of the meeting the minutes
// describe (which is earlier than the packet's own meeting); BodyHint is
// header text used to resolve which body met that day.
type Decision struct {
	MinutesDate time.Time
	BodyHint    string
	// ItemHint is the restated agenda item text preceding the motion, used
	// to disambiguate same-day sibling meetings.
	ItemHint    string
	AgendaRef   string
	Disposition string // approved, denied, tabled, postponed, withdrawn, no_action
	VoteFor     int    // -1 when not stated
	VoteAgainst int    // -1 when not stated
	Mover       string
	Seconder    string
	SourceSpan  string
}

var (
	// " Manor Community Impact Fee Advisory Committee   Minutes 7/13/2026 - Page 1"
	reMinFooter = regexp.MustCompile(`(?i)^(.*?)\s*Minutes\s+(\d{1,2}/\d{1,2}/\d{4})\s*-\s*Page`)
	// "Manor City Council Regular Meeting   Agenda 7/15/2026 - Page 1" ends a minutes block.
	reAgendaFooter = regexp.MustCompile(`(?i)Agenda\s+\d{1,2}/\d{1,2}/\d{4}\s*-\s*Page`)
	// "City Council Regular Session Minutes" / "REGULAR SESSION MINUTES"
	reMinHeader = regexp.MustCompile(`(?i)^\s*(.*(?:session|meeting)\s+minutes)\s*$`)
	// "August 19, 2020" / "JULY 13, 2026" on its own line after the header.
	reHeaderDate = regexp.MustCompile(`(?i)^\s*(january|february|march|april|may|june|july|august|september|october|november|december)\s+(\d{1,2}),\s+(\d{4})\s*$`)
	reSection    = regexp.MustCompile(`^\s*(CONSENT AGENDA|REGULAR AGENDA|PUBLIC HEARINGS?|EXECUTIVE SESSION|OPEN SESSION|PROCLAMATIONS|REPORTS|ADJOURNMENT|WORKSHOP)\b`)
	reMinItem    = regexp.MustCompile(`^\s{0,12}(\d{1,2}|[A-Z])\.(?:\s+(\S.*))?$`)
	reMotion     = regexp.MustCompile(`(?i)^\s*MOTION:`)
	// Covers "Upon a motion made by X and seconded by Y, to Z" (Manor) and
	// "A motion was made by X and seconded by Y, to Z" (Dripping Springs).
	reMotionBody = regexp.MustCompile(`(?i)(?:upon )?a motion (?:was )?(?:made )?(?:and restated )?by\s+(.{2,60}?),?\s+(?:and\s+)?seconded by\s+(.{2,60}?),?\s+to\s+(.{2,400})`)
	reMotionWas  = regexp.MustCompile(`(?i)^A motion was made by\s`)
	// "Motion to Deny carried 5-0." / "Motion Failed 3-3." / "Motion to approve carried unanimously"
	reResult   = regexp.MustCompile(`(?i)^\s*Motion(?:\s+to\s+([A-Za-z ]{2,40}?))?\s+(carried|failed)\s*(?:(\d{1,2})\s*-\s*(\d{1,2})|(unanimously))?`)
	reNoAction = regexp.MustCompile(`(?i)^\s*No Action(?: was)? Taken\.?\s*$`)
	// Narrative dialects. Prosper: "Mayor Bristol made a motion to appoint...
	// Councilmember Ray seconded the motion. Motion carried unanimously."
	// Bay City: "Motion made by Councilman Flores to approve..., Seconded by
	// Councilman Folse." then "Motion carried."
	reNarrMotion = regexp.MustCompile(`(?i)^(.{2,60}?)\s+made a motion to\s+(.+)$`)
	// "A motion was made by X to approve ..." with the seconder in a later
	// sentence ("Y seconded the motion which carried").
	reWasMadeBy    = regexp.MustCompile(`(?i)^a motion was made by\s+(.{2,60}?)\s+to\s+(.+)$`)
	reMadeByMotion = regexp.MustCompile(`(?i)^Motion (?:was )?made by\s+(.{2,60}?)\s+to\s+(.+)$`)
	reSecondedBy   = regexp.MustCompile(`(?i)seconded by\s+([A-Z][A-Za-z '-]{2,50}?)[.,]`)
	reSecondedThe  = regexp.MustCompile(`(?i)([A-Z][A-Za-z '-]{2,50}?)\s+seconded the\s+(?:motion|item)`)
	// Narrative results ride mid-line after the seconder sentence, so this
	// is searched anywhere in the line, not anchored.
	reBareResult = regexp.MustCompile(`(?i)\bmotion(?:\s+to\s+[a-z][a-z ]{1,30}|\s+which)?(?:\s+was)?\s+(carried|failed|passed)\b`)
	// "Tuesday, January 14, 2025 at 6:00 PM" / "Tuesday, May 12, 2026"
	reWeekdayDate = regexp.MustCompile(`(?i)^(?:(?:sun|mon|tues|wednes|thurs|fri|satur)day,?\s+)?(january|february|march|april|may|june|july|august|september|october|november|december)\s+(\d{1,2}),\s+(\d{4})(?:\s+at\s+.*)?$`)
	// "carried unanimously 3 to 0" / "carried 4-1" on a result line.
	reInlineVotes = regexp.MustCompile(`(?i)(?:carried|failed|passed|vote was)\D{0,32}?(\d{1,2})\s*(?:-|\s*to\s*)\s*(\d{1,2})(?:\s*nays?)?`)
	// A wrapped tally on its own line right after a result: "6 to 0."
	reLoneVotes = regexp.MustCompile(`^\s*(\d{1,2})\s*(?:-|to)\s*(\d{1,2})\.?\s*$`)
	rePageNum   = regexp.MustCompile(`^\s*\d{1,4}\s*$`)
	reItemMark  = regexp.MustCompile(`^\s*Item \d{1,3}\.\s*$`)
	reAllCaps   = regexp.MustCompile(`^[A-Z][A-Z &()/,'.-]{5,}$`)

	months = map[string]time.Month{
		"january": 1, "february": 2, "march": 3, "april": 4, "may": 5,
		"june": 6, "july": 7, "august": 8, "september": 9, "october": 10,
		"november": 11, "december": 12,
	}
)

// dispositionOf maps a motion verb phrase to a disposition, or "" for
// procedural motions (close the hearing, adjourn) that are not item
// outcomes.
func dispositionOf(action string) string {
	a := strings.ToLower(action)
	switch {
	case containsAny(a, "close", "open the", "adjourn", "convene", "reconvene", "recess", "excuse", "enter into executive", "amend the agenda"):
		return ""
	case containsAny(a, "deni", "deny", "disapprov", "reject"):
		return "denied"
	case containsAny(a, "table"):
		return "tabled"
	case containsAny(a, "postpone", "defer", "continue the", "continue item"):
		return "postponed"
	case containsAny(a, "withdraw"):
		return "withdrawn"
	case containsAny(a, "approv", "adopt", "accept", "award", "authoriz", "ratif", "confirm", "appoint"):
		return "approved"
	default:
		return ""
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// Decisions parses every disposition recorded in reproduced minutes inside
// one packet's text. Precision over recall: motions outside a resolvable
// minutes context, and procedural motions, are dropped.
func Decisions(text string) []Decision {
	return decisions(text, time.Time{}, "", false)
}

// DecisionsSeeded parses a standalone minutes document whose meeting is
// already known (the meeting's own minutes PDF). The context is locked to
// the seed: dates mentioned inside a single meeting's minutes ("approve the
// April 28 minutes") are references, not context switches.
func DecisionsSeeded(text string, date time.Time, bodyHint string) []Decision {
	return decisions(text, date, bodyHint, true)
}

func decisions(text string, seedDate time.Time, seedHint string, locked bool) []Decision {
	var out []Decision
	curDate := seedDate
	bodyHint := seedHint
	curRef, curItemText := "", ""
	section := ""
	var consentRefs []string
	var lastCapsLine string

	var motionText string
	motionOpen := false
	motionLines := 0

	votesPending := false
	emit := func(d Decision) {
		if curDate.IsZero() {
			return
		}
		d.MinutesDate = curDate
		d.BodyHint = bodyHint
		d.ItemHint = strings.Join(strings.Fields(curItemText), " ")
		out = append(out, d)
		votesPending = d.VoteFor < 0 && d.Disposition != "no_action"
	}

	closeMotion := func(resultVerb string, forVotes, againstVotes int, resultLine string) {
		defer func() { motionText, motionOpen, motionLines = "", false, 0 }()
		collapsed := strings.Join(strings.Fields(motionText), " ")
		mover, seconder, action := "", "", ""
		if m := reMotionBody.FindStringSubmatch(collapsed); m != nil {
			mover, seconder, action = strings.TrimSpace(m[1]), strings.TrimSpace(m[2]), strings.TrimSpace(m[3])
		} else if m := reMadeByMotion.FindStringSubmatch(collapsed); m != nil {
			mover, action = strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		} else if m := reWasMadeBy.FindStringSubmatch(collapsed); m != nil {
			mover, action = strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		} else if m := reNarrMotion.FindStringSubmatch(collapsed); m != nil {
			mover, action = strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		}
		if seconder == "" {
			if m := reSecondedBy.FindStringSubmatch(collapsed); m != nil {
				seconder = strings.TrimSpace(m[1])
			} else if m := reSecondedThe.FindStringSubmatch(collapsed); m != nil {
				seconder = strings.TrimSpace(m[1])
			}
		}
		// Only the motion's own sentence carries the verb; narrative that
		// follows ("Mayor opened the floor...") must not reach dispositionOf.
		if i := strings.Index(action, ". "); i > 0 {
			action = action[:i]
		}
		disp := dispositionOf(resultVerb)
		if disp == "" {
			disp = dispositionOf(action)
		}
		if disp == "" {
			return // procedural or unparseable: drop
		}
		if strings.EqualFold(resultVerb, "") && action == "" {
			return
		}
		if strings.Contains(strings.ToLower(resultLine), "failed") {
			// A failed approval motion means the item did not pass; a failed
			// motion with any other verb decides nothing.
			if disp == "approved" {
				disp = "denied"
			} else {
				disp = "no_action"
			}
		}
		span := truncateSpan(collapsed + " | " + strings.TrimSpace(resultLine))
		if strings.Contains(strings.ToLower(action), "consent agenda") && len(consentRefs) > 0 {
			for _, ref := range consentRefs {
				emit(Decision{AgendaRef: ref, Disposition: disp, VoteFor: forVotes, VoteAgainst: againstVotes, Mover: mover, Seconder: seconder, SourceSpan: span})
			}
			return
		}
		ref := curRef
		if strings.Contains(strings.ToLower(action), "consent agenda") {
			ref = "consent"
		}
		if ref == "" {
			return
		}
		emit(Decision{AgendaRef: ref, Disposition: disp, VoteFor: forVotes, VoteAgainst: againstVotes, Mover: mover, Seconder: seconder, SourceSpan: span})
	}

	lines := strings.Split(text, "\n")
	for li, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || rePageNum.MatchString(line) || reItemMark.MatchString(line) {
			continue
		}
		// "The motion to approve carried unanimously" wraps with the tally
		// ("6 to 0.") on the next line; patch the decision just emitted.
		if votesPending {
			votesPending = false
			if v := reLoneVotes.FindStringSubmatch(line); v != nil && len(out) > 0 {
				out[len(out)-1].VoteFor, _ = strconv.Atoi(v[1])
				out[len(out)-1].VoteAgainst, _ = strconv.Atoi(v[2])
				continue
			}
		}
		if m := reMinFooter.FindStringSubmatch(line); m != nil && !locked {
			if t, err := time.Parse("1/2/2006", m[2]); err == nil {
				if !t.Equal(curDate) {
					section, curRef, curItemText = "", "", ""
					consentRefs = nil
				}
				curDate = t
				if hint := strings.TrimSpace(m[1]); hint != "" {
					bodyHint = hint
				}
			}
			continue
		}
		if (reAgendaFooter.MatchString(line) || line == "AGENDA") && !locked {
			// A reproduced agenda document is not minutes; leave minutes
			// context until a minutes marker re-establishes it.
			curDate, section, curRef, curItemText = time.Time{}, "", "", ""
			consentRefs = nil
			motionText, motionOpen, motionLines = "", false, 0
			continue
		}
		if line == "MINUTES" && !locked {
			// Standalone marker (Prosper, Bay City): the meeting date is a
			// weekday-date line within a few lines on either side.
			for off := -8; off <= 8; off++ {
				j := li + off
				if j < 0 || j >= len(lines) || off == 0 {
					continue
				}
				cand := strings.TrimSpace(lines[j])
				if d := reWeekdayDate.FindStringSubmatch(cand); d != nil {
					day, _ := strconv.Atoi(d[2])
					year, _ := strconv.Atoi(d[3])
					t := time.Date(year, months[strings.ToLower(d[1])], day, 0, 0, 0, 0, time.UTC)
					if !t.Equal(curDate) {
						section, curRef, curItemText = "", "", ""
						consentRefs = nil
					}
					curDate = t
					if lastCapsLine != "" && lastCapsLine != "MINUTES" {
						bodyHint = lastCapsLine
					}
					break
				}
			}
			continue
		}
		if m := reMinHeader.FindStringSubmatch(line); m != nil {
			hint := strings.TrimSpace(m[1])
			// A bare "REGULAR SESSION MINUTES" header names no body; the
			// body is the all-caps line above it.
			if len(strings.Fields(hint)) <= 3 && lastCapsLine != "" {
				hint = lastCapsLine + " " + hint
			}
			bodyHint = hint
			continue
		}
		if m := reHeaderDate.FindStringSubmatch(line); m != nil && !locked {
			day, _ := strconv.Atoi(m[2])
			year, _ := strconv.Atoi(m[3])
			t := time.Date(year, months[strings.ToLower(m[1])], day, 0, 0, 0, 0, time.UTC)
			if !t.Equal(curDate) {
				section, curRef, curItemText = "", "", ""
				consentRefs = nil
			}
			curDate = t
			continue
		}
		if m := reSection.FindStringSubmatch(line); m != nil {
			section = m[1]
			curRef, curItemText = "", ""
			continue
		}
		if len(line) < 60 && strings.HasSuffix(line, ":") && line == strings.TrimLeft(line, "abcdefghijklmnopqrstuvwxyz") {
			// "Items for Individual Consideration:", "CITIZEN COMMENTS:" and
			// similar headers end the consent section's item collection.
			if section == "CONSENT AGENDA" {
				section = "OTHER"
			}
			continue
		}
		if reMotion.MatchString(line) || reMadeByMotion.MatchString(line) || reMotionWas.MatchString(line) || reNarrMotion.MatchString(line) {
			motionText = line
			motionOpen, motionLines = true, 1
			// A single-line narrative motion can carry its own result.
			if !reMotion.MatchString(line) && reBareResult.MatchString(line) {
				closeMotion("", -1, -1, line)
			}
			continue
		}
		if motionOpen {
			if m := reResult.FindStringSubmatch(line); m != nil {
				forVotes, againstVotes := -1, -1
				if m[3] != "" {
					forVotes, _ = strconv.Atoi(m[3])
					againstVotes, _ = strconv.Atoi(m[4])
				}
				closeMotion(strings.TrimSpace(m[1]), forVotes, againstVotes, line)
				continue
			}
			if reBareResult.MatchString(line) {
				motionText += " " + line
				forVotes, againstVotes := -1, -1
				if v := reInlineVotes.FindStringSubmatch(line); v != nil {
					forVotes, _ = strconv.Atoi(v[1])
					againstVotes, _ = strconv.Atoi(v[2])
				}
				closeMotion("", forVotes, againstVotes, line)
				continue
			}
		}
		if reNoAction.MatchString(line) {
			if curRef != "" {
				emit(Decision{AgendaRef: curRef, Disposition: "no_action", VoteFor: -1, VoteAgainst: -1,
					SourceSpan: truncateSpan(strings.Join(strings.Fields(curItemText), " ") + " | No Action Taken.")})
			}
			motionText, motionOpen, motionLines = "", false, 0
			continue
		}
		if m := reMinItem.FindStringSubmatch(line); m != nil && !motionOpen {
			curRef, curItemText = m[1], m[2]
			if section == "CONSENT AGENDA" {
				consentRefs = append(consentRefs, m[1])
			}
			if section == "" || section == "REGULAR AGENDA" || strings.HasPrefix(section, "PUBLIC HEARING") {
				// item lines outside consent reset the consent list once a
				// new section's numbering begins
			}
			continue
		}
		if motionOpen {
			motionText += " " + line
			motionLines++
			// A line wrap can split "The motion" from "carried 3 to 0", so
			// the result check also runs on the accumulated text.
			if reBareResult.MatchString(motionText) {
				forVotes, againstVotes := -1, -1
				if v := reInlineVotes.FindStringSubmatch(motionText); v != nil {
					forVotes, _ = strconv.Atoi(v[1])
					againstVotes, _ = strconv.Atoi(v[2])
				}
				closeMotion("", forVotes, againstVotes, line)
				continue
			}
			if motionLines > 25 {
				// runaway accumulation without a result line: drop it
				motionText, motionOpen, motionLines = "", false, 0
			}
			continue
		}
		if curRef != "" && curItemText != "" && len(curItemText) < 400 && !motionOpen {
			// accumulate wrapped item text for the no-action span
			if !reAllCaps.MatchString(line) {
				curItemText += " " + line
			}
		}
		if reAllCaps.MatchString(line) {
			lastCapsLine = line
		}
	}
	return out
}

func truncateSpan(s string) string {
	if len(s) > 400 {
		return s[:400] + "..."
	}
	return s
}
