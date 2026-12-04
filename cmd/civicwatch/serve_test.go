package main

import "testing"

func TestRedactSnippetMarkerInLabel(t *testing.T) {
	in := "Sign permit. >>Applicant<<: Jane Doe Owner: Example Holdings, LP Submitted by: Pat Staffer"
	want := "Sign permit. >>Applicant<<: [name withheld] Owner: Example Holdings, LP Submitted by: Pat Staffer"
	if got := redactSnippet(in); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
