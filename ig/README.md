# Knooppunt FHIR server requirements IG

The requirements the Knooppunt places on the FHIR servers a vendor runs for it (the Query Directory and the Policy
Information Point), as a FHIR Implementation Guide. Addressing follows the
[GF Care Services Directory IG](https://minvws.github.io/generiekefuncties-docs/en/csd.html): what isn't in that IG
isn't in this one. Published at
https://nuts-foundation.github.io/nuts-knooppunt/ig/.

- `input/pagecontent/`: the pages, with the requirement tables. `test/conformance` reads these tables
  (`TestCatalogue`): every requirement marked **A** needs a test named `Test_<ID>_…`.
- `input/fsh/`: the CapabilityStatement per role, and the LRZA sync state profile, CodeSystem and extension.

Build it with Docker:

```sh
scripts/build-ig.sh        # from the repository root; the result is in ig/output/
```

The script lives outside `ig/` because the IG Publisher refuses scripts in the IG's root folder. CI builds the IG on
every pull request that touches `ig/` (`.github/workflows/ig.yaml`) and fails on SUSHI errors and IG Publisher QA errors.

When you change a requirement, update `input/pagecontent/changes.md`, and the conformance suite if its **Test**
column is **A**.

## Writing

Keep the pages short and plain. Vendors read them to decide what to configure.

- **Requirements.** One sentence per table row, in the form "The server SHALL …" or "… SHOULD …", at most about 25
  words. Leave the reason out of the table.
- **Notes.** Put the reason under a `#### <ID>` heading below the table, in one or two short paragraphs. Skip the note
  if it would only repeat the requirement.
- **Colons and brackets.** Use at most one colon per paragraph; use a full stop instead. Use brackets only for
  abbreviations and short references. File paths and function names belong in the Source column.
- **Subject.** Write "the server" in requirements and "you" when telling the reader what to do. Write "the Knooppunt"
  only when its own behaviour is the point.
- **Avoid** chains of "so", hedges like "itself" and "yet", and stock phrases. Say "for information only" once per
  page, not per item.
- **Don't change** IDs, the five table columns, the SHALL/SHOULD level or the A/M marking without updating the
  conformance suite. `TestCatalogue` checks them.
