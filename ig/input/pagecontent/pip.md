The Policy Information Point (PIP) is a FHIR R4 API, usually of the EHR, that the Knooppunt's PDP calls for the
information it needs to evaluate an authorization policy (`component/pdp/pip.go`). It is called only by the Knooppunt,
and must not be reachable by others. If the EHR has a single FHIR API that also serves as the PIP, the EHR must make sure
by other means that the PIP calls can't be made by anyone else.
[CapabilityStatement: PIP](CapabilityStatement-knooppunt-pip.html), which replaces `docs/pip-capability-statement.json`.

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| PIP-01 | `GET Patient/{id}?_elements=identifier` returns the Patient with exactly one identifier with system `http://fhir.nl/fhir/NamingSystem/bsn`, and with only the elements asked for. | SHALL | A | `component/pdp/pip.go` (`enrichBSN`) |
| PIP-02 | `GET Consent?data={Type}/{id}` returns the Consents whose `provision.data.reference` refers to that resource, with next-link paging (GEN-02). | SHALL | A | `component/pdp/pip.go` (`enrichConsent`) |
| PIP-03 | A Consent the PDP evaluates has one `scope` coding with a code, a `status`, `provision.action`, `provision.type`, and URA identifiers (system `http://fhir.nl/fhir/NamingSystem/ura`, with a value) on `organization` and `provision.actor.reference` ([L3](index.html#current-limitations)). | SHALL | M | `component/pdp/pip.go` (`enrichConsent`) |
| PIP-04 | `GET {Type}/{id}` on every resource type that inbound requests target, answered within 10 s. Only when `pdp.pip.resourcecontentenabled` is true. | SHALL | A | `component/pdp/pip.go` (`enrichResourceContent`) |
{: .grid}

### Notes

- **PIP-01.** A Patient without a BSN, or with more than one, makes the PDP leave the BSN out of the policy input,
  which usually means the request is denied.
- **PIP-02 and PIP-03.** A Consent counts when it is `active`, its `provision.action` includes
  `http://terminology.hl7.org/CodeSystem/consentaction#access`, its `organization` holds the data holder's URA and its
  `provision.actor` the requester's URA. Its single `scope` code and its `provision.type` (permit or deny) are passed to
  the policy. A Consent with more than one scope coding is skipped.
- **PIP-04.** The resource types depend on what the EHR exposes: e.g. Task and Composition for the BgZ and eOverdracht
  use cases.
