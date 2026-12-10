The Query Directory is the local copy of the LRZA that your EHR applications search. The GF Care Services Directory IG
calls it the local replica, and requires that searches go to it rather than to the LRZA. See the
[Query Directory CapabilityStatement](CapabilityStatement-knooppunt-query-directory.html).

The LRZA sync fills it. It writes each page of up to 100 LRZA resources as one transaction of `PUT Type/<id>` and
`DELETE Type/<id>` entries, with ids it derives itself.

If you also enable the optional mCSD sync, which copies data from a federation of
[Administration Directories](administration-directory.html), it writes to the same Query Directory in another way. It
sends one transaction per directory, of conditional updates and deletes on `_source`, and lets the server assign the
ids. That needs the second table below.

### Requirements

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| QD-01 | The server SHALL process a transaction all-or-nothing, and SHALL answer with one entry per request entry, in request order. | SHALL | A | `component/lrza/component.go` (`tallyTransactionResult`), `component/mcsd/component.go` |
| QD-02 | The server SHALL accept a literal reference to a resource that doesn't exist yet. | SHALL | A | `component/lrza/component.go` (`searchPageSize`) |
| QD-03 | Once the target of such a reference is written, the server SHALL find the reference through `_include` and chained search. | SHALL | A | `component/lrza/component.go` (`searchPageSize`) |
| QD-04 | Readers SHOULD be able to tell a placeholder resource from a complete one, and a placeholder SHOULD NOT match a search on a required element. | SHOULD | A | [Placeholder resources](#placeholder-resources) |
| QD-05 | The server SHALL create a resource on `PUT Type/<uuid>` when it doesn't exist, and answer 201. | SHALL | A | `component/lrza/component.go` (`appendTransactionEntry`, `localID`) |
| QD-06 | Client-assigned ids SHALL NOT collide with ids elsewhere on the server. | SHALL | M | `component/lrza/component.go` (`localID`) |
| QD-11 | The server SHALL answer a delete of a resource that doesn't exist with a 2xx status, in a transaction too. | SHALL | A | `component/lrza/component.go` (`tallyTransactionResult`) |
| QD-13 | The server SHALL answer a read of a deleted resource with 410 and of an unknown resource with 404. | SHALL | A | `component/lrza/syncstate.go` (`loadSyncedUpTo`) |
| QD-14 | The server SHALL store the [LRZA sync state](StructureDefinition-lrza-sync-state.html) and SHALL support `DELETE Basic?code=…`. | SHALL | A | `component/lrza/syncstate.go` |
| QD-15 | The server SHOULD complete a transaction of 100 entries within 30 seconds. | SHOULD | M | `component/lrza/component.go` (`newTransport`), `component/mcsd/component.go` (`maxUpdateEntries`) |
| QD-16 | The server SHALL support Organization, Endpoint, Location, HealthcareService, OrganizationAffiliation and Basic. | SHALL | A | `component/lrza/component.go` (`resourceTypes`), `component/mcsd/component.go` |
| QD-17 | The server SHALL NOT enforce profiles on write, unless the [GF Care Services Directory profiles](https://build.fhir.org/ig/minvws/generiekefuncties-docs/branches/1.0.0/en/csd.html) are loaded. | SHALL | M | `component/lrza`, `component/mcsd` |
{: .grid}

#### With the mCSD sync

These apply only if you enable `mcsd.enabled`.

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| QD-07 | The server SHALL store `meta.source` exactly as sent, and SHALL support the `_source` search parameter. | SHALL | A | `component/mcsd/updater.go`, `component/lrza/component.go` (`setResourceSource`) |
| QD-08 | The server SHALL support a conditional update on `_source` in a transaction. | SHALL | A | `component/mcsd/updater.go` (`buildUpdateTransaction`) |
| QD-09 | The server SHALL support a conditional delete on `_source` in a transaction, and SHALL succeed when nothing matches. | SHALL | A | `component/mcsd/updater.go` (`buildUpdateTransaction`) |
| QD-10 | The server SHALL resolve a conditional reference on `_source` in a transaction to the matching resource. | SHALL | A | `component/mcsd/updater.go` (`convertReferencesRecursive`) |
| QD-12 | The server SHALL assign an id on a create, and on a conditional update that matches nothing. | SHALL | A | `component/mcsd/updater.go` |
{: .grid}

### Notes

#### QD-01

Each response entry is matched to the request at the same position, and needs a `response.status`. A transaction
mixes creates, updates and deletes. If it fails, the next sync writes the same changes again, which is safe.

#### QD-02

Organizations and Endpoints refer to each other, and the LRZA sync writes one page at a time. References to resources
that haven't arrived yet are normal.

#### QD-03

The referring resource isn't written again when its target arrives. If the reference isn't indexed by then,
`_include` never finds the target. See [placeholder resources](#placeholder-resources).

#### QD-05

The Knooppunt's ids are UUIDs, so a server that rejects purely numeric client ids still accepts them.

#### QD-06

The ids are derived from each resource's LRZA address, so two Query Directories that sync the same LRZA use the same
ids. Where ids must be unique across partitions, as on HAPI FHIR, give each Query Directory its own server
([L13](index.html#current-limitations)). An LRZA mock can share the server.

#### QD-08

Without a match, the server creates the resource with an id of its own. With one match, it updates that resource.

#### QD-09

This happens when a resource is created and deleted between two syncs.

#### QD-10

The target may already exist, or be created in the same transaction, before or after the referring entry.
Organizations come before the Endpoints they refer to, so a later entry is common. What should happen when nothing
matches isn't settled ([L11](index.html#current-limitations)).

#### QD-11

A 200 with an OperationOutcome and a 204 are both fine.

#### QD-13

Both mean "doesn't exist".

#### QD-14

The sync state is a `Basic` resource with a code, a `meta.source` and a time in an extension. Keep the time to at
least the millisecond. It's written to the nanosecond, but rounding only makes the next sync read a few changes twice.

#### QD-15

This is the LRZA sync's timeout. The optional mCSD sync writes up to 1000 entries in one transaction, without a timeout
([L7](index.html#current-limitations)).

#### QD-16

The mCSD sync also writes PractitionerRole and Practitioner, so the server needs those too if you enable it.

#### QD-17

Resources are copied as the source publishes them, not changed to fit a profile.

### Placeholder resources

A server can handle references to missing resources by creating a *placeholder*, which the target's own write fills
in later. [HAPI FHIR](hapi.html) does this. A HAPI placeholder has an id and this extension, nothing else:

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

A placeholder normally disappears within one sync. It stays if the source never publishes the resource, so don't
assume every resource is complete.

- Ignore resources with this extension, especially those you get through `_include` or by following a reference.
- Search on elements the profile requires where you can, for example `Endpoint?status=active` or
  `Organization?identifier=<system>|<value>`. A placeholder has none of them, so it never matches. A `:missing` search
  won't find placeholders, because HAPI FHIR doesn't index missing elements by default.
- Ignore the LRZA sync state, the `Basic` resource with code
  `http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-state`
  ([profile](StructureDefinition-lrza-sync-state.html)).

A filled placeholder shows up in the sync report as `updated`, not `created`.

### Resetting the LRZA sync

The first LRZA sync into an empty Query Directory reads everything. Later syncs, also after a restart, read only the
changes since the last one, deletions included. The sync state records where the last sync stopped.

To force a full sync, delete the sync state:

```
DELETE [base]/Basic?code=http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-state
```

Do the same if syncs fail because the saved time is invalid.

A full sync doesn't remove resources the LRZA deleted earlier. To remove those, delete everything in the Query
Directory, the sync state included.
