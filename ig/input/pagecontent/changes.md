The requirements per Knooppunt release. A requirement's ID never changes and is never reused: a requirement that is
dropped stays listed, marked withdrawn.

### Unreleased

First version of this IG. It brings together what was spread over `docs/DEPLOYMENT.md`, `docs/INTEGRATION.md` and
`docs/pip-capability-statement.json`, and adds what the Knooppunt relied on without writing it down:

- GEN-01 to GEN-09, QD-01 to QD-17, AD-01 to AD-07, AD-M1 to AD-M4 and PIP-01 to PIP-04.
- The CapabilityStatements per role, the LRZA sync state profile, its CodeSystem and its extension (whose URLs
  `component/lrza` already used).
- The conformance test suite (`test/conformance`) and the HAPI FHIR appendix.
