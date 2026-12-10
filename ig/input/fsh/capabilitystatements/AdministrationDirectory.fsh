// One mCSD resource type in the own Administration Directory: read by remote Knooppunten through its
// history (component/mcsd), managed through component/mcsdadmin.
RuleSet: AdministrationDirectoryResource(type)
* rest[0].resource[+].type = #{type}
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=].documentation = "Read by other Knooppunten, managed by the mCSD Admin application."
* rest[0].resource[=].versioning = #versioned
* rest[0].resource[=].referencePolicy[+] = #literal
* rest[0].resource[=].referencePolicy[+] = #logical
* rest[0].resource[=] insert Interaction(SHALL, history-type, [[AD-01 to AD-04.]])
* rest[0].resource[=] insert Interaction(SHALL, read, [[AD-M1.]])
* rest[0].resource[=] insert Interaction(SHALL, create, [[AD-M1.]])
* rest[0].resource[=] insert Interaction(SHALL, update, [[AD-M1.]])
* rest[0].resource[=] insert Interaction(SHALL, delete, [[AD-M1.]])
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[AD-M2, AD-M3.]])

Instance: knooppunt-administration-directory
InstanceOf: CapabilityStatement
Title: "Knooppunt mCSD Administration Directory (optional)"
Usage: #definition
* insert RequirementsStatement(KnooppuntAdministrationDirectory, Knooppunt mCSD Administration Directory, [[What the Knooppunt requires of the server that hosts a care organization's mCSD Administration Directory, in an mCSD federation of directories. The GF Care Services Directory IG doesn't use a federation, so this is optional. Other Knooppunten read it, and the mCSD Admin application can manage it. The read requirements also apply to the Root Directory.]])
* rest[0].documentation = """
Requirements GEN-01 to GEN-09 (general.html), AD-01 to AD-07 and AD-M1 to AD-M4 (administration-directory.html). AD-01
to AD-03 and AD-07 can't be expressed in a CapabilityStatement and appear only on those pages.
"""
* insert AdministrationDirectoryResource(Organization)
* rest[0].resource[=] insert SearchParam(SHALL, identifier, http://hl7.org/fhir/SearchParameter/Organization-identifier, token, [[AD-M2.]])
* rest[0].resource[=].documentation = "AD-05, AD-06."
* insert AdministrationDirectoryResource(Endpoint)
* insert AdministrationDirectoryResource(Location)
* insert AdministrationDirectoryResource(HealthcareService)
* insert AdministrationDirectoryResource(PractitionerRole)
* insert AdministrationDirectoryResource(Practitioner)
* rest[0].resource[1].documentation = "AD-M4."
* rest[0].resource[4].documentation = "AD-M4."
