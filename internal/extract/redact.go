package extract

import (
	"regexp"
	"strings"
)

// NameWithheld replaces a private individual's name in published report text.
const NameWithheld = "[name withheld]"

// RedactPrivateNames removes private individuals' names from agenda text
// before it is written into a committed report (recurring threads, the
// archive digest, the GeoJSON map). The database keeps the source text
// untouched: it is public record, and local search should find it. What
// changes is only what this repo republishes.
//
// Officials and staff are not redacted: "Submitted by: <name>, <title>" is
// a public employee acting in an official role and stays. Applicants,
// owners, and agents are redacted when they look like people and kept when
// they look like organizations (an LLC, a builder, a church, the city), so
// a development can still be followed by the company behind it. The role
// itself always stays ("Applicant: [name withheld]"), so the reader still
// learns who was asking, just not the private name.
//
// Precision runs the other way from the rest of this package: when unsure,
// withhold. Over-redacting a sign company's name costs a little context;
// under-redacting a homeowner's name is the failure this exists to prevent.
func RedactPrivateNames(s string) string {
	s = redactLabeled(s)
	s = reOwnerOf.ReplaceAllStringFunc(s, redactOwnerOf)
	s = reAgentFor.ReplaceAllStringFunc(s, redactAgentFor)
	s = reOwnedBy.ReplaceAllStringFunc(s, func(m string) string { return redactGroup(reOwnedBy, m) })
	s = reOwnerComma.ReplaceAllStringFunc(s, func(m string) string { return redactGroup(reOwnerComma, m) })
	s = reGrantTo.ReplaceAllStringFunc(s, func(m string) string { return redactGroup(reGrantTo, m) })
	return s
}

var (
	// "Applicant: X", "Owner: X", "Property Owner: X", "Agent: X".
	reRoleLabel = regexp.MustCompile(`(?i)\b(?:applicants?|(?:property\s+)?owners?|agents?|developers?)\s*:\s*`)
	// Where a labeled value ends: the next label (including staff labels,
	// which are not redacted), or an outline marker like " a. Applicant
	// Presentation" or " 1. Presentation". The outline marker is
	// case-sensitive on purpose so a middle initial ("John Q. Public") does
	// not end the value early and leak the surname.
	reValueEnd = regexp.MustCompile(`\s(?i:applicants?|(?:property\s+)?owners?|agents?|developers?|submitted\s+by|prepared\s+by|presented\s+by)\s*:|\s(?:[a-z]|\d{1,2})\.+\s+[A-Z]`)
	// Separators inside a labeled value: "X on behalf of Y", "X, Y",
	// "X (Y)", "X for Y", "X and Y" is NOT split (it is usually a couple).
	reValueSep = regexp.MustCompile(`(?i)\s+on\s+behalf\s+of\s+|\s+c/o\s+|\s+for\s+|\s*,\s*|\s*;\s*|\s*\(\s*|\s*\)`)

	reTok   = regexp.MustCompile(`\S+`)
	nameTok = `[A-Z][A-Za-z.'&-]*`
	// "submitted by Jane Doe, owner of the property", "to Jane Doe, owner
	// of", "for Doe Family, the owners of".
	reOwnerOf = regexp.MustCompile(`\b(?i:by|to|from|for)\s+(` + nameTok + `(?:\s+(?:` + nameTok + `|&|and|of))*),\s+(?i:the\s+)?(?i:owners?)\s+(?i:of)\b`)
	// "request from Jane Doe for Some Church", "request by Jane Doe of
	// Some Shop to close Main Street": a named individual acting for
	// someone else. Two or three name words, no comma.
	// "property owned by Jane Doe and John Doe (Lot 1...)", common in
	// unsafe-building and code-enforcement items.
	reOwnedBy = regexp.MustCompile(`\b(?i:owned\s+by)\s+(` + nameTok + `(?:\s+(?:` + nameTok + `|&|and))*)`)
	// "from property owner, Jane Doe; and authorize".
	reOwnerComma = regexp.MustCompile(`\b(?i:property\s+)?(?i:owners?)\s*,\s+(` + nameTok + `(?:\s+(?:` + nameTok + `|&|and)){1,4})`)
	// "a Building Maintenance Grant to Jane Doe for improvement to ...".
	reGrantTo  = regexp.MustCompile(`\b(?i:grant|award|reimbursement|incentive)\s+to\s+(` + nameTok + `(?:\s+` + nameTok + `){1,2})\s+(?i:for|in)\s`)
	reAgentFor = regexp.MustCompile(`\b(?i:by|from)\s+(` + nameTok + `(?:\s+` + nameTok + `){1,2})\s+(?i:for|on\s+behalf\s+of|of)\s`)
)

// redactLabeled walks "Role: value" spans left to right.
func redactLabeled(s string) string {
	var b strings.Builder
	rest := s
	for {
		loc := reRoleLabel.FindStringIndex(rest)
		if loc == nil {
			b.WriteString(rest)
			return b.String()
		}
		b.WriteString(rest[:loc[1]])
		rest = rest[loc[1]:]
		end := len(rest)
		if e := reValueEnd.FindStringIndex(rest); e != nil {
			end = e[0]
		}
		b.WriteString(redactValue(rest[:end]))
		rest = rest[end:]
	}
}

// redactValue keeps organization-looking parts of a labeled value and
// withholds person-looking parts, preserving the separators between them.
func redactValue(v string) string {
	trimmed := strings.TrimRight(v, " .")
	tail := v[len(trimmed):]
	var b strings.Builder
	last := 0
	for _, sep := range reValueSep.FindAllStringIndex(trimmed, -1) {
		b.WriteString(redactPart(trimmed[last:sep[0]]))
		b.WriteString(trimmed[sep[0]:sep[1]])
		last = sep[1]
	}
	b.WriteString(redactPart(trimmed[last:]))
	b.WriteString(tail)
	return b.String()
}

func redactPart(p string) string {
	t := strings.TrimSpace(p)
	if t == "" || !looksLikeName(t) {
		return p
	}
	return NameWithheld
}

// looksLikeName reports whether a fragment could be a private individual's
// name: it has a capitalized word, and nothing marks it as an organization,
// a credential, or an acronym.
func looksLikeName(t string) bool {
	if strings.Contains(t, NameWithheld) {
		return false
	}
	if strings.ToLower(t) == t {
		return false // "property owner", "owners of record"
	}
	words := strings.Fields(t)
	if len(words) == 1 {
		w := strings.Trim(words[0], ".,'")
		if credential[strings.ToLower(strings.ReplaceAll(w, ".", ""))] {
			return false
		}
		if len(w) >= 2 && strings.ToUpper(w) == w && strings.ToLower(w) != w {
			return false // a bare acronym: an org, not a person
		}
	}
	return !hasOrgMarker(t)
}

func hasOrgMarker(t string) bool {
	for _, w := range strings.Fields(strings.ToLower(t)) {
		w = strings.Trim(w, ".,;:()'\"")
		if orgMarker[w] || orgMarker[strings.ReplaceAll(w, ".", "")] {
			return true
		}
	}
	return false
}

func redactOwnerOf(m string) string {
	sub := reOwnerOf.FindStringSubmatchIndex(m)
	// In all-caps agendas every word is "capitalized", so the match can
	// start at an earlier preposition ("TO THE CITY COUNCIL ON A ZONING
	// CHANGE SUBMITTED BY JANE DOE"). The name is what follows the last
	// connective word.
	span := m[sub[2]:sub[3]]
	base := sub[2]
	toks := reTok.FindAllStringIndex(span, -1)
	for i, t := range toks {
		if connective[strings.ToLower(span[t[0]:t[1]])] {
			if i+1 >= len(toks) {
				return m
			}
			sub[2] = base + toks[i+1][0]
		}
	}
	name := m[sub[2]:sub[3]]
	repl := name
	if !hasOrgMarker(name) {
		repl = NameWithheld
	} else if head, tail, ok := cutOf(name); ok && hasOrgMarker(tail) && !hasOrgMarker(head) {
		// "Jane Doe of Some LLC": keep the company, drop the person.
		repl = NameWithheld + " of " + tail
	}
	return m[:sub[2]] + repl + m[sub[3]:]
}

func redactAgentFor(m string) string {
	sub := reAgentFor.FindStringSubmatchIndex(m)
	name := m[sub[2]:sub[3]]
	if hasOrgMarker(name) || !looksLikeName(name) {
		return m
	}
	return m[:sub[2]] + NameWithheld + m[sub[3]:]
}

// redactGroup withholds capture group 1 of re's match m when it looks like
// a person rather than an organization.
func redactGroup(re *regexp.Regexp, m string) string {
	sub := re.FindStringSubmatchIndex(m)
	name := m[sub[2]:sub[3]]
	if hasOrgMarker(name) || !looksLikeName(name) {
		return m
	}
	return m[:sub[2]] + NameWithheld + m[sub[3]:]
}

func cutOf(s string) (string, string, bool) {
	for _, sep := range []string{" of ", " OF ", " Of "} {
		if h, t, ok := strings.Cut(s, sep); ok {
			return h, t, true
		}
	}
	return "", "", false
}

var connective = map[string]bool{
	"by": true, "to": true, "from": true, "for": true, "on": true, "at": true,
	"in": true, "a": true, "an": true, "the": true, "with": true, "between": true,
}

var credential = map[string]bool{
	"pe": true, "aicp": true, "ra": true, "rpls": true, "jr": true,
	"sr": true, "ii": true, "iii": true, "esq": true, "cfm": true,
}

var orgMarker = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		llc llp lp ltd pllc pc inc incorporated corp corporation co company
		companies group partners partnership holdings investments investment
		capital capitol realty properties development developments homes
		builders building construction engineering engineers consulting
		consultants associates architects architecture design designs sign
		signs surveying mapping planning places enterprises equity management
		ventures trust fellowship church ministries ministry isd district city
		county town state bank school academy university hospital foundation
		association hoa center centre clinic services solutions systems
		industries land communities ranch reg medspa code ordinances
		chapter section`) {
		m[w] = true
	}
	return m
}()
