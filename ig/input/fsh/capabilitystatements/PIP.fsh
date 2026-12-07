// Ported from docs/pip-capability-statement.json.
Instance: knooppunt-pip
InstanceOf: CapabilityStatement
Title: "Knooppunt Policy Information Point (PIP)"
Usage: #definition
* insert RequirementsStatement(KnooppuntPIPServer, [[Knooppunt Policy Information Point (PIP) Server]], [[The required FHIR R4 API capabilities of a FHIR server acting as Policy Information Point (PIP) for the Knooppunt PDP. The PDP calls this API for the information it needs to evaluate authorization policies: patient BSN lookup, implied consent lookup and (optionally) resource content fetch.]])
* version = "0.1.0"
* rest[0].documentation = """
The requirements GEN-01 to GEN-09 (general.html) and PIP-01 to PIP-04 (pip.html). The PIP must be reachable from the
Knooppunt, and only from the Knooppunt. Search results that are paged use Bundle.link with relation 'next' (PIP-02, GEN-02).
When pdp.pip.resourcecontentenabled is true, the server must also support read on every resource type that incoming
requests can target, e.g. Task or Composition (PIP-04). That is not listed per resource type below, because it depends
on the resource types the EHR exposes.
"""
* rest[0].resource[+].type = #Patient
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "PIP-01: the PDP calls `GET Patient/{id}?_elements=identifier` to resolve a Patient id to a BSN. The server supports _elements, so only the identifiers are returned."
* rest[0].resource[=] insert Interaction(SHALL, read, [[PIP-01: read by id with `_elements=identifier`; exactly one identifier with system http://fhir.nl/fhir/NamingSystem/bsn.]])
* rest[0].resource[+].type = #Consent
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "PIP-02/03: the PDP calls `GET Consent?data={type}/{id}` to find the Consents whose provision.data.reference refers to the resource requested."
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[PIP-02: by GET, with paging.]])
* rest[0].resource[=] insert SearchParam(SHALL, data, http://hl7.org/fhir/SearchParameter/Consent-data, reference, [[PIP-02: matches Consent.provision.data.reference. Example: data=Task/12AF22F3-2DE5-47E1-B3CB-B053C8621F84.]])
