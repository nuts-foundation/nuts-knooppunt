// One mCSD resource type in the own Administration Directory: read by remote Knooppunten through its
// history (component/mcsd), managed through component/mcsdadmin.
RuleSet: AdministrationDirectoryResource(type)
* rest[0].resource[+].type = #{type}
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "Read by remote Knooppunten through the type-level history; managed through the mCSD Admin application (mcsdadmin)."
* rest[0].resource[=].versioning = #versioned
* rest[0].resource[=].referencePolicy[+] = #literal
* rest[0].resource[=].referencePolicy[+] = #logical
* rest[0].resource[=] insert Interaction(SHALL, history-type, [[AD-01: `GET {type}/_history?_count=100&_since=…`, newest first, with Bundle.meta.lastUpdated. AD-02/03/04: entries with fullUrl and a relative request.url, the same fullUrl across versions, only {type}.]])
* rest[0].resource[=] insert Interaction(SHALL, read, [[AD-M1.]])
* rest[0].resource[=] insert Interaction(SHALL, create, [[AD-M1: the response carries the created resource; no Prefer header is sent.]])
* rest[0].resource[=] insert Interaction(SHALL, update, [[AD-M1: the response carries the updated resource.]])
* rest[0].resource[=] insert Interaction(SHALL, delete, [[AD-M1.]])
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[AD-M2: by POST [base]/{type}/_search. AD-M3: `_count`, `_total=accurate` and `_getpagesoffset`.]])

Instance: knooppunt-administration-directory
InstanceOf: CapabilityStatement
Title: "Knooppunt mCSD Administration Directory"
Usage: #definition
* insert RequirementsStatement(KnooppuntAdministrationDirectory, Knooppunt mCSD Administration Directory, [[The requirements the Knooppunt places on the FHIR server that hosts the care organization's own mCSD Administration Directory: remote Knooppunten read it, and the Knooppunt's mCSD Admin application manages it. The read requirements also apply to the Root Directory.]])
* rest[0].documentation = """
The requirements GEN-01 to GEN-09 (general.html) and AD-01 to AD-07, AD-M1 to AD-M4 (administration-directory.html). Remote
Knooppunten read it without authentication (AD-07). Some can't be expressed here: the history is newest first and
`_since` accepts Bundle.meta.lastUpdated back unchanged (AD-01); the history entries carry fullUrl and a relative
request.url, and a delete entry has no resource (AD-02, AD-03).
"""
* insert AdministrationDirectoryResource(Organization)
* rest[0].resource[=] insert SearchParam(SHALL, identifier, http://hl7.org/fhir/SearchParameter/Organization-identifier, token, [[Used by readers and the mCSD Admin application.]])
* rest[0].resource[=].documentation = "AD-05: `GET Organization?_count=100` with paging, to find the parent organizations. AD-06: all Organizations are read on every sync."
* insert AdministrationDirectoryResource(Endpoint)
* insert AdministrationDirectoryResource(Location)
* insert AdministrationDirectoryResource(HealthcareService)
* insert AdministrationDirectoryResource(PractitionerRole)
* insert AdministrationDirectoryResource(Practitioner)
* rest[0].resource[1].documentation = "AD-M4: Endpoint.managingOrganization may be a reference by identifier only."
* rest[0].resource[4].documentation = "AD-M4: PractitionerRole.practitioner may be a reference by identifier only."
