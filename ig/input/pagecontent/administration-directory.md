The own mCSD Administration Directory holds the care organization's addressing data: its Organizations, Endpoints,
Locations, HealthcareServices, PractitionerRoles and Practitioners. Remote Knooppunten read it to fill their Query
Directories, and the Knooppunt's mCSD Admin application (`/mcsdadmin`) can manage it.
[CapabilityStatement: Administration Directory](CapabilityStatement-knooppunt-administration-directory.html).

A vendor that manages the directory in another way, e.g. a FHIR façade over its own database, only needs the
requirements for reading.

### Read by remote Knooppunten

The mCSD sync (`component/mcsd`) reads every resource type's history: the whole history on the first sync, then the
changes since the previous sync. These requirements also apply to the Root Directory the Knooppunt reads.

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| AD-01 | Type-level history `GET Type/_history` with `_count` and `_since`: newest first, `Bundle.meta.lastUpdated` set, and `_since` accepts that value back unchanged. | SHALL | A | `component/mcsd/component.go` (`updateFromDirectory`) |
| AD-02 | History entries carry `fullUrl` and `request`, with the method and a **relative** `url` (`Type/id`, optionally `/_history/n`). A delete entry has no resource, and its `request.url` names the deleted resource. | SHALL | A | `component/mcsd/updater.go` (`buildUpdateTransaction`) |
| AD-03 | All versions of one resource, its delete included, have the same `fullUrl`. | SHALL | A | `component/mcsd/component.go` (`processEndpointDeletes`) |
| AD-04 | Type-level history returns only resources of that type. | SHALL | A | `component/mcsd/component.go` (`queryFHIR`) |
| AD-05 | `GET Organization?_count=100` with paging. | SHALL | A | `component/mcsd/component.go` (`ensureParentOrganizationsMap`) |
| AD-06 | A resource type's history, and the list of all Organizations, stay under 1000 entries: the Knooppunt refuses more in one read (`maxUpdateEntries`), which fails the sync of that directory. The first sync after a restart reads the whole history. | SHALL | M | `component/mcsd/component.go` (`queryFHIR`) |
| AD-07 | The directory is readable without authentication: the Knooppunt has no authentication option towards Administration Directories yet ([L7](index.html#current-limitations)). | SHALL | M | `component/mcsd/component.go` (`fhirAdminClientFn`) |
{: .grid}

#### Notes

- **AD-01.** The Knooppunt takes the `_since` value of the next sync from `Bundle.meta.lastUpdated` of the first page,
  the server's own clock, so the two clocks don't need to agree. Without it, the Knooppunt falls back to its own clock
  minus 2 s. It also keeps only the newest version of each resource, so the order matters.
- **AD-02 and AD-03.** The Knooppunt skips an entry without `fullUrl` or `request`. It turns a delete entry into a
  conditional delete on the `_source` it builds from the directory's base URL and `request.url`, and keeps only the
  newest entry per `Type/id`. It recognizes the delete of a discovered Administration Directory Endpoint by the
  `fullUrl` its create had, and then stops syncing from that directory.
- **AD-06.** The limit counts history entries, so versions and deletes count too. Even an incremental sync reads the
  complete history when an Organization's URA identifier changed, and the Organizations are read in full on every sync
  to find the parent organizations. The cursor is kept in memory only, so every restart starts with a full sync
  ([L9](index.html#current-limitations)).

### Managed through the mCSD Admin application

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| AD-M1 | Read, create (POST), update (PUT) and delete. A create or update response **returns the resource**, with its id, although no `Prefer` header is sent ([L2](index.html#current-limitations)). | SHALL | A | `component/mcsdadmin/component.go` |
| AD-M2 | Search by `POST [base]/Type/_search`. | SHALL | A | `fhirutil.ClientConfig` |
| AD-M3 | Paging with `_count`, `_total=accurate` (`Bundle.total` set) and `_getpagesoffset`. `_getpagesoffset` is HAPI-only ([L1](index.html#current-limitations)). | SHALL | A | `component/mcsdadmin/component.go` (`findPaginated`) |
| AD-M4 | A reference by identifier only, without a literal reference, is accepted (`Endpoint.managingOrganization`, `PractitionerRole.practitioner`). | SHALL | A | `component/mcsdadmin/component.go` |
{: .grid}
