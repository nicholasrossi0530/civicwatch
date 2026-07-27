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
	reMinItem    = regexp.MustCompile(`^\s{0,8}(\d{1,2}|[A-Z])\.\s+(\S.*)`)
	reMotion     = regexp.MustCompile(`(?i)^\s*MOTION:`)
	reMotionBody = regexp.MustCompile(`(?i)upon a motion (?:was )?(?:made )?by\s+(.{2,60}?)\s+and\s+seconded by\s+(.{2,60}?),?\s+to\s+(.{2,400})`)
	// "Motion to Deny carried 5-0." / "Motion Failed 3-3." / "Motion to approve carried unanimously"
	reResult   = regexp.MustCompile(`(?i)^\s*Motion(?:\s+to\s+([A-Za-z ]{2,40}?))?\s+(carried|failed)\s*(?:(\d{1,2})\s*-\s*(\d{1,2})|(unanimously))?`)
	reNoAction = regexp.MustCompile(`(?i)^\s*No Action(?: was)? Taken\.?\s*$`)
	rePageNum  = regexp.MustCompile(`^\s*\d{1,4}\s*$`)
	reItemMark = regexp.MustCompile(`^\s*Item \d{1,3}\.\s*$`)
	reAllCaps  = regexp.MustCompile(`^[A-Z][A-Z &()/,'.-]{5,}$`)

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
	case containsAny(a, "deny", "disapprove", "reject"):
		return "denied"
	case containsAny(a, "table"):
		return "tabled"
	case containsAny(a, "postpone", "defer", "continue the", "continue item"):
		return "postponed"
	case containsAny(a, "withdraw"):
		return "withdrawn"
	case containsAny(a, "approve", "adopt", "accept", "award", "authorize", "ratify", "confirm", "appoint"):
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
	var out []Decision
	var curDate time.Time
	bodyHint := ""
	curRef, curItemText := "", ""
	section := ""
	var consentRefs []string
	var lastCapsLine string

	var motionText string
	motionOpen, motionComplete := false, false

	emit := func(d Decision) {
		if curDate.IsZero() {
			return
		}
		d.MinutesDate = curDate
		d.BodyHint = bodyHint
		out = append(out, d)
	}

	closeMotion := func(resultVerb string, forVotes, againstVotes int, resultLine string) {
		defer func() { motionText, motionOpen, motionComplete = "", false, false }()
		collapsed := strings.Join(strings.Fields(motionText), " ")
		mover, seconder, action := "", "", ""
		if m := reMotionBody.FindStringSubmatch(collapsed); m != nil {
			mover, seconder, action = strings.TrimSpace(m[1]), strings.TrimSpace(m[2]), strings.TrimSpace(m[3])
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

	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || rePageNum.MatchString(line) || reItemMark.MatchString(line) {
			continue
		}
		if m := reMinFooter.FindStringSubmatch(line); m != nil {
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
		if reAgendaFooter.MatchString(line) {
			curDate, section, curRef, curItemText = time.Time{}, "", "", ""
			consentRefs = nil
			motionText, motionOpen, motionComplete = "", false, false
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
		if m := reHeaderDate.FindStringSubmatch(line); m != nil {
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
		if reMotion.MatchString(line) {
			motionText = line
			motionOpen, motionComplete = true, strings.HasSuffix(line, ".")
			continue
		}
		if m := reResult.FindStringSubmatch(line); m != nil && motionOpen {
			forVotes, againstVotes := -1, -1
			if m[3] != "" {
				forVotes, _ = strconv.Atoi(m[3])
				againstVotes, _ = strconv.Atoi(m[4])
			}
			closeMotion(strings.TrimSpace(m[1]), forVotes, againstVotes, line)
			continue
		}
		if reNoAction.MatchString(line) {
			if curRef != "" {
				emit(Decision{AgendaRef: curRef, Disposition: "no_action", VoteFor: -1, VoteAgainst: -1,
					SourceSpan: truncateSpan(strings.Join(strings.Fields(curItemText), " ") + " | No Action Taken.")})
			}
			motionText, motionOpen, motionComplete = "", false, false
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
		if motionOpen && !motionComplete {
			motionText += " " + line
			motionComplete = strings.HasSuffix(line, ".")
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
