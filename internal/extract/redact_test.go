package extract

import "testing"

// Every person in these fixtures is invented. The shapes are copied from
// real agendas (Manor, Dripping Springs, Elgin, Forney); the names are not,
// so the test file never republishes the names it exists to remove.
func TestRedactPrivateNames(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{
			"manor applicant and owner are people",
			"located at 100 Example St, Manor, TX. Applicant: Jane Doe Owner: Jane Doe",
			"located at 100 Example St, Manor, TX. Applicant: [name withheld] Owner: [name withheld]",
		},
		{
			"couple as owner",
			"Applicant: Ana Roe and Juan Roe Owner: Ana Roe and Juan Roe",
			"Applicant: [name withheld] Owner: [name withheld]",
		},
		{
			"organizations stay, staff submitter stays",
			"Applicant: Example Engineering, PLLC Owner: Sample Holdings, LP Submitted by: Pat Staffer, Development Services Director",
			"Applicant: Example Engineering, PLLC Owner: Sample Holdings, LP Submitted by: Pat Staffer, Development Services Director",
		},
		{
			"person applicant, company owner",
			"Applicant: Sam Person Owner: Platinum 100 LLC Submitted by: Pat Staffer, Director",
			"Applicant: [name withheld] Owner: Platinum 100 LLC Submitted by: Pat Staffer, Director",
		},
		{
			"company applicant, person owner",
			"Applicant: Acme Surveying & Mapping Owner: Maria Example Lopez",
			"Applicant: Acme Surveying & Mapping Owner: [name withheld]",
		},
		{
			"credential and truncation marker",
			"Applicant: Jane Doe, P.E.,...",
			"Applicant: [name withheld], P.E.,...",
		},
		{
			"dripping springs agent on behalf of owner, outline after",
			"Applicant: Sam Agent on behalf of Alex Owner, Example Brothers Ranch, LLC, property owner. a. Applicant Presentation b. Staff Report",
			"Applicant: [name withheld] on behalf of [name withheld], Example Brothers Ranch, LLC, property owner. a. Applicant Presentation b. Staff Report",
		},
		{
			"person with firm in parentheses",
			"Applicant: Sam Agent (Example Designs) on behalf of Alex Owner (XYZ Enterprises, LLC). a. Applicant Presentation",
			"Applicant: [name withheld] (Example Designs) on behalf of [name withheld] (XYZ Enterprises, LLC). a. Applicant Presentation",
		},
		{
			"middle initial does not end the value",
			"Applicant: John Q. Public a. Presentation",
			"Applicant: [name withheld] a. Presentation",
		},
		{
			"numbered outline",
			"Applicant: Jane Doe 1. Presentation 2. Staff Report",
			"Applicant: [name withheld] 1. Presentation 2. Staff Report",
		},
		{
			"city as applicant",
			"Applicant: City of Example Springs a. Applicant Presentation",
			"Applicant: City of Example Springs a. Applicant Presentation",
		},
		{
			"inline owner of, all caps",
			"RECOMMENDATIONS TO THE CITY COUNCIL ON A ZONING CHANGE SUBMITTED BY JANE DOE, OWNER OF THE PROPERTY LOCATED IN ABS A1",
			"RECOMMENDATIONS TO THE CITY COUNCIL ON A ZONING CHANGE SUBMITTED BY [name withheld], OWNER OF THE PROPERTY LOCATED IN ABS A1",
		},
		{
			"inline owner of, mixed case",
			"an Amendment to the Chapter 380 Grant Agreement to Jane Doe, owner of the property located at 1 Main",
			"an Amendment to the Chapter 380 Grant Agreement to [name withheld], owner of the property located at 1 Main",
		},
		{
			"inline owner is a company",
			"A FINAL PLAT SUBMITTED BY EXAMPLE, SMITH AND JONES, INC. FOR SAMPLE DEVELOPMENT INC., OWNER OF THE PROPERTY",
			"A FINAL PLAT SUBMITTED BY EXAMPLE, SMITH AND JONES, INC. FOR SAMPLE DEVELOPMENT INC., OWNER OF THE PROPERTY",
		},
		{
			"inline person of company",
			"zoning change request submitted by Sam Person of Example Rock LLC, owner of the property located at",
			"zoning change request submitted by [name withheld] of Example Rock LLC, owner of the property located at",
		},
		{
			"agent for an organization",
			"proposed zoning change request from Sam Person for Example New Life Fellowship, the owners of the property",
			"proposed zoning change request from [name withheld] for Example New Life Fellowship, the owners of the property",
		},
		{
			"request by a person of a business",
			"Discuss and consider approval of a request by Sam Person of Shopname to close Main Street",
			"Discuss and consider approval of a request by [name withheld] of Shopname to close Main Street",
		},
		{
			"request from the code is not a person",
			"a variance request from Manor Code of Ordinances, Chapter 10",
			"a variance request from Manor Code of Ordinances, Chapter 10",
		},
		{
			"unsafe building owners",
			"Designation of Unsafe Buildings for property owned by Sam Q Person and Ana K Person (Block 1, Lot 1) a.k.a. 1 Main",
			"Designation of Unsafe Buildings for property owned by [name withheld] (Block 1, Lot 1) a.k.a. 1 Main",
		},
		{
			"owned by a company",
			"property owned by Example Holdings LLC located at",
			"property owned by Example Holdings LLC located at",
		},
		{
			"grant to a person",
			"approve payment of a Building Maintenance Grant to Ana Person for improvement to 1 N. Main Street",
			"approve payment of a Building Maintenance Grant to [name withheld] for improvement to 1 N. Main Street",
		},
		{
			"property owner, name",
			"encroachment at 1 N Main Street from property owner, Sam Person; and authorize the Town Manager",
			"encroachment at 1 N Main Street from property owner, [name withheld]; and authorize the Town Manager",
		},
		{
			"untouched text",
			"Consideration, discussion, and possible action on Water and Wastewater Impact Fees.",
			"Consideration, discussion, and possible action on Water and Wastewater Impact Fees.",
		},
	}
	for _, c := range cases {
		got := RedactPrivateNames(c.in)
		if got != c.want {
			t.Errorf("%s:\n in:   %q\n got:  %q\n want: %q", c.name, c.in, got, c.want)
		}
		if again := RedactPrivateNames(got); again != got {
			t.Errorf("%s: not idempotent: %q", c.name, again)
		}
	}
}
