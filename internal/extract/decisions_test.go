package extract

import (
	"testing"
	"time"
)

// Fixtures are verbatim from real Manor packets (meeting dates in comments),
// per the AGENTS.md convention: known formats and noise become test cases.

// From the 2020-09-02 council packet, reproducing 2020-08-19 minutes:
// consent motion covering two items, wrapped MOTION block, intervening
// narrative before the result line.
const fixtureConsent2020 = `
City Council Regular Session Minutes
August 19, 2020
CONSENT AGENDA
1. Consideration, discussion, and possible action to approve the City Council Minutes of the
   August 5, 2020, Regular Meeting.
2. Consideration, discussion, and possible action on the acceptance of the July 2020
   Departmental Reports:
MOTION: Upon a motion made by Mayor Pro Tem Deja Hill and seconded by Council Member
        Emily Hill, to approve and adopt all items on the Consent Agenda.
        Mayor Wallace Jr. open the floor for any questions to the motion.
There was no discussion.
Motion to approve carried 6-0
REGULAR AGENDA
3. Consideration, discussion, and possible action on an ordinance amending the Code of
   Ordinances to create the Public Safety Committee.
MOTION: Upon a motion made by Council Member Emily Hill and seconded by Mayor Pro Tem
        Deja Hill, to approve Ordinance No. 579.
There was no discussion.
Motion to approve carried 6-0
`

func TestDecisionsConsentExpansion(t *testing.T) {
	got := Decisions(fixtureConsent2020)
	if len(got) != 3 {
		t.Fatalf("got %d decisions, want 3 (2 consent + 1 regular): %+v", len(got), got)
	}
	for _, d := range got {
		if !d.MinutesDate.Equal(time.Date(2020, 8, 19, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("minutes date = %v", d.MinutesDate)
		}
		if d.Disposition != "approved" || d.VoteFor != 6 || d.VoteAgainst != 0 {
			t.Errorf("bad decision: %+v", d)
		}
	}
	if got[0].AgendaRef != "1" || got[1].AgendaRef != "2" || got[2].AgendaRef != "3" {
		t.Errorf("refs = %s, %s, %s", got[0].AgendaRef, got[1].AgendaRef, got[2].AgendaRef)
	}
	if got[0].Mover != "Mayor Pro Tem Deja Hill" || got[0].Seconder != "Council Member Emily Hill" {
		t.Errorf("mover/seconder = %q / %q", got[0].Mover, got[0].Seconder)
	}
}

// From the 2026-07-27 CIF packet, reproducing 2026-07-13 minutes: footer-style
// date context, an approval, and a discussion item with No Action Taken.
const fixtureCIF2026 = `
COMMUNITY IMPACT FEE ADVISORY COMMITTEE
REGULAR SESSION MINUTES
JULY 13, 2026
CONSENT AGENDA
1. Consideration, discussion, and possible action to approve the minutes for June 29, 2026,
   Community Impact Fee Advisory Committee Regular Session.
MOTION: Upon a motion made by Committee Member Orr and seconded by Committee Member Bacon
         to approve the consent agenda.
There was no further discussion.
Motion to Approve carried 6-0.
REGULAR AGENDA
2. Consideration, discussion, and possible action on introducing Roadway Impact Fees.
       City staff recommended that the Community Impact Fee Advisory Committee discuss Roadway
    Impact Fees.
There was no further discussion.
No Action Taken.
 Manor Community Impact Fee Advisory Committee                            Minutes 7/13/2026 - Page 1
`

func TestDecisionsNoActionAndFooter(t *testing.T) {
	got := Decisions(fixtureCIF2026)
	if len(got) != 2 {
		t.Fatalf("got %d decisions, want 2: %+v", len(got), got)
	}
	if got[0].AgendaRef != "1" || got[0].Disposition != "approved" {
		t.Errorf("consent: %+v", got[0])
	}
	if got[1].AgendaRef != "2" || got[1].Disposition != "no_action" || got[1].VoteFor != -1 {
		t.Errorf("no-action: %+v", got[1])
	}
	if hint := got[0].BodyHint; hint == "" {
		t.Error("body hint empty; the all-caps body line above the header should fill it")
	}
}

// From the 2026-05-13 P&Z packet: an explicit deny carried 5-0. The MOTION
// text also names a TCAD parcel and address; those must not derail parsing.
const fixtureDeny = `
Planning & Zoning Commission Regular Session Minutes
April 8, 2026
REGULAR AGENDA
7. Consideration, discussion, and possible action on a Short Form Final Plat for Cottonwood
   Subdivision.
MOTION: Upon a motion made by Commissioner Meyer and seconded by Commissioner Paiz to deny
        the Short Form Final Plat for Cottonwood Subdivision, one (1) lot on 5.565 acres, more or less,
        and being TCAD parcel 236976, also known as 14305 E US 290 HWY, Manor, TX, per
        engineering comments (see attached).
There was no further discussion.
Motion to Deny carried 5-0.
`

func TestDecisionsDeny(t *testing.T) {
	got := Decisions(fixtureDeny)
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.Disposition != "denied" || d.VoteFor != 5 || d.VoteAgainst != 0 || d.AgendaRef != "7" {
		t.Errorf("got %+v", d)
	}
}

// From the 2025-12-10 P&Z packet: a motion to approve that FAILED 3-3. The
// result line has no verb, so the disposition comes from the motion text,
// inverted because it failed.
const fixtureFailed = `
Planning & Zoning Commission Regular Session Minutes
December 3, 2025
REGULAR AGENDA
8. Consideration, discussion, and possible action on the removal of a Heritage Tree.
MOTION: Upon a motion made by Commissioner Stensland and seconded by Commissioner Aubert to
        approve the removal of the Heritage Tree in the Manor Downs Industrial project, being a 29"
        Pecan tree identified as #5019 in the tree survey for said project, and being located at 8916 Hill
        Lane, Manor, TX.
There was no further discussion.
Motion Failed 3-3. Chair Paiz, Commissioner Nila, and Commissioner Meyer opposed.
`

func TestDecisionsFailedMotion(t *testing.T) {
	got := Decisions(fixtureFailed)
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.Disposition != "denied" || d.VoteFor != 3 || d.VoteAgainst != 3 {
		t.Errorf("got %+v", d)
	}
}

// From the 2023-06-21 council packet: a procedural close-the-hearing motion
// must NOT produce a decision, and a table motion must.
const fixtureProceduralAndTable = `
City Council Regular Session Minutes
June 7, 2023
PUBLIC HEARINGS
1. Conduct a public hearing on the creation of the Mustang Valley Public Improvement
   District (PID).
MOTION: Upon a motion made by Council Member Moreno and seconded by Council Member
        Weir, to close the public hearing.
There was no further discussion.
Motion to close carried 6-0
REGULAR AGENDA
8. Consideration, discussion, and possible action on a Specific Use Permit for Medical Office.
MOTION: Upon a motion made by Council Member Weir and seconded by Council Member
        Wallace to table the item.
There was no further discussion.
Motion to table carried 6-0
`

func TestDecisionsProceduralSkippedTableKept(t *testing.T) {
	got := Decisions(fixtureProceduralAndTable)
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1 (close-hearing dropped): %+v", len(got), got)
	}
	if got[0].Disposition != "tabled" || got[0].AgendaRef != "8" {
		t.Errorf("got %+v", got[0])
	}
}

// Text with motion language but no resolvable minutes date must produce
// nothing: precision over recall.
func TestDecisionsNoDateNoOutput(t *testing.T) {
	got := Decisions(`
MOTION: Upon a motion made by A and seconded by B, to approve the thing.
Motion to approve carried 7-0
`)
	if len(got) != 0 {
		t.Fatalf("expected no decisions without a minutes date, got %+v", got)
	}
}

// From the Prosper Town Council minutes of 2026-05-12 (a standalone minutes
// PDF with an OCR text layer; note the OCR spacing artifacts, preserved
// verbatim). Narrative dialect: "X made a motion to ... Y seconded the
// item. Motion carried unanimously." Parsed with a seeded date, as the
// caller knows which meeting's minutes PDF this is.
const fixtureProsperNarrative = `
CONSENT AGENDA:
     5.    Consider and act upon the minutes from the April 28, 2026, Town Council Work
           Session meeting. ( MLS)
    6.     Consider and act upon the minutes from the April 28, 2026 Town Council Regular
           meeting. ( MLS)
           Mayor Pro- Tem Bartley made a motion to approve consent agenda items 5 through 8.
           Councilmember Kern seconded the item. Motion carried unanimously.
Items for Individual Consideration:
     9.
            Consider appointments to Mayor Pro- Tem and Deputy Mayor Pro- Tem. ( MLS)
            Mayor Bristol made a motion to appoint Amy Bartley as Mayor Pro- Tem and Chris Kern
            as Deputy Mayor Pro- Tem. Councilmember Ray seconded the motion. Motion carried
            unanimously.
`

func TestDecisionsProsperNarrativeSeeded(t *testing.T) {
	seed := time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)
	got := DecisionsSeeded(fixtureProsperNarrative, seed, "Prosper Town Council Meeting")
	if len(got) != 3 {
		t.Fatalf("got %d decisions, want 3 (consent 5,6 + item 9): %+v", len(got), got)
	}
	if got[0].AgendaRef != "5" || got[1].AgendaRef != "6" || got[0].Disposition != "approved" {
		t.Errorf("consent: %+v", got[:2])
	}
	if got[0].Mover != "Mayor Pro- Tem Bartley" || got[0].Seconder != "Councilmember Kern" {
		t.Errorf("mover/seconder: %q / %q", got[0].Mover, got[0].Seconder)
	}
	last := got[2]
	if last.AgendaRef != "9" || last.Disposition != "approved" || last.VoteFor != -1 {
		t.Errorf("item 9: %+v", last)
	}
	for _, d := range got {
		if !d.MinutesDate.Equal(seed) {
			t.Errorf("seed date lost: %+v", d)
		}
	}
}

// From a Bay City packet reproducing council minutes: "Motion made by X to
// ..., Seconded by Y." with a name-list vote and a bare "Motion carried."
// The MINUTES marker with a weekday date line establishes context.
const fixtureBayCity = `
                   CITY COUNCIL REGULAR MEETING
                   CITY OF BAY CITY
                   Tuesday, January 14, 2025 at 6:00 PM
MINUTES
APPROVAL OF AGENDA
REGULAR AGENDA
12. An ordinance amending Chapter 22 of the Code of Ordinances.
            Motion made by Councilman Flores to approve an ordinance of the City of Bay City
            amending Chapter 22 of the Code of Ordinances, adopting updated editions of the
            International Building Codes. (Strategic Goal - Planning & Development). , Seconded by Councilman Folse.
            Voting Yea: Mayor Nelson, Mayor Pro Tem Sitz, Councilman Flores, Councilman
            Folse, Councilman Westmoreland. Poll taken, all in favor, no apposed. Motion carried.
`

func TestDecisionsBayCityDialect(t *testing.T) {
	got := Decisions(fixtureBayCity)
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.Disposition != "approved" || d.AgendaRef != "12" {
		t.Errorf("got %+v", d)
	}
	if d.Mover != "Councilman Flores" || d.Seconder != "Councilman Folse" {
		t.Errorf("mover/seconder: %q / %q", d.Mover, d.Seconder)
	}
	if !d.MinutesDate.Equal(time.Date(2025, 1, 14, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("minutes date = %v", d.MinutesDate)
	}
	if d.VoteFor != -1 {
		t.Errorf("name-list votes must stay unstated, got %d", d.VoteFor)
	}
}

// A reproduced AGENDA document (Bay City packets lead with one) must clear
// minutes context so its items never generate decisions.
func TestDecisionsAgendaMarkerClearsContext(t *testing.T) {
	got := Decisions(`
                   CITY COUNCIL REGULAR MEETING
                   CITY OF BAY CITY
                   Tuesday, January 14, 2025 at 6:00 PM
MINUTES
AGENDA
5. Some agenda item.
Motion made by Councilman Flores to approve the thing, Seconded by Councilman Folse.
Motion carried.
`)
	if len(got) != 0 {
		t.Fatalf("agenda-context motions must not emit, got %+v", got)
	}
}

// Verbatim from Dripping Springs Utility Commission minutes of 2026-05-21
// (a standalone minutes PDF): "A motion was made by ... The motion carried
// unanimously 3 to 0." Votes spelled with "to" instead of a hyphen.
const fixtureDrippingSprings = `
MINUTES
      1.    Consider approval of the February 19, 2026 Utility Commission regular meeting
            minutes.
            A motion was made by Commissioner Dudek and seconded by Commissioner Austin, to
            approve the February 19, 2026 Utility Commission regular meeting minutes. The motion
            carried unanimously 3 to 0.
`

func TestDecisionsDrippingSpringsDialect(t *testing.T) {
	seed := time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC)
	got := DecisionsSeeded(fixtureDrippingSprings, seed, "Utility Commission Regular Meeting")
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.Disposition != "approved" || d.AgendaRef != "1" {
		t.Errorf("got %+v", d)
	}
	if d.Mover != "Commissioner Dudek" || d.Seconder != "Commissioner Austin" {
		t.Errorf("mover/seconder: %q / %q", d.Mover, d.Seconder)
	}
	if d.VoteFor != 3 || d.VoteAgainst != 0 {
		t.Errorf("votes = %d-%d, want 3-0", d.VoteFor, d.VoteAgainst)
	}
}

// Verbatim from Dripping Springs P&Z minutes of 2026-03-24: the result
// sentence carries the verb ("The motion to approve carried unanimously")
// and the tally wraps to its own line ("6 to 0.").
const fixtureDSWrappedTally = `
MINUTES
      1.    Consider approval of the February 24, 2026 Planning & Zoning Regular Meeting
            Minutes.
            A motion was made by Commissioner Strong and seconded by Vice Chair Williamson,
            to approve the February 24, 2026 minutes. The motion to approve carried unanimously
            6 to 0.
`

func TestDecisionsDSWrappedTally(t *testing.T) {
	seed := time.Date(2026, 3, 24, 0, 0, 0, 0, time.UTC)
	got := DecisionsSeeded(fixtureDSWrappedTally, seed, "Planning & Zoning Commission Regular Meeting")
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.Disposition != "approved" || d.VoteFor != 6 || d.VoteAgainst != 0 {
		t.Errorf("got %+v", d)
	}
	if d.Seconder != "Vice Chair Williamson" {
		t.Errorf("seconder = %q", d.Seconder)
	}
}

// Verbatim from Dripping Springs Historic Preservation minutes of
// 2026-04-02: verb-phrase result with the tally on the same line.
const fixtureDSVerbPhrase = `
MINUTES
      1.    Consider approval of the March 5, 2026 Historic Preservation Commission Regular
            Meeting Minutes.
             A motion was made by Commissioner Bassett and seconded by Commissioner Mallett, to
             approve the March 5, 2026 minutes. The motion to approve carried unanimously 4 to 0.
`

func TestDecisionsDSVerbPhraseResult(t *testing.T) {
	seed := time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC)
	got := DecisionsSeeded(fixtureDSVerbPhrase, seed, "Historic Preservation Commission")
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	if got[0].Disposition != "approved" || got[0].VoteFor != 4 || got[0].VoteAgainst != 0 {
		t.Errorf("got %+v", got[0])
	}
}

// Verbatim (fragment) from a Dripping Springs P&Z CUP discussion: the
// seconder clause has no "and", and a roll-call tally appears as
// "Vote was 3 ayes to 3 nays". A tie decides nothing; the fragment's only
// countable outcome is the final carried motion.
const fixtureDSNoAndSeconder = `
MINUTES
      4.    Conditional Use Permit extension request.
            A motion was made by Commissioner Bourguinon seconded by Commissioner
            Foster to recommend to council approval of a 2-year extension with condition that completed
            building permit application be submitted by March 15, 2025. The motion carried 4 to 2.
`

func TestDecisionsDSNoAndSeconder(t *testing.T) {
	seed := time.Date(2025, 2, 24, 0, 0, 0, 0, time.UTC)
	got := DecisionsSeeded(fixtureDSNoAndSeconder, seed, "Planning & Zoning Commission")
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.Mover != "Commissioner Bourguinon" || d.Seconder != "Commissioner Foster" {
		t.Errorf("mover/seconder: %q / %q", d.Mover, d.Seconder)
	}
	if d.Disposition != "approved" || d.VoteFor != 4 || d.VoteAgainst != 2 {
		t.Errorf("got %+v", d)
	}
}

// Verbatim from Dripping Springs TIRZ board minutes of 2021-05-10: the
// seconder arrives in a later sentence and the result reads "the motion
// which carried unanimously 5 to 0."
const fixtureDSWhichCarried = `
MINUTES
      1.    Discuss and consider approval of the April 12, 2021, TIRZ No. 1 & No. 2 Board regular
            meeting minutes.
            A motion was made by Vice Chair Manassian to approve the April 12, 2021, TIRZ No. 1 &
            No. 2 Board regular meeting minutes. Board Member Atwood seconded the motion which
            carried unanimously 5 to 0.
`

func TestDecisionsDSWhichCarried(t *testing.T) {
	seed := time.Date(2021, 5, 10, 0, 0, 0, 0, time.UTC)
	got := DecisionsSeeded(fixtureDSWhichCarried, seed, "TIRZ Board Regular Meeting")
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.Disposition != "approved" || d.VoteFor != 5 || d.VoteAgainst != 0 {
		t.Errorf("got %+v", d)
	}
	if d.Mover != "Vice Chair Manassian" || d.Seconder != "Board Member Atwood" {
		t.Errorf("mover/seconder: %q / %q", d.Mover, d.Seconder)
	}
}

// A seeded minutes document is one meeting's record; dates it references
// ("the minutes from the April 28, 2026, Town Council Work Session", an OCR
// wrap putting the date alone on a line) must not hijack the context. This
// shape is verbatim from Prosper's 2026-05-12 minutes, whose references to
// same-day sibling meetings previously caused tie-drops.
const fixtureSeededLocked = `
MINUTES
Prosper Town Council Meeting
Tuesday, May 12, 2026
CONSENT AGENDA:
     5.    Consider and act upon the minutes from the
April 28, 2026
           Town Council Work Session meeting. ( MLS)
           Mayor Pro- Tem Bartley made a motion to approve consent agenda item 5.
           Councilmember Kern seconded the item. Motion carried unanimously.
`

func TestDecisionsSeededContextLocked(t *testing.T) {
	seed := time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)
	got := DecisionsSeeded(fixtureSeededLocked, seed, "Town Council")
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	if !got[0].MinutesDate.Equal(seed) {
		t.Fatalf("context hijacked: date = %v, want the seed", got[0].MinutesDate)
	}
}

// Verbatim from Prosper P&Z minutes of 2025-11-04 (OCR text layer):
// "The motion was seconded by ... The motion was carried unanimously by a
// vote of 6- 0." Optional "was" and a long gap before the tally.
const fixtureProsperWasCarried = `
MINUTES
Prosper Planning & Zoning Commission Meeting
Tuesday, November 4, 2025
     3.    Consider and act upon requests on the consent agenda.
           Commissioner Hamilton made a motion to approve Items 3a through 3g. The motion was
           seconded by Commissioner Blanscet. The motion was carried unanimously by a vote of 6- 0.
`

func TestDecisionsProsperWasCarried(t *testing.T) {
	seed := time.Date(2025, 11, 4, 0, 0, 0, 0, time.UTC)
	got := DecisionsSeeded(fixtureProsperWasCarried, seed, "Planning & Zoning Commission Meeting")
	if len(got) != 1 {
		t.Fatalf("got %d decisions, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.Disposition != "approved" || d.VoteFor != 6 || d.VoteAgainst != 0 {
		t.Errorf("got %+v", d)
	}
	if d.Seconder != "Commissioner Blanscet" {
		t.Errorf("seconder = %q", d.Seconder)
	}
}
