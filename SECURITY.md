# Security and privacy reports

## Reporting a problem privately

Use GitHub's private reporting: the **Security** tab of this repository,
then **Report a vulnerability**. Only the maintainer sees the report. Please
do not open a public issue for anything below.

Report privately if you find:

- A security problem in CivicWatch itself, such as a way for a crafted
  agenda, packet, or portal response to run code or write outside the
  working directory, or a way for the local `serve` UI to be reached or
  abused from another machine.
- A credential, token, or other secret anywhere in the repository or its
  history.
- **Your own name, or someone else's private information, in a committed
  report.** Reports under `reports/` withhold the names of private
  individuals such as applicants and property owners, but the redaction is
  a heuristic and can miss a name written in an unusual way. Tell us the
  file and the line; please do not quote the name in a public issue.

## What to expect

This is a volunteer, public-good project with one maintainer. Expect an
acknowledgement within a week. Privacy reports about a committed report
are handled first: the fix is a redaction rule plus regenerated reports.

## Scope

CivicWatch only reads public meeting records that cities publish on their
own portals. Questions about what a city published, or requests to change
the source record, belong with that city's clerk; CivicWatch can withhold a
name from its own reports but cannot change the public record.

## Supported versions

Only the latest release and `main` receive fixes.
