// Informative: what the Knooppunt relies on from a national service. Its own IG specifies it; this statement
// only records what the Knooppunt uses, and there are no conformance tests for it.

// A resource type the Knooppunt syncs from the LRZA but doesn't write (OrganizationAffiliation: the care
// provider registers the mandate itself).
RuleSet: LrzaResource(type)
* rest[0].resource[+].type = #{type}
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=] insert Interaction(SHALL, search-type, [[Full sync: `GET {type}?_count=100&_sort=-_lastUpdated`.]])
* rest[0].resource[=] insert Interaction(SHALL, history-type, [[Incremental sync: `GET {type}/_history?_count=100&_sort=-_lastUpdated&_since=…`, with `_since` in RFC 3339 with nanoseconds. `_sort` isn't an R4 history parameter.]])

// A resource type the Knooppunt syncs from the LRZA and registers in it on behalf of a tenant.
RuleSet: LrzaWritableResource(type)
* insert LrzaResource({type})
* rest[0].resource[=] insert Interaction(SHALL, create, [[Registration, with Prefer: return=representation.]])
* rest[0].resource[=] insert Interaction(SHALL, update, [[Registration and withdrawal (by update, not delete): If-Match on the ETag or meta.versionId; a stale version gives 412 (the Knooppunt maps a 409 to 412).]])

Instance: knooppunt-lrza
InstanceOf: CapabilityStatement
Title: "LRZA, as used by the Knooppunt (informative)"
Usage: #definition
* insert RequirementsStatement(KnooppuntLRZA, LRZA as used by the Knooppunt, [[Informative. What the Knooppunt's LRZA component relies on from the Landelijk Register Zorgaanbieders: the sync reads it, the registration proxy writes it. The GF Care Services Directory IG specifies the LRZA.]])
* rest[0].documentation = "Informative; see national-services.html. Next links stay valid for the whole feed, up to 6 hours. A 429 carries Retry-After."
* insert SystemInteraction(SHALL, transaction, [[Registration: a transaction with urn:uuid fullUrls.]])
* insert LrzaWritableResource(Organization)
* insert LrzaWritableResource(Location)
* insert LrzaWritableResource(HealthcareService)
* insert LrzaWritableResource(Endpoint)
* insert LrzaResource(OrganizationAffiliation)
* rest[0].resource[+].type = #Provenance
* rest[0].resource[=] insert Expectation(SHALL)
* rest[0].resource[=] insert Interaction(SHALL, create, [[The signed Provenance of a registration.]])

