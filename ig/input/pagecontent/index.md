The Knooppunt says "bring your own FHIR server": the vendor runs the FHIR servers the Knooppunt calls. This IG lists
every requirement the Knooppunt places on those servers, per role, so a vendor can choose a FHIR server, configure it,
and check it with the [conformance test suite](conformance-testing.html) before going live.

The requirements are server-neutral. [Running on HAPI FHIR](hapi.html) maps each of them to a HAPI FHIR setting, for
the server the Knooppunt is developed and tested against.

### Roles

<div class="mermaid">
flowchart LR
  ehr[EHR applications]
  remote[Remote Knooppunten]
  subgraph vendor[Run by the vendor]
    knpt[Knooppunt]
    qd[(mCSD Query Directory)]
    ad[(mCSD Administration Directory)]
    pip[(Policy Information Point)]
  end
  subgraph national[National services]
    lrza[LRZA]
    nvi[NVI]
    mitz[Mitz]
  end
  knpt -- "writes (mCSD and LRZA sync)" --> qd
  ehr -- reads --> qd
  knpt -- "manages (mcsdadmin)" --> ad
  remote -- "reads (mCSD sync)" --> ad
  knpt -- "reads (PDP)" --> pip
  knpt --> lrza
  knpt --> nvi
  knpt --> mitz
</div>

| Role | Who calls it | Requirements | CapabilityStatement |
|---|---|---|---|
| Every server below | the Knooppunt's FHIR client | [All servers](general.html): GEN-01 to GEN-09 | (part of each) |
| Local mCSD Query Directory | the Knooppunt's mCSD and LRZA sync write it; EHR applications read it | [Query Directory](query-directory.html): QD-01 to QD-17 | [Query Directory](CapabilityStatement-knooppunt-query-directory.html) |
| Own mCSD Administration Directory | remote Knooppunten read it; the Knooppunt's mCSD Admin application manages it | [Administration Directory](administration-directory.html): AD-01 to AD-07, AD-M1 to AD-M4 | [Administration Directory](CapabilityStatement-knooppunt-administration-directory.html) |
| Policy Information Point (PIP) | the Knooppunt's PDP | [Policy Information Point](pip.html): PIP-01 to PIP-04 | [PIP](CapabilityStatement-knooppunt-pip.html) |
| LRZA, NVI, Mitz | the Knooppunt | [National services](national-services.html) (informative: specified in national IGs) | [LRZA](CapabilityStatement-knooppunt-lrza.html), [NVI](CapabilityStatement-knooppunt-nvi.html), [Mitz](CapabilityStatement-knooppunt-mitz.html) |
{: .grid}

The vendor may host several roles on one FHIR server, for example as partitions (tenants) of one HAPI FHIR server.
Every role's requirements then apply to that server, and QD-06 applies too.

### How to read the requirements

Each requirement has a stable ID: a prefix for the role (GEN, QD, AD, PIP) and a number. IDs are never reused; a
requirement that is dropped stays listed as withdrawn. [Changes](changes.html) lists what changed per Knooppunt release.

Each requirement table has these columns:

- **Level**: **SHALL** is required: the Knooppunt doesn't work correctly without it. **SHOULD** is recommended: the
  Knooppunt works without it, but less well (slower, or with more manual work).
- **Test**: **A** means the [conformance test suite](conformance-testing.html) checks it automatically, in a test named
  after the requirement (`Test_QD02_…` checks QD-02). **M** means it is checked manually or by reading the server's
  documentation.
- **Source**: the Knooppunt code that needs the requirement.

The [CapabilityStatements](artifacts.html) (`kind = requirements`) express the requirements that FHIR can express:
interactions and search parameters, each with a SHALL or SHOULD expectation. Their documentation cites the
requirement IDs. Requirements that FHIR can't express, such as the order of a transaction response or what happens to a
reference whose target doesn't exist yet, are only in the page tables.

### Current limitations

Writing these requirements down turned up behaviour of the Knooppunt itself that narrows the choice of FHIR server or
breaks in edge cases. The requirement pages describe the current behaviour and refer to these limitations, which are
to be fixed in the Knooppunt.

| # | Limitation | Requirements |
|---|---|---|
| L1 | The mCSD Admin application pages with `_getpagesoffset`, which only HAPI FHIR supports. | AD-M3 |
| L2 | The mCSD Admin application relies on the server returning the resource after a create or update without sending `Prefer: return=representation`; a server that answers 201 without a body makes it fail (`component/mcsdadmin/component.go`, after creating an Endpoint). | AD-M1 |
| L3 | The PDP fails on a Consent without `provision`, or an organization or actor identifier without a value (`component/pdp/pip.go`, `enrichConsent`). | PIP-03 |
| L4 | The NVI delete by search parameters builds the path `List?…`, which the FHIR client escapes to `List%3F…` (`component/nvi/component.go`). | national services |
| L5 | Mitz: an error response without an OperationOutcome is taken as a created subscription (`component/mitz/component.go`). | national services |
| L6 | docker compose sets HAPI's `server_address` to `http://localhost:7050/fhir`, while the Knooppunt calls `http://hapi-fhir:7050/fhir`. HAPI builds next links from `server_address` (checked on 8.2.0-2), so they fail GEN-02 and the Knooppunt refuses the second page of any search. | GEN-02 |
| L7 | The mCSD sync's clients (for the Administration Directories and for the Query Directory), and the clients for the mCSD Admin application, the PIP, the NVI and Mitz have no timeouts (`tracing.NewHTTPClient`); the client for remote Administration Directories has no authentication option. | GEN-08, QD-15, AD-07 |
| L8 | The LRZA sync sends `_sort` on `_history`, which isn't an R4 history parameter. | national services |
| L9 | The mCSD sync keeps its `_since` cursor in memory only, so every restart starts with a full sync; the mCSD sync uses the URA system `http://fhir.nl/fhir/NamingSystem/ura` and the LRZA sync `urn:oid:2.16.528.1.1007.3.3`. | AD-06 |
| L10 | The Helm chart's default HAPI FHIR image is 7.2.0, while everything else, CI included, uses 8.2.0-2; and the chart sets `hapi.fhir.version`, while HAPI reads `hapi.fhir.fhir_version`. | [HAPI](hapi.html) |
| L11 | The mCSD sync rewrites every reference to a conditional reference on `_source`. On HAPI FHIR, one whose target isn't in the Query Directory yet, nor in the same transaction, becomes a placeholder with a new id, which the target's later write doesn't fill in: the reference stays unresolved. | QD-10 |
| L12 | The mCSD and LRZA sync clients don't send `Cache-Control: no-cache` on searches, so a HAPI FHIR server may answer the mCSD sync's `Organization?_count=100` from its search cache for up to 60 s. | GEN-07 |
| L13 | The LRZA sync derives its client-assigned ids from the LRZA URL alone, so two Query Directories that sync the same LRZA on one server with server-wide ids (HAPI FHIR, across partitions too) collide: the second one's writes fail with 409. | QD-06 |
{: .grid}
