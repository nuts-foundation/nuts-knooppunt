The test suite in `test/conformance` checks a FHIR server against the requirements marked A. Run it before you go
live, and after every server upgrade.

The suite calls your server with the Knooppunt's own client settings, so client-side checks such as the next-link rule
(GEN-02) apply as in production. Each test is named after its requirement: `Test_QD02_AcceptsUnresolvedReference`
checks QD-02.

### Running the suite

You need Go, at the version in `go.mod`, and a checkout of the Knooppunt release you deploy. Then run:

```sh
export KNPT_CONFORMANCE_QUERY_URL=https://fhir.example.com/fhir/query-directory
export KNPT_CONFORMANCE_PIP_URL=https://ehr.example.com/fhir
export KNPT_CONFORMANCE_WRITE=true
go test ./test/conformance/... -v
```

Leave out a URL to skip that role. Most setups only need the Query Directory, and the PIP if you use authorization.

| Variable | Meaning |
|---|---|
| `KNPT_CONFORMANCE_QUERY_URL` | Base URL of the Query Directory, as in the Knooppunt's `mcsd.query.fhirbaseurl` and `lrza.querybaseurl`. |
| `KNPT_CONFORMANCE_ADMIN_URL` | Base URL of your Administration Directory, as in `mcsdadmin.fhirbaseurl`. Only for an mCSD federation. |
| `KNPT_CONFORMANCE_PIP_URL` | Base URL of the Policy Information Point, as in `pdp.pip.url`. |
| `KNPT_CONFORMANCE_WRITE` | Set to `true` to run the tests that write. Most tests do. |
| `KNPT_CONFORMANCE_MCSD_SYNC` | Set to `true` if you enable the mCSD sync (`mcsd.enabled`), to also test the Query Directory requirements it adds. |
| `KNPT_CONFORMANCE_PIP_PATIENT_ID` | If the suite may not write to your PIP: an existing Patient with a BSN, for PIP-01. |
| `KNPT_CONFORMANCE_PIP_CONSENT_DATA` | If the suite may not write to your PIP: a resource (`Type/id`) that Consents refer to, for PIP-02 and GEN-02. |
| `KNPT_CONFORMANCE_PIP_READS` | If the suite may not write to your PIP: a comma-separated list of resources (`Type/id`) that incoming requests target, for PIP-04. |
{: .grid}

> **Run the writing tests against an empty tenant set aside for testing**, never against a directory or EHR in use.
> The suite cleans up after itself with ordinary deletes, but a failed run can leave resources behind, and deleted
> resources stay in the server's history.

Use exactly the base URLs from the Knooppunt's configuration. GEN-02 checks next links against them.

### Reading the results

| Result | Meaning |
|---|---|
| Failed | The server doesn't meet the requirement. For a SHOULD requirement, such as GEN-05 or QD-04, things still work, but less well. |
| Skipped | The role isn't configured, or the test writes and `KNPT_CONFORMANCE_WRITE` isn't set. The message says which. |
{: .grid}

Some tests also log what they see, without passing or failing on it. QD-10 reports what the server does with a
conditional reference that matches nothing ([L11](index.html#current-limitations)), and QD-04 whether placeholders
carry HAPI's marker.

Requirements marked M aren't tested. Check those against your server's documentation and your data.

### In CI

CI runs the suite against `hapiproject/hapi:v8.2.0-2` with the HAPI settings from the Helm chart, once without
partitions and once with each role in its own partition. It uses the image's built-in database, not the chart's
PostgreSQL.

CI also runs two negative controls, to show the tests catch what they're meant to. HAPI on its defaults must fail
QD-02 and QD-07, and HAPI with the Helm settings minus placeholders must fail QD-03.

The suite starts HAPI itself when `KNPT_CONFORMANCE_HAPI` is set:

```sh
KNPT_CONFORMANCE_HAPI=helm go test ./test/conformance/... -v              # the Helm chart's settings
KNPT_CONFORMANCE_HAPI=helm-partitioned go test ./test/conformance/... -v  # the same, with partitions
KNPT_CONFORMANCE_HAPI=defaults go test ./test/conformance/... -run 'Test_QD0[27]_' -v  # negative control
KNPT_CONFORMANCE_HAPI=helm-without-placeholders go test ./test/conformance/... -run 'Test_QD03_' -v  # negative control
```

Set `KNPT_CONFORMANCE_HAPI_IMAGE` to try another HAPI version.

`TestCatalogue` keeps this guide and the suite in step. It reads the requirement tables and fails if a requirement
marked A has no test, or a test has no requirement marked A.
