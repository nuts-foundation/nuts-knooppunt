The local mCSD Query Directory holds the addressing data the Knooppunt synchronizes: from the LRZA (`component/lrza`)
and from the mCSD Administration Directories it discovers (`component/mcsd`). The EHR applications of the care
organization read it. [CapabilityStatement: Query Directory](CapabilityStatement-knooppunt-query-directory.html).

The two sync components write differently:

- **The LRZA sync** writes each page of the LRZA's results (up to 100 resources) as one transaction of `PUT Type/<id>`
  entries. The id is a name-based UUID derived from the LRZA URL of the resource, and references are rewritten to
  those ids. A resource therefore often references one that only arrives in a later page or a later sync.
- **The mCSD sync** writes all changes of one Administration Directory as one transaction of conditional updates and
  deletes on `_source` (`PUT Type?_source=<source URL>`), with every reference rewritten to a conditional reference
  `Type?_source=<source URL>`. The server assigns the ids.

### Requirements

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| QD-01 | A transaction (`POST [base]` with a transaction Bundle) is all-or-nothing. The response has one entry per request entry, **in request order**, each with `response.status`. | SHALL | A | `component/lrza/component.go` (`tallyTransactionResult`), `component/mcsd/component.go` |
| QD-02 | A literal reference to a resource that doesn't exist yet is **accepted on write**. | SHALL | A | `component/lrza/component.go` (`searchPageSize`) |
| QD-03 | Such a reference becomes searchable, through `_include` and chained search, once its target is written, without writing the referring resource again. | SHALL | A | `component/lrza/component.go` (`searchPageSize`) |
| QD-04 | Readers can tell an incomplete (placeholder) resource apart from a complete one. A placeholder never matches a search on an element the profile requires. | SHOULD | A | [Placeholder resources](#placeholder-resources) |
| QD-05 | Update-as-create with a client-assigned id: `PUT Type/<uuid>` of a resource that doesn't exist creates it, with status 201. | SHALL | A | `component/lrza/component.go` (`appendTransactionEntry`, `localID`) |
| QD-06 | The Knooppunt's client-assigned ids don't collide with ids elsewhere on the server. A server where client-assigned ids are unique server-wide, across partitions too (as on HAPI FHIR), can therefore host only one Query Directory that syncs a given LRZA ([L13](index.html#current-limitations)). | SHALL | M | `component/lrza/component.go` (`localID`) |
| QD-07 | `meta.source` is stored exactly as sent and is searchable with `_source`. | SHALL | A | `component/mcsd/updater.go`, `component/lrza/component.go` (`setResourceSource`) |
| QD-08 | A conditional update `PUT Type?_source=…` inside a transaction: without a match it creates the resource with a server-assigned id, with one match it updates that resource. | SHALL | A | `component/mcsd/updater.go` (`buildUpdateTransaction`) |
| QD-09 | A conditional delete `DELETE Type?_source=…` inside a transaction. Without a match it succeeds (2xx), so the transaction doesn't fail. | SHALL | A | `component/mcsd/updater.go` (`buildUpdateTransaction`) |
| QD-10 | A conditional reference `Type?_source=…` inside a transaction resolves to the matching resource: one that exists, or one the same transaction creates, in an earlier or a later entry. What happens without a match is not yet a requirement (see [L11](index.html#current-limitations)). | SHALL | A | `component/mcsd/updater.go` (`convertReferencesRecursive`) |
| QD-11 | `DELETE Type/<id>` of a resource that doesn't exist returns a 2xx (200 with an OperationOutcome, or 204), also inside a transaction. | SHALL | A | `component/lrza/component.go` (`tallyTransactionResult`) |
| QD-12 | Server-assigned ids are supported: a create, or a conditional update without a match, gets an id from the server. | SHALL | A | `component/mcsd/updater.go` |
| QD-13 | A read of a deleted resource returns 410 and a read of an unknown one 404. The Knooppunt takes both as "absent". | SHALL | A | `component/lrza/syncstate.go` (`loadSyncedUpTo`) |
| QD-14 | `Basic` with the [LRZA sync state profile](StructureDefinition-lrza-sync-state.html) is accepted: its code, its `valueInstant` extension (stored to at least millisecond precision) and its `meta.source`. `DELETE Basic?code=…` deletes it. | SHALL | A | `component/lrza/syncstate.go` |
| QD-15 | A transaction of 100 entries completes within 30 s, the LRZA sync's header timeout. The mCSD sync writes up to 1000 entries in one transaction, without a timeout yet ([L7](index.html#current-limitations)). | SHOULD | M | `component/lrza/component.go` (`newTransport`), `component/mcsd/component.go` (`maxUpdateEntries`) |
| QD-16 | The resource types Organization, Endpoint, Location, HealthcareService, PractitionerRole, Practitioner, OrganizationAffiliation and Basic are supported. | SHALL | A | `component/mcsd/component.go`, `component/lrza/component.go` (`resourceTypes`) |
| QD-17 | Profiles aren't enforced on write, or the [GF Care Services Directory profiles](https://build.fhir.org/ig/minvws/generiekefuncties-docs/branches/1.0.0/en/csd.html) are loaded: the Knooppunt copies the resources as the source directory publishes them. | SHALL | M | `component/lrza`, `component/mcsd` |
{: .grid}

### Notes

- **QD-01.** The Knooppunt correlates each response entry with the request at the same index, and counts creates,
  updates and deletes from it. A failed transaction fails the sync run; the next run writes the same changes again.
  Every write is idempotent, so that is safe.
- **QD-02 and QD-03.** Organization and Endpoint reference each other, and the LRZA sync writes per page, so a reference
  to a resource that isn't there yet is normal. A server that rejects such a write fails the sync; a server that
  accepts it but never indexes the reference makes `Organization?_include=Organization:endpoint` miss the Endpoint
  for good.
- **QD-05 and QD-06.** The Knooppunt's ids are UUIDs (version 5) of the resource's LRZA URL. A server that only allows
  client-assigned ids that aren't purely numeric accepts them. Because the id depends only on the LRZA URL, two Query
  Directories that sync the same LRZA get the same ids: on a server with server-wide ids the second one's writes fail
  (HAPI FHIR 8.2.0-2 answers 409). The LRZA's own ids don't collide with them, so a mock LRZA can share the server.
- **QD-09.** A delete in the source directory of a resource the Knooppunt never copied (it was created and deleted
  between two syncs) leads to a conditional delete without a match.
- **QD-10.** The mCSD sync writes an Organization and the Endpoints it references in the same transaction, the
  Organization first, so a conditional reference often resolves to a resource a later entry of the transaction
  creates.
- **QD-14.** The Knooppunt writes the time with nanosecond precision. A server that keeps milliseconds only makes the
  next sync start up to a millisecond earlier, so it reads a few changes again. That is harmless.

### Placeholder resources

Because the Query Directory receives resources before the resources they reference (QD-02, QD-03), a server may create
a *placeholder* for a missing target, which the target's own write later fills in. HAPI FHIR does so (see
[HAPI](hapi.html)). A HAPI placeholder has only an id and this extension:

```json
{
  "resourceType": "Endpoint",
  "id": "4bb9f06f-224b-5550-91fa-babfe9bb7d70",
  "extension": [
    {
      "url": "http://hapifhir.io/fhir/StructureDefinition/resource-placeholder",
      "valueBoolean": true
    }
  ]
}
```

Normally a placeholder exists only during a synchronization run. It stays when a reference points at a resource the
source directory doesn't publish. Applications reading the Query Directory should therefore not assume every resource
is complete:

- **Ignore resources carrying the extension above.** This applies in particular to resources returned through
  `_include`, or read by following a reference, which can be placeholders.
- **Search on elements the profile requires** where you can, e.g. `Endpoint?status=active` or
  `Organization?identifier=<system>|<value>`. A placeholder has none of them, so it never matches. Note that
  `:missing` searches don't find placeholders, because HAPI FHIR doesn't index missing elements by default.
- **Ignore the LRZA sync state**: the `Basic` resource with code
  `http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-state` ([profile](StructureDefinition-lrza-sync-state.html)).

Because a placeholder already exists when its target arrives, the Knooppunt's synchronization report counts that write
as `updated` rather than `created`.

### Resetting the LRZA sync

- The **first sync** into an empty Query Directory is a full sync. **Later syncs**, also after a restart, read only the
  changes since then, including deletions. The Knooppunt keeps track of this in the sync state.
- **To force a full sync**, delete the sync state:
  `DELETE [base]/Basic?code=http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-state`. Do the same when
  syncs fail because the saved time is invalid.
- A full sync doesn't remove resources that were deleted from the LRZA before. For that, delete all resources in the
  Query Directory, including the sync state (otherwise the next sync only reads the changes since the saved time).
