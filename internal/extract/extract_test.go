package extract

import "testing"

// Test strings are taken verbatim from real Manor agenda items.

func find(t *testing.T, text, kind string) []Entity {
	t.Helper()
	var out []Entity
	for _, e := range New("Manor").Text(text) {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func TestMoney(t *testing.T) {
	got := find(t, "authorizing the purchase and closing of real property for $20,800,000.00, plus closing costs", "money")
	if len(got) != 1 || got[0].Amount != 20800000 {
		t.Fatalf("got %+v", got)
	}
	if e := find(t, "a fine not to exceed $500.00 for each offense", "money"); len(e) != 1 || e[0].Amount != 500 {
		t.Fatalf("got %+v", e)
	}
}

func TestAddress(t *testing.T) {
	cases := map[string]string{
		"at 108 W Boyce & 104 W Boyce St., Manor, TX":                "104 w boyce st",
		"known as 204 Smith Lane, Manor, TX":                         "204 smith ln",
		"for the Manor Police Facilities at 600 E. Parsons St. from": "600 e parsons st",
	}
	for text, want := range cases {
		got := find(t, text, "address")
		found := false
		for _, e := range got {
			if e.Norm == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: got %+v, want norm %q", text, got, want)
		}
	}
}

func TestHighway(t *testing.T) {
	got := find(t, "the eastern corner of Bois D Arc and the North of US 290, plus FM 973 Water and Wastewater", "highway")
	norms := map[string]bool{}
	for _, e := range got {
		norms[e.Norm] = true
	}
	if !norms["US 290"] || !norms["FM 973"] {
		t.Fatalf("got %+v", got)
	}
}

func TestAcreage(t *testing.T) {
	got := find(t, "annexation of the remainder of a 2.54-acre tract, more or less", "acreage")
	if len(got) != 1 || got[0].Amount != 2.54 {
		t.Fatalf("got %+v", got)
	}
}

func TestCaseAndOrdinance(t *testing.T) {
	if got := find(t, "litigation case D-1-GN-26-004044, Amigos Vending LLC", "case"); len(got) != 1 {
		t.Fatalf("case: got %+v", got)
	}
	if got := find(t, "as set out in Ordinance No. 716 of the City", "ordinance"); len(got) != 1 || got[0].Norm != "ordinance 716" {
		t.Fatalf("ordinance: got %+v", got)
	}
}

func TestProject(t *testing.T) {
	got := find(t, "development standards for the Manor Heights Subdivision and the Third Amendment to Development Agreement (EntradaGlen).", "project")
	norms := map[string]bool{}
	for _, e := range got {
		norms[e.Norm] = true
	}
	if !norms["entradaglen"] {
		t.Fatalf("got %+v", got)
	}
	// "Manor Heights" matches via the Heights suffix; the exact capture may
	// include "Manor Heights Subdivision" or "Manor Heights"; either groups.
	found := false
	for n := range norms {
		if n == "manor heights" || n == "manor heights subdivision" {
			found = true
		}
	}
	if !found {
		t.Fatalf("manor heights missing: got %+v", got)
	}
}

func TestSubmitter(t *testing.T) {
	got := find(t, "Consideration of the budget. Submitted by: Scott Moore, City Manager", "submitter")
	if len(got) != 1 || got[0].Norm != "scott moore" {
		t.Fatalf("got %+v", got)
	}
}

func TestThreadKey(t *testing.T) {
	a := ThreadKey("First Reading: Consideration, discussion, and possible action on an ordinance rezoning two (2) lots. Submitted by: Scott Dunlop, Director")
	b := ThreadKey("Second Reading: Consideration, discussion, and possible action on an ordinance rezoning two (2) lots. Submitted by: Michael Burrell, Director")
	if a != b || a == "" {
		t.Fatalf("readings should share a key: %q vs %q", a, b)
	}
	c := ThreadKey("Consideration of something entirely different")
	if c == a {
		t.Fatal("distinct items must not collide")
	}
}

func TestParcel(t *testing.T) {
	got := find(t, "being TCAD parcel 236976, also known as 14305 E US 290 HWY", "parcel")
	if len(got) != 1 || got[0].Norm != "236976" {
		t.Fatalf("got %+v", got)
	}
}
