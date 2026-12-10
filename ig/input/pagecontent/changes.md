Changes to the requirements, per Knooppunt release. IDs don't change and aren't reused. A requirement that is dropped
stays listed, marked as withdrawn.

### Unreleased

The first version of this guide. It replaces the server requirements in `docs/DEPLOYMENT.md`, `docs/INTEGRATION.md`
and `docs/pip-capability-statement.json`, and adds the ones that were never written down.

- Requirements GEN-01 to GEN-09, QD-01 to QD-17, AD-01 to AD-07, AD-M1 to AD-M4 and PIP-01 to PIP-04.
- A CapabilityStatement per role.
- The LRZA sync state profile, CodeSystem and extension, at the URLs the Knooppunt already used.
- The conformance test suite and the HAPI FHIR page.
- The roles follow the GF Care Services Directory IG 1.0. The Query Directory is the local copy of the LRZA. The
  Administration Directory, and the Query Directory requirements of the mCSD sync, are optional.
