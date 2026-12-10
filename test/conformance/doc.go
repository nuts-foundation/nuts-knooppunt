// Package conformance checks a FHIR server against the requirements the Knooppunt places on it, as listed
// in the Knooppunt FHIR server requirements IG (ig/ in this repository). Each test is named after the
// requirement it checks: Test_QD02_… checks QD-02.
//
// The tests call the server through the same client configuration the Knooppunt uses for that role
// (lib/fhirutil), so client-side rules such as the next-link check (GEN-02) and the response size limit
// (GEN-06) apply as they do in production.
//
// Point the suite at a server with environment variables; a test whose role isn't configured is skipped:
//
//	KNPT_CONFORMANCE_QUERY_URL   FHIR base URL of the mCSD Query Directory
//	KNPT_CONFORMANCE_ADMIN_URL   FHIR base URL of the own mCSD Administration Directory
//	KNPT_CONFORMANCE_PIP_URL     FHIR base URL of the Policy Information Point
//	KNPT_CONFORMANCE_WRITE=true  allow the tests that write (most of them). Use an empty, dedicated tenant.
//	KNPT_CONFORMANCE_MCSD_SYNC=true  also run the tests for the optional mCSD sync (mcsd.enabled)
//
// Then run:
//
//	go test ./test/conformance/... -v
//
// See ig/input/pagecontent/conformance-testing.md for all options.
package conformance
