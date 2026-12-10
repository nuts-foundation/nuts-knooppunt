You only need this page if you take part in an mCSD federation of directories. The GF Care Services Directory IG
doesn't use one: care providers register their data in the LRZA, through the Knooppunt's LRZA registration, and nobody
reads it from your servers. The Knooppunt still supports the federation, with the mCSD sync (`mcsd.enabled`) and the
mCSD Admin application (`mcsdadmin.enabled`), both off by default.

In a federation, each care organization publishes its addressing data in its own Administration Directory. Other
Knooppunten find it through a Root Directory and copy it into their Query Directories. You manage it with the mCSD Admin
application or your own tools. See the
[Administration Directory CapabilityStatement](CapabilityStatement-knooppunt-administration-directory.html).

If you don't use the mCSD Admin application, only the first table applies.

### Read by other Knooppunten

Other Knooppunten read the history of every resource type, all of it at first and then the changes. These
requirements also apply to the Root Directory.

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| AD-01 | The server SHALL support type-level `_history` with `_count` and `_since`, newest first, with `Bundle.meta.lastUpdated` set, and SHALL accept that value back as `_since`. | SHALL | A | `component/mcsd/component.go` (`updateFromDirectory`) |
| AD-02 | Each history entry SHALL have a `fullUrl` and a `request` with the method and a relative URL. | SHALL | A | `component/mcsd/updater.go` (`buildUpdateTransaction`) |
| AD-03 | All versions of a resource, including its delete, SHALL have the same `fullUrl`. | SHALL | A | `component/mcsd/component.go` (`processEndpointDeletes`) |
| AD-04 | Type-level history SHALL return only resources of that type. | SHALL | A | `component/mcsd/component.go` (`queryFHIR`) |
| AD-05 | The server SHALL support `GET Organization?_count=100` with paging. | SHALL | A | `component/mcsd/component.go` (`ensureParentOrganizationsMap`) |
| AD-06 | The history of each resource type, and the list of all Organizations, SHALL stay under 1000 entries. | SHALL | M | `component/mcsd/component.go` (`queryFHIR`) |
| AD-07 | The server SHALL allow reads without authentication. | SHALL | M | `component/mcsd/component.go` (`fhirAdminClientFn`) |
{: .grid}

#### AD-01

The next sync sends `Bundle.meta.lastUpdated` of the first page back as `_since`, unchanged, so the clocks don't have
to agree. Without it, the reader's own clock minus two seconds is used. Only the newest version of each resource is
kept, which is why the order matters.

#### AD-02 and AD-03

The URL in `request` is `Type/id`, optionally followed by `/_history/n`. A delete entry has no resource, and its URL
names the deleted resource. Entries without `fullUrl` or `request` are skipped. A deleted directory Endpoint is
recognized by the `fullUrl` of its create, and syncing from that directory stops.

#### AD-06

Versions and deletes count as entries. Above 1000, the sync of that directory fails. The whole history is read after
every restart ([L9](index.html#current-limitations)) and when an Organization's URA changes. All Organizations are
read on every sync.

#### AD-07

Authentication to an Administration Directory isn't supported yet ([L7](index.html#current-limitations)).

### Managed through the mCSD Admin application

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| AD-M1 | The server SHALL support read, create, update and delete, and SHALL return the resource after a create or update. | SHALL | A | `component/mcsdadmin/component.go` |
| AD-M2 | The server SHALL support search by `POST [base]/Type/_search`. | SHALL | A | `fhirutil.ClientConfig` |
| AD-M3 | The server SHALL support paging with `_count`, `_total=accurate` and `_getpagesoffset`. | SHALL | A | `component/mcsdadmin/component.go` (`findPaginated`) |
| AD-M4 | The server SHALL accept a reference that holds only an identifier. | SHALL | A | `component/mcsdadmin/component.go` |
{: .grid}

#### AD-M1

The application doesn't send `Prefer: return=representation`, but needs the resource and its id back
([L2](index.html#current-limitations)).

#### AD-M3

`_total=accurate` must fill in `Bundle.total`. Only HAPI FHIR supports `_getpagesoffset`
([L1](index.html#current-limitations)).

#### AD-M4

The application writes `Endpoint.managingOrganization` and `PractitionerRole.practitioner` as references by
identifier.
