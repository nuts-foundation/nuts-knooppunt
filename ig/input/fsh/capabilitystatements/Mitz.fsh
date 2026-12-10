// For information only. A national IG specifies this service. This statement records what the Knooppunt uses
// of it, and there are no conformance tests for it.

Instance: knooppunt-mitz
InstanceOf: CapabilityStatement
Title: "Mitz, as used by the Knooppunt"
Usage: #definition
* insert RequirementsStatement(KnooppuntMitz, Mitz as used by the Knooppunt, [[For information only. What the Knooppunt expects from Mitz.]])
* rest[0].documentation = "See national-services.html. Errors come with an OperationOutcome."
* rest[0].resource[+].type = #Subscription
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=] insert Interaction(SHALL, create, [[`POST Subscription`. The response's Location holds the new id.]])
