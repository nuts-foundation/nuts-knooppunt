# Knooppunt FHIR server requirements IG

The requirements the Knooppunt places on the FHIR servers it calls (the mCSD Query Directory, the own mCSD
Administration Directory and the Policy Information Point), as a FHIR Implementation Guide. Published at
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
