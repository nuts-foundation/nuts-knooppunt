// One mCSD resource type in the Query Directory: written by component/mcsd (conditional on _source) and
// component/lrza (update-as-create with client-assigned ids), read by EHR applications.
RuleSet: QueryDirectoryResource(type)
* rest[0].resource[+].type = #{type}
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "QD-16. Written by the mCSD and LRZA sync; read by the applications that use the Query Directory."
* rest[0].resource[=].versioning = #versioned
* rest[0].resource[=].updateCreate = true
* rest[0].resource[=].conditionalCreate = false
* rest[0].resource[=].conditionalUpdate = true
* rest[0].resource[=].conditionalDelete = #single
* rest[0].resource[=].referencePolicy[+] = #literal
* rest[0].resource[=] insert Interaction(SHALL, read, [[QD-13: 404 for an unknown, 410 for a deleted resource. Used by readers following a reference.]])
* rest[0].resource[=] insert Interaction(SHALL, create, [[QD-12: server-assigned ids.]])
* rest[0].resource[=] insert Interaction(SHALL, update, [[QD-05: update-as-create with a client-assigned UUID returns 201. QD-08: conditional update `PUT {type}?_source=…` inside a transaction.]])
* rest[0].resource[=] insert Interaction(SHALL, delete, [[QD-09: conditional delete `DELETE {type}?_source=…` inside a transaction. QD-11: deleting a missing resource returns 2xx.]])
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[GEN-03: by GET. QD-03: references written before their target are found through _include and chained search once the target is written.]])
* rest[0].resource[=] insert SearchParam(SHALL, _source, http://hl7.org/fhir/SearchParameter/Resource-source, uri, [[QD-07: meta.source as sent. Used for conditional updates, deletes and references.]])
* rest[0].resource[=] insert SearchParam(SHALL, _id, http://hl7.org/fhir/SearchParameter/Resource-id, token, [[Used by readers.]])
* rest[0].resource[=] insert SearchParam(SHOULD, _lastUpdated, http://hl7.org/fhir/SearchParameter/Resource-lastUpdated, date, [[Used by readers.]])

Instance: knooppunt-query-directory
InstanceOf: CapabilityStatement
Title: "Knooppunt mCSD Query Directory"
Usage: #definition
* insert RequirementsStatement(KnooppuntQueryDirectory, Knooppunt mCSD Query Directory, [[The requirements the Knooppunt places on the FHIR server that hosts the local mCSD Query Directory. The Knooppunt's mCSD and LRZA components write it; the EHR applications read it.]])
* rest[0].documentation = """
The requirements GEN-01 to GEN-09 (general.html) and QD-01 to QD-17 (query-directory.html). Some can't be expressed here:
a transaction is all-or-nothing and answers in request order (QD-01); literal references to resources that don't exist yet
are accepted on write (QD-02) and become searchable once the target is written (QD-03); placeholders are distinguishable
(QD-04); client-assigned ids are unique server-wide (QD-06); next links start with the base URL the Knooppunt uses (GEN-02).
"""
* insert SystemInteraction(SHALL, transaction, [[QD-01: POST [base] with a transaction Bundle, all-or-nothing, one response entry per request entry in request order. QD-08/09/10: conditional updates, deletes and references on _source inside it.]])
* insert QueryDirectoryResource(Organization)
* rest[0].resource[=].searchInclude[+] = "Organization:endpoint"
* rest[0].resource[=].searchInclude[+] = "Organization:partof"
* insert QueryDirectoryResource(Endpoint)
* insert QueryDirectoryResource(Location)
* insert QueryDirectoryResource(HealthcareService)
* insert QueryDirectoryResource(PractitionerRole)
* insert QueryDirectoryResource(Practitioner)
* insert QueryDirectoryResource(OrganizationAffiliation)
* rest[0].resource[+].type = #Basic
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "QD-14: the LRZA sync state, which survives a restart of the Knooppunt."
* rest[0].resource[=].supportedProfile[+] = Canonical(LrzaSyncState)
* rest[0].resource[=].updateCreate = true
* rest[0].resource[=].conditionalDelete = #single
* rest[0].resource[=] insert Interaction(SHALL, read, [[QD-14: read of the sync state; 404 or 410 means none is saved.]])
* rest[0].resource[=] insert Interaction(SHALL, update, [[QD-14: the sync state is written by update-as-create with a client-assigned id.]])
* rest[0].resource[=] insert Interaction(SHALL, delete, [[QD-14: `DELETE Basic?code=…|sync-state` forces a full sync.]])
* rest[0].resource[=] insert SearchParam(SHALL, code, http://hl7.org/fhir/SearchParameter/Basic-code, token, [[QD-14: for the conditional delete of the sync state.]])
