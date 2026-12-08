// For information only. A national IG specifies this service. This statement records what the Knooppunt uses
// of it, and there are no conformance tests for it.

// A resource type the Knooppunt syncs from the LRZA but doesn't write. Care providers register
// OrganizationAffiliation, their mandate, themselves.
RuleSet: LrzaResource(type)
* rest[0].resource[+].type = #{type}
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[Full sync, `GET {type}?_count=100&_sort=-_lastUpdated`.]])
* rest[0].resource[=] insert Interaction(SHALL, history-type, [[Later syncs, `GET {type}/_history?_count=100&_sort=-_lastUpdated&_since=…`, with nanoseconds in `_since`. R4 doesn't define `_sort` on history.]])

// A resource type the Knooppunt syncs from the LRZA and registers in it on behalf of a tenant.
RuleSet: LrzaWritableResource(type)
* insert LrzaResource({type})
* rest[0].resource[=] insert Interaction(SHALL, create, [[Registration, with Prefer: return=representation.]])
* rest[0].resource[=] insert Interaction(SHALL, update, [[Registration and withdrawal, which is an update. If-Match with the ETag or meta.versionId, and 412 on a stale version. A 409 is treated as 412.]])

Instance: knooppunt-lrza
InstanceOf: CapabilityStatement
Title: "LRZA, as used by the Knooppunt"
Usage: #definition
* insert RequirementsStatement(KnooppuntLRZA, LRZA as used by the Knooppunt, [[For information only. What the Knooppunt expects from the Landelijk Register Zorgaanbieders, which it reads and writes. The GF Care Services Directory IG specifies the LRZA.]])
* rest[0].documentation = "See national-services.html. Next links stay valid for up to 6 hours. A 429 comes with Retry-After."
* insert SystemInteraction(SHALL, transaction, [[Registration, with urn:uuid fullUrls.]])
* insert LrzaWritableResource(Organization)
* insert LrzaWritableResource(Location)
* insert LrzaWritableResource(HealthcareService)
* insert LrzaWritableResource(Endpoint)
* insert LrzaResource(OrganizationAffiliation)
* rest[0].resource[+].type = #Provenance
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=] insert Interaction(SHALL, create, [[The signed Provenance of a registration.]])

