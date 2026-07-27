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
