The Policy Information Point (PIP) is a FHIR API, usually the EHR's, that the Knooppunt reads to decide whether to
allow a request. Nobody else should be able to make these calls, also if your EHR uses one FHIR API for everything. See the [PIP CapabilityStatement](CapabilityStatement-knooppunt-pip.html).

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| PIP-01 | `GET Patient/{id}?_elements=identifier` SHALL return the Patient's identifiers only, with exactly one BSN. | SHALL | A | `component/pdp/pip.go` (`enrichBSN`) |
| PIP-02 | `GET Consent?data={Type}/{id}` SHALL return the Consents about that resource, with next-link paging. | SHALL | A | `component/pdp/pip.go` (`enrichConsent`) |
| PIP-03 | Each Consent SHALL have the elements listed below. | SHALL | M | `component/pdp/pip.go` (`enrichConsent`) |
| PIP-04 | The server SHALL answer `GET {Type}/{id}` within 10 seconds for every resource type that incoming requests target. | SHALL | A | `component/pdp/pip.go` (`enrichResourceContent`) |
{: .grid}

### Notes

#### PIP-01

The BSN is the identifier with system `http://fhir.nl/fhir/NamingSystem/bsn`. Without exactly one, the policy is
evaluated without a BSN, and the request is usually denied.

#### PIP-02

"About that resource" means `provision.data.reference` refers to it. Paging follows [GEN-02](general.html#gen-02).

#### PIP-03

A Consent needs:

- exactly one `scope` coding, with a code;
- a `status`;
- `provision.action` and `provision.type`;
- URA identifiers, with system `http://fhir.nl/fhir/NamingSystem/ura` and a value, on `organization` and on
  `provision.actor.reference`.

A Consent counts when it is `active`, its action includes
`http://terminology.hl7.org/CodeSystem/consentaction#access`, `organization` holds the data holder's URA and
`provision.actor` the requester's URA. Its scope code and its type (permit or deny) then go into the policy. A Consent
with more than one scope coding is skipped. A Consent without `provision`, or an identifier without a value, makes the
check fail today ([L3](index.html#current-limitations)).

#### PIP-04

This applies only when `pdp.pip.resourcecontentenabled` is on. Which resource types you need depends on what your EHR
exposes, for example Task and Composition for BgZ and eOverdracht.
