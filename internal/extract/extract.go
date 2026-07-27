// Package extract pulls structured entities out of meeting text with
// deterministic regexes: dollar amounts, street addresses, highway
// references, acreage, court case numbers, ordinance and resolution numbers,
// named projects, and submitting staff. Addresses and highways are the
// groundwork for geographic alerting; the rest exists so an agent can query
// the record instead of re-reading it.
//
// Precision over recall: a pattern that sometimes misses beats one that
// floods the table with noise. Coverage gaps are acceptable and documented.
package extract

import (
	"regexp"
	"strconv"
	"strings"
)

// Entity is one extracted value. Norm is the grouping key; Amount is set for
// money and acreage; Tag is the context classification, currently only for
// money.
type Entity struct {
	Kind   string
	Value  string
	Norm   string
	Amount float64
	Tag    string
}

var (
	reMoney = regexp.MustCompile(`\$\s?([\d,]{3,}(?:\.\d{1,2})?)`)

	// "108 W Boyce St", "204 Smith Lane", "600 E. Parsons St.", "15317 E. US Hwy 290"
	reAddress = regexp.MustCompile(`\b(\d{2,5})\s+((?:[NSEW]\.?\s+)?(?:[A-Z][A-Za-z']+\s+){0,3}[A-Z][A-Za-z']+)\s+(Street|St|Avenue|Ave|Boulevard|Blvd|Drive|Dr|Lane|Ln|Road|Rd|Court|Ct|Circle|Cir|Way|Parkway|Pkwy|Trail|Trl|Cove|Cv|Loop|Pass|Bend|Path|Run)\b\.?`)

	// "US 290", "US Hwy 290", "FM 973", "SH 130", "CR 458"
	reHighway = regexp.MustCompile(`\b(US(?:\s?Hwy)?|FM|SH|RM|CR|IH|I)[-\s]?(\d{2,4})\b`)

	// "2.54-acre", "4.111 acres", ".23 acres"
	reAcreage = regexp.MustCompile(`(\d*\.?\d+)[\s-]*acres?\b`)

	// Travis County district court cause numbers.
	reCase = regexp.MustCompile(`\bD-1-GN-\d{2}-\d{6}\b`)

	// County appraisal district parcel ids: "TCAD parcel 236976". Extracted
	// for the record; geocoding them needs county GIS and is not attempted.
	reParcel = regexp.MustCompile(`(?i)\b[A-Z]{2,5}AD\s+parcel\s+(\d{4,9})\b`)

	// "Ordinance No. 716", "Resolution No. 2023-14"
	reOrdinance = regexp.MustCompile(`\b(Ordinance|Resolution)\s+No\.\s*([\w][\w.-]*\d)`)

	// "the Kimbro Crossing Development", "Manor Heights Subdivision",
	// "Okra Subdivision", "EntradaGlen" style parentheticals after
	// "Development Agreement".
	reProject = regexp.MustCompile(`\b((?:[A-Z][A-Za-z']+\s+){1,3})(Subdivision|Addition|Estates|Crossing|Heights)\b`)
	reDevAgmt = regexp.MustCompile(`Development Agreement\s*\(([^)]{2,40})\)`)

	// "Submitted by: Scott Moore, City Manager"
	reSubmitter = regexp.MustCompile(`Submitted by:\s*([A-Z][A-Za-z.'\s-]{2,40}?),\s*([A-Z][^.\n•|]{2,60}?)(?:\.|\n|•|\||$)`)

	// Leading noise words that reProject's capital-run capture drags in.
	projectStop = map[string]bool{
		"the": true, "a": true, "an": true, "of": true, "for": true,
		"in": true, "at": true, "on": true, "to": true, "and": true,
	}

	// Whole captures that are boilerplate grammar, not project names
	// ("recorded subdivision plat", "upon subdivision of the property").
	projectNoise = map[string]bool{
		"upon": true, "recorded": true, "proposed": true, "said": true,
		"final": true, "preliminary": true, "discretion": true,
		"discretionary": true, "discretion discretionary": true, "any": true,
		"such": true, "within": true, "existing": true, "new": true,
	}
)

// Extractor extracts entities for one city. HomeCity distinguishes the
// city's own transactions from other jurisdictions' figures quoted for
// context (the comparable tag).
type Extractor struct {
	HomeCity string
}

func New(homeCity string) *Extractor { return &Extractor{HomeCity: homeCity} }

// Text extracts every entity from one block of text.
func (e *Extractor) Text(text string) []Entity {
	var out []Entity

	for _, idx := range reMoney.FindAllStringSubmatchIndex(text, -1) {
		raw := text[idx[2]:idx[3]]
		v, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", ""), 64)
		if err != nil || v < 100 {
			continue
		}
		// Two-stage window: dense financial tables carry no context within
		// 300 chars of a cell, but the table's own heading (CIP, TIRZ,
		// taxpayer list) is usually within 1500.
		tag := e.ClassifyMoney(window(text, idx[0], idx[1], 300))
		if tag == TagOther {
			tag = e.ClassifyMoney(window(text, idx[0], idx[1], 1500))
		}
		out = append(out, Entity{
			Kind: "money", Value: "$" + raw,
			Norm: strconv.FormatFloat(v, 'f', 2, 64), Amount: v,
			Tag: tag,
		})
	}

	for _, m := range reAddress.FindAllStringSubmatch(text, -1) {
		full := m[1] + " " + m[2] + " " + m[3]
		out = append(out, Entity{Kind: "address", Value: full, Norm: normalize(full)})
	}

	for _, m := range reHighway.FindAllStringSubmatch(text, -1) {
		prefix := strings.ToUpper(strings.Fields(m[1])[0])
		if prefix == "I" {
			prefix = "IH"
		}
		norm := prefix + " " + m[2]
		out = append(out, Entity{Kind: "highway", Value: m[0], Norm: norm})
	}

	for _, m := range reAcreage.FindAllStringSubmatch(text, -1) {
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil || v <= 0 || v > 100000 {
			continue
		}
		out = append(out, Entity{Kind: "acreage", Value: m[0], Norm: strconv.FormatFloat(v, 'f', 3, 64), Amount: v})
	}

	for _, m := range reCase.FindAllString(text, -1) {
		out = append(out, Entity{Kind: "case", Value: m, Norm: m})
	}

	for _, m := range reParcel.FindAllStringSubmatch(text, -1) {
		out = append(out, Entity{Kind: "parcel", Value: m[0], Norm: m[1]})
	}

	for _, m := range reOrdinance.FindAllStringSubmatch(text, -1) {
		out = append(out, Entity{Kind: "ordinance", Value: m[0], Norm: strings.ToLower(m[1]) + " " + m[2]})
	}

	for _, m := range reProject.FindAllStringSubmatch(text, -1) {
		name := trimProjectName(m[1])
		if name == "" || projectNoise[strings.ToLower(name)] {
			continue
		}
		full := name + " " + m[2]
		out = append(out, Entity{Kind: "project", Value: full, Norm: normalize(full)})
	}
	for _, m := range reDevAgmt.FindAllStringSubmatch(text, -1) {
		out = append(out, Entity{Kind: "project", Value: m[1], Norm: normalize(m[1])})
	}

	for _, m := range reSubmitter.FindAllStringSubmatch(text, -1) {
		name := strings.Join(strings.Fields(m[1]), " ")
		title := strings.TrimSpace(m[2])
		out = append(out, Entity{Kind: "submitter", Value: name + ", " + title, Norm: normalize(name)})
	}

	return out
}

// window returns a slice of text around [start,end), clipped to bounds.
func window(text string, start, end, radius int) string {
	lo, hi := start-radius, end+radius
	if lo < 0 {
		lo = 0
	}
	if hi > len(text) {
		hi = len(text)
	}
	return text[lo:hi]
}

// Money context tags. Rules are ordered most-specific first; the external
// jurisdiction check runs before abatement because comparison tables of
// other cities' deals (the Taylor-Samsung Chapter 380 row) would otherwise
// tag as Manor's own abatement.
const (
	TagSpend      = "spend/contract"
	TagBond       = "bond/CO"
	TagAppraised  = "appraised_value"
	TagComparable = "comparable"
	TagAssessment = "assessment/PID"
	TagAbatement  = "abatement"
	TagParcel     = "parcel_or_id"
	TagOther      = "other"
)

var reCityOf = regexp.MustCompile(`(?i)city of ([a-z]+)`)

// otherCity reports whether the window names a city other than the home
// city. Only the first word of a multi-word city name is compared, since
// the regex captures one word ("city of bay" for Bay City).
func (e *Extractor) otherCity(w string) bool {
	home := strings.ToLower(strings.Fields(e.HomeCity + " x")[0])
	for _, m := range reCityOf.FindAllStringSubmatch(w, -1) {
		if !strings.EqualFold(m[1], home) {
			return true
		}
	}
	return false
}

// ClassifyMoney tags a dollar figure by its surrounding text window.
// Deterministic keyword rules, first match wins; unmatched windows are
// "other" rather than guessed.
func (e *Extractor) ClassifyMoney(w string) string {
	lw := strings.ToLower(w)
	has := func(subs ...string) bool { return containsAny(lw, subs...) }
	switch {
	case has("tcad parcel", "parcel no", "geographic id", "geo id"):
		return TagParcel
	case has("certificates of obligation", "certificate of obligation", "notice of intention to issue",
		"principal amount", "debt service", "maturity date", "revenue bonds", "bond proposition",
		"general obligation"):
		return TagBond
	case has("public improvement district", "service and assessment", "assessment plan",
		"assessment rate", "pid bonds", "the pid"):
		return TagAssessment
	case has("taxable value", "appraised value", "assessed value", "appraisal district",
		"tax increment", "tirz", "captured value", "certified estimate of value",
		"taxpayer", "valuation"):
		return TagAppraised
	case !has("interlocal") && (e.otherCity(w) ||
		has("lead agency", "potential funding sources", "fema")):
		// A figure whose actor is another jurisdiction (a comparison table
		// row, a county plan estimate) is context, not Manor's money.
		return TagComparable
	case has("chapter 380", "380 agreement", "abatement", "tax rebate"):
		return TagAbatement
	case has("contract", "purchase", "not to exceed", "amount of", "award", "bid",
		"change order", "expenditure", "budget", "fee", "cost", "payment",
		"compensation", "interlocal", "grant", "capital improvement"):
		return TagSpend
	default:
		return TagOther
	}
}

// trimProjectName drops leading stop words from a capital-run capture and
// rejects captures that were only stop words ("The Subdivision").
func trimProjectName(s string) string {
	words := strings.Fields(s)
	for len(words) > 0 && projectStop[strings.ToLower(words[0])] {
		words = words[1:]
	}
	if len(words) == 0 {
		return ""
	}
	return strings.Join(words, " ")
}

func normalize(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	fields := strings.Fields(b.String())
	// Canonicalize street-type suffixes and directions so "105 E. Eggleston
	// Street" and "105 East Eggleston St" group together.
	suffix := map[string]string{
		"street": "st", "avenue": "ave", "boulevard": "blvd", "drive": "dr",
		"lane": "ln", "road": "rd", "court": "ct", "circle": "cir",
		"parkway": "pkwy", "trail": "trl", "cove": "cv",
		"east": "e", "west": "w", "north": "n", "south": "s",
	}
	for i, f := range fields {
		if canon, ok := suffix[f]; ok {
			fields[i] = canon
		}
	}
	return strings.Join(fields, " ")
}

// ThreadKey normalizes agenda item text for recurrence grouping: readings of
// the same ordinance and re-listed items get the same key.
func ThreadKey(text string) string {
	s := strings.ToLower(text)
	for _, prefix := range []string{"first reading:", "second reading:", "third reading:", "final reading:"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
	}
	if i := strings.Index(s, "submitted by:"); i > 0 {
		s = s[:i]
	}
	return normalize(s)
}
