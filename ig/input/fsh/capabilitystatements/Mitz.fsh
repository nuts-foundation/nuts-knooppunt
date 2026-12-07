// Informative: what the Knooppunt relies on from a national service. Its own IG specifies it; this statement
// only records what the Knooppunt uses, and there are no conformance tests for it.

Instance: knooppunt-mitz
InstanceOf: CapabilityStatement
Title: "Mitz, as used by the Knooppunt (informative)"
Usage: #definition
* insert RequirementsStatement(KnooppuntMitz, Mitz as used by the Knooppunt, [[Informative. What the Knooppunt's Mitz component relies on from Mitz.]])
* rest[0].documentation = "Informative; see national-services.html. Errors carry an OperationOutcome."
* rest[0].resource[+].type = #Subscription
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=] insert Interaction(SHALL, create, [[`POST Subscription`; the response's Location carries the id.]])
