package extract

import (
	"strings"
	"testing"
)

// Verbatim from the Prosper Economic Development Corporation agenda PDF of
// 2026-05-13 (a portal that serves no agenda HTML, only PDFs).
const fixtureProsperAgendaPDF = `
                                                                                                             AGENDA
                                                                                               Special Called Meeting of the Prosper
                                                                                               Economic Development Corporation
                                                                                                     121 West Broadway Street
                                                                                                        Prosper, TX. 75078
                                                                                               Wednesday, May 13, 2026 at 5:30 PM.

Call to Order and Announce a Quorum is Present

 1. Recess into Closed Session in compliance with Section 551.001 et seq. Texas Government Code, as authorized by the
    Texas Open Meetings Act, to deliberate regarding:

                Section 551.074 – To discuss and consider personnel matters and all matters incident and related thereto.

 2. Reconvene into Open Session and Take any action necessary as a result of Closed Session Deliberations.
 3. Adjourn.

* If you wish to address the Prosper Economic Development Board, please fill out a "Public Meeting Appearance Card" and present it to the Chair, preferably before the
meeting begins.
`

func TestAgendaItemsFromPDFText(t *testing.T) {
	items := AgendaItems(fixtureProsperAgendaPDF)
	var got []string
	for _, it := range items {
		if it.Kind == "item" {
			got = append(got, it.Label)
		}
	}
	if len(got) != 3 {
		t.Fatalf("got %d items (%v), want 3: %+v", len(got), got, items)
	}
	var item1 string
	for _, it := range items {
		if it.Kind == "item" && it.Label == "1" {
			item1 = it.Text
		}
	}
	if !strings.Contains(item1, "Recess into Closed Session") || !strings.Contains(item1, "Texas Open Meetings Act") {
		t.Errorf("item 1 lost its wrapped continuation: %q", item1)
	}
}
