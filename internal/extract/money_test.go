package extract

import "testing"

// Golden fixtures verbatim from real packet windows, per AGENTS.md: the
// documented noise cases are test fixtures, not data to fix.

// The $17B row is another city's deal in a comparison table (packet of
// 2022-08-17): Taylor-Samsung Chapter 380. It mentions "Chapter 380
// Agreement", so the external-jurisdiction rule must win over abatement.
const window17B = `City of Taylor, Texas Samsung Austin Semiconductor, LLC 6/1/2053 1800 Not specified $17,000,000,000 Not specified Chapter 380 Agreement City to contribute 93.5% of City's Project for Required Use only the Payment Request`

// The $4B is Travis County's hazard-plan cost estimate (packet of
// 2023-11-15), an external jurisdiction's figure.
const window4B = `Reduce the risk to new and existing structures Effect on New/Existing Buildings: and infrastructures Priority (High, Moderate, Low): High Estimated Cost: $4,000,000,000 Potential Funding Sources: Travis County, FEMA grants Lead Agency/Department Responsible: TNR Department`

// The $2.72B is the city's total taxable value in a TIRZ analysis (packet
// of 2025-11-19).
const window272B = `Land Use Taxable Value TIRZ #1 $297,441,978 TIRZ #2 $377,688,869 Proposed TIRZ #3 $57,167,435 Total TIRZ $732,298,282 City of Manor $2,720,897,120 TIRZ as % of Total 26.91% Source: Travis Central Appraisal District; TXP, Inc.`

// A real CO notice (packet of 2026-07-15).
const windowCO = `This item authorizes the publication and posting of a notice of intention to issue certificates of obligation (COs) in a principal amount not to exceed $20,300,000.`

// A real construction contract award (agenda of 2020-11-18).
const windowContract = `Consideration, discussion, and possible action on an award of a construction contract for the Cottonwood Creek Wastewater Treatment Plant Improvements project to Excel Construction Services, LLC in the amount $5,119,897.55`

func TestClassifyMoneyKnownCases(t *testing.T) {
	cases := []struct {
		name, window, want string
	}{
		{"17B Taylor-Samsung comparable", window17B, TagComparable},
		{"4B county hazard estimate", window4B, TagComparable},
		{"2.72B TIRZ taxable value", window272B, TagAppraised},
		{"20.3M CO notice", windowCO, TagBond},
		{"5.1M construction contract", windowContract, TagSpend},
	}
	for _, c := range cases {
		if got := New("Manor").ClassifyMoney(c.window); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestMoneyEntitiesCarryTags(t *testing.T) {
	got := find(t, windowCO, "money")
	if len(got) != 1 || got[0].Tag != TagBond {
		t.Fatalf("got %+v", got)
	}
	if got[0].Amount != 20300000 {
		t.Fatalf("amount = %v", got[0].Amount)
	}
}

// An interlocal agreement with another city is Manor spending money, not a
// comparable, even though another city's name appears.
func TestClassifyMoneyInterlocalIsSpend(t *testing.T) {
	w := `Consideration, discussion, and possible action on an Interlocal Agreement between the City of Manor and the City of Austin for dispatch services in the amount of $150,000.`
	if got := New("Manor").ClassifyMoney(w); got != TagSpend {
		t.Errorf("interlocal: got %s, want %s", got, TagSpend)
	}
}

// Documented noise fixture: Manor's own agendas contain the typo
// "City Moore" as a submitter title (verbatim in source); extraction must
// preserve it as found, not correct it.
func TestSubmitterTypoPreserved(t *testing.T) {
	got := find(t, "Consideration of the budget. Submitted by: Scott Moore, City Moore", "submitter")
	if len(got) != 1 || got[0].Value != "Scott Moore, City Moore" {
		t.Fatalf("typo must be preserved as found: %+v", got)
	}
}
