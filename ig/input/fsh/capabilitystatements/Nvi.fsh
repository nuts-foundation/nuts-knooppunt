// For information only. A national IG specifies this service. This statement records what the Knooppunt uses
// of it, and there are no conformance tests for it.

Instance: knooppunt-nvi
InstanceOf: CapabilityStatement
Title: "NVI, as used by the Knooppunt"
Usage: #definition
* insert RequirementsStatement(KnooppuntNVI, NVI as used by the Knooppunt, [[For information only. What the Knooppunt expects from the Nationale Verwijsindex.]])
* rest[0].documentation = "See national-services.html. Search by GET only, without paging. The Knooppunt answers a next link with 422."
* insert SystemInteraction(SHALL, transaction, [[A transaction of List resources.]])
* rest[0].resource[+].type = #List
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[`GET List?subject:identifier=…&source:identifier=…&code=…`.]])
* rest[0].resource[=] insert Interaction(SHALL, delete, [[Delete by search parameters.]])

