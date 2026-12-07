The Knooppunt repository has a conformance test suite (`test/conformance`) that checks a FHIR server against the
requirements marked **A** in this IG. Run it against your own server before you put it behind a Knooppunt, and again
after upgrading the server.

The suite calls the server through the same client configuration the Knooppunt uses for that role (`lib/fhirutil`), so
client-side rules such as the next-link check (GEN-02) and the response size limit (GEN-06) apply as in production.
Each test is named after the requirement it checks: `Test_QD02_AcceptsUnresolvedReference` checks QD-02.

### Running it

You need Go (the version in the repository's `go.mod`) and a checkout of the Knooppunt repository at the release you
deploy. Then point the suite at your servers:

```sh
export KNPT_CONFORMANCE_QUERY_URL=https://fhir.example.com/fhir/query-directory
export KNPT_CONFORMANCE_ADMIN_URL=https://fhir.example.com/fhir/admin-directory
export KNPT_CONFORMANCE_PIP_URL=https://ehr.example.com/fhir
export KNPT_CONFORMANCE_WRITE=true
go test ./test/conformance/... -v
```

A role whose URL isn't set is skipped, so you can test one role at a time.

| Variable | Meaning |
|---|---|
| `KNPT_CONFORMANCE_QUERY_URL` | FHIR base URL of the mCSD Query Directory, as configured in the Knooppunt (`mcsd.query.fhirbaseurl`, `lrza.querybaseurl`). |
| `KNPT_CONFORMANCE_ADMIN_URL` | FHIR base URL of the own mCSD Administration Directory (`mcsdadmin.fhirbaseurl`). |
| `KNPT_CONFORMANCE_PIP_URL` | FHIR base URL of the Policy Information Point (`pdp.pip.url`). |
| `KNPT_CONFORMANCE_WRITE` | `true` allows the tests that write. Most tests write; without it they are skipped. |
| `KNPT_CONFORMANCE_PIP_PATIENT_ID` | For a PIP you don't let the suite write to: an existing Patient with a BSN (PIP-01). |
| `KNPT_CONFORMANCE_PIP_CONSENT_DATA` | For a PIP you don't let the suite write to: a resource (`Type/id`) that Consents refer to (PIP-02, GEN-02). |
| `KNPT_CONFORMANCE_PIP_READS` | For a PIP you don't let the suite write to: resources (`Type/id`, comma-separated) that inbound requests target (PIP-04). |
{: .grid}

> **Point the writing tests at an empty, dedicated tenant**, never at a directory or EHR in use. The suite writes
> resources with unique ids and identifiers, and deletes them afterwards with plain deletes (no `$expunge`), but a
> failed run can leave resources behind, and deletes stay in the server's history.

Use the same base URL the Knooppunt will use, character for character: GEN-02 checks that the server's next
links start with it.

### Reading the result

- A **failed** test means the server doesn't meet that requirement. A failed test of a **SHOULD** requirement (GEN-05,
  QD-04) means the Knooppunt works, but less well.
- A **skipped** test wasn't run: its role isn't configured, or it writes and `KNPT_CONFORMANCE_WRITE` isn't set. The
  skip message says which.
- Some tests report what they observe without failing, marked "informative" in the output:
  `Test_QD10_ConditionalReferenceBySource/no_target` reports what the server does with a conditional reference that
  matches nothing ([L11](index.html#current-limitations)), and QD-04 whether placeholders carry HAPI's marker extension.
- Requirements marked **M** aren't tested: check them against the server's documentation and your data.

### In the Knooppunt's CI

CI runs the suite against `hapiproject/hapi:v8.2.0-2` with exactly the HAPI settings the Helm chart ships
(`fhir.configExtra` in `helm/nuts-knooppunt/values.yaml`), once unpartitioned and once with each role in its own
partition. It uses the image's embedded database rather than the chart's PostgreSQL. It also runs two negative
controls, to show that tests detect a server without the setting they are about: HAPI on its own defaults must fail
QD-02 and QD-07, and HAPI with the Helm settings but without placeholders must fail QD-03. The suite starts HAPI itself
when `KNPT_CONFORMANCE_HAPI` is set:

```sh
KNPT_CONFORMANCE_HAPI=helm go test ./test/conformance/... -v              # the Helm chart's settings
KNPT_CONFORMANCE_HAPI=helm-partitioned go test ./test/conformance/... -v  # the same, partitioned
KNPT_CONFORMANCE_HAPI=defaults go test ./test/conformance/... -run 'Test_QD0[27]_' -v  # negative control
KNPT_CONFORMANCE_HAPI=helm-without-placeholders go test ./test/conformance/... -run 'Test_QD03_' -v  # negative control
```

`KNPT_CONFORMANCE_HAPI_IMAGE` overrides the image, e.g. to try a new HAPI version.

`TestCatalogue` keeps this IG and the suite in step: it reads the requirement tables of these pages and fails when a
requirement marked **A** has no test, or a test refers to a requirement that isn't marked **A**.
