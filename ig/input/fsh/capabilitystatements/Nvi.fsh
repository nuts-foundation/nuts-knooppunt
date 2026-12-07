// Informative: what the Knooppunt relies on from a national service. Its own IG specifies it; this statement
// only records what the Knooppunt uses, and there are no conformance tests for it.

Instance: knooppunt-nvi
InstanceOf: CapabilityStatement
Title: "NVI, as used by the Knooppunt (informative)"
Usage: #definition
* insert RequirementsStatement(KnooppuntNVI, NVI as used by the Knooppunt, [[Informative. What the Knooppunt's NVI component relies on from the Nationale Verwijsindex.]])
* rest[0].documentation = "Informative; see national-services.html. Searches by GET only; no paging (a next link becomes a 422 to the caller)."
* insert SystemInteraction(SHALL, transaction, [[A transaction of List resources.]])
* rest[0].resource[+].type = #List
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[`GET List?subject:identifier=…&source:identifier=…&code=…`.]])
* rest[0].resource[=] insert Interaction(SHALL, delete, [[Delete by search parameters.]])

