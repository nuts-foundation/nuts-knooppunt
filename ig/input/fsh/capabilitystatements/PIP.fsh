// Ported from docs/pip-capability-statement.json.
Instance: knooppunt-pip
InstanceOf: CapabilityStatement
Title: "Knooppunt Policy Information Point (PIP)"
Usage: #definition
* insert RequirementsStatement(KnooppuntPIPServer, [[Knooppunt Policy Information Point (PIP) Server]], [[What the Knooppunt requires of the FHIR API it reads when it authorizes a request: a patient's BSN, the Consents about a resource, and optionally the resource itself.]])
* version = "0.1.0"
* rest[0].documentation = """
Requirements GEN-01 to GEN-09 (general.html) and PIP-01 to PIP-04 (pip.html). Only the Knooppunt should be able to reach
the PIP. PIP-04 adds a read on every resource type that incoming requests target. Those types depend on the EHR, so they
aren't listed here.
"""
* rest[0].resource[+].type = #Patient
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "PIP-01."
* rest[0].resource[=] insert Interaction(SHALL, read, [[PIP-01.]])
* rest[0].resource[+].type = #Consent
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "PIP-02, PIP-03."
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[PIP-02.]])
* rest[0].resource[=] insert SearchParam(SHALL, data, http://hl7.org/fhir/SearchParameter/Consent-data, reference, [[PIP-02. For example data=Task/12AF22F3-2DE5-47E1-B3CB-B053C8621F84.]])
