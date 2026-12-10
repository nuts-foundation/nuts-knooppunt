// One mCSD resource type in the Query Directory: written by component/mcsd (conditional on _source) and
// component/lrza (update-as-create with client-assigned ids), read by EHR applications.
RuleSet: QueryDirectoryResource(type)
* rest[0].resource[+].type = #{type}
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "QD-16. Written by the Knooppunt, read by EHR applications."
* rest[0].resource[=].versioning = #versioned
* rest[0].resource[=].updateCreate = true
* rest[0].resource[=].conditionalCreate = false
* rest[0].resource[=].conditionalUpdate = true
* rest[0].resource[=].conditionalDelete = #single
* rest[0].resource[=].referencePolicy[+] = #literal
* rest[0].resource[=] insert Interaction(SHALL, read, [[QD-13.]])
* rest[0].resource[=] insert Interaction(SHALL, create, [[QD-12, with the mCSD sync only.]])
* rest[0].resource[=] insert Interaction(SHALL, update, [[QD-05. QD-08 with the mCSD sync.]])
* rest[0].resource[=] insert Interaction(SHALL, delete, [[QD-11. QD-09 with the mCSD sync.]])
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[GEN-03, QD-03.]])
* rest[0].resource[=] insert SearchParam(SHALL, _source, http://hl7.org/fhir/SearchParameter/Resource-source, uri, [[QD-07 to QD-10, with the mCSD sync only.]])
* rest[0].resource[=] insert SearchParam(SHALL, _id, http://hl7.org/fhir/SearchParameter/Resource-id, token, [[Used by readers.]])
* rest[0].resource[=] insert SearchParam(SHOULD, _lastUpdated, http://hl7.org/fhir/SearchParameter/Resource-lastUpdated, date, [[Used by readers.]])

Instance: knooppunt-query-directory
InstanceOf: CapabilityStatement
Title: "Knooppunt mCSD Query Directory"
Usage: #definition
* insert RequirementsStatement(KnooppuntQueryDirectory, Knooppunt mCSD Query Directory, [[What the Knooppunt requires of the server that hosts the Query Directory, the local copy of the LRZA that the GF Care Services Directory IG calls the local replica. The Knooppunt writes it, and EHR applications search it.]])
* rest[0].documentation = """
Requirements GEN-01 to GEN-09 (general.html) and QD-01 to QD-17 (query-directory.html). Several of them, such as
QD-01 to QD-04, QD-06 and GEN-02, can't be expressed in a CapabilityStatement and appear only on those pages.
"""
* insert SystemInteraction(SHALL, transaction, [[QD-01. QD-08 to QD-10 with the mCSD sync.]])
* insert QueryDirectoryResource(Organization)
* rest[0].resource[=].searchInclude[+] = "Organization:endpoint"
* rest[0].resource[=].searchInclude[+] = "Organization:partof"
* insert QueryDirectoryResource(Endpoint)
* insert QueryDirectoryResource(Location)
* insert QueryDirectoryResource(HealthcareService)
* insert QueryDirectoryResource(OrganizationAffiliation)
* insert QueryDirectoryResource(PractitionerRole)
* rest[0].resource[=].extension[0].valueCode = #SHOULD
* rest[0].resource[=].documentation = "QD-16. Required with the mCSD sync only."
* insert QueryDirectoryResource(Practitioner)
* rest[0].resource[=].extension[0].valueCode = #SHOULD
* rest[0].resource[=].documentation = "QD-16. Required with the mCSD sync only."
* rest[0].resource[+].type = #Basic
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "QD-14. The LRZA sync state."
* rest[0].resource[=].supportedProfile[+] = Canonical(LrzaSyncState)
* rest[0].resource[=].updateCreate = true
* rest[0].resource[=].conditionalDelete = #single
* rest[0].resource[=] insert Interaction(SHALL, read, [[QD-13, QD-14.]])
* rest[0].resource[=] insert Interaction(SHALL, update, [[QD-05, QD-14.]])
* rest[0].resource[=] insert Interaction(SHALL, delete, [[QD-14.]])
* rest[0].resource[=] insert SearchParam(SHALL, code, http://hl7.org/fhir/SearchParameter/Basic-code, token, [[QD-14.]])
