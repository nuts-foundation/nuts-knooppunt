Changes to the requirements, per Knooppunt release. IDs don't change and aren't reused. A requirement that is dropped
stays listed, marked as withdrawn.

### Unreleased

The first version of this guide. It replaces the server requirements in `docs/DEPLOYMENT.md`, `docs/INTEGRATION.md`
and `docs/pip-capability-statement.json`, and adds the ones that were never written down.

- Requirements GEN-01 to GEN-06, GEN-08, GEN-09, QD-01 to QD-06, QD-11, QD-13 to QD-17 and PIP-01 to PIP-04. The
  missing numbers were requirements for an mCSD federation of directories, removed before the first release because
  the GF Care Services Directory IG doesn't use one.
- A CapabilityStatement per role.
- The LRZA sync state profile, CodeSystem and extension, at the URLs the Knooppunt already used.
- The conformance test suite and the HAPI FHIR page.
- The Query Directory follows the GF Care Services Directory IG: it is the local copy of the LRZA.
