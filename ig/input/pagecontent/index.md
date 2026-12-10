Vendors run their own FHIR servers next to the Knooppunt. This guide lists what those servers must support, and how to
test a server before going live.

The requirements don't assume a particular server. The Knooppunt is developed and tested on HAPI FHIR, and
[Running on HAPI FHIR](hapi.html) shows how to configure it.

### Which servers you need

Addressing follows the [GF Care Services Directory IG](https://build.fhir.org/ig/minvws/generiekefuncties-docs/branches/1.0.0/en/csd.html).
Care providers' data lives in one national directory, the LRZA. The Knooppunt keeps a local copy of it, which your EHR
applications search, and it writes your care providers' own data to the LRZA on behalf of your EHR. That copy is the
only FHIR server you need for addressing.

| Server | You need it when | Requirements | CapabilityStatement |
|---|---|---|---|
| Query Directory, the local copy of the LRZA | always (`lrza.enabled`, on by default) | [GEN](general.html), [QD](query-directory.html) | [Query Directory](CapabilityStatement-knooppunt-query-directory.html) |
| Policy Information Point (PIP) | you use the Knooppunt's authorization (`pdp.enabled`) | [GEN](general.html), [PIP](pip.html) | [PIP](CapabilityStatement-knooppunt-pip.html) |
| Administration Directory | you take part in an mCSD federation of directories (`mcsd.enabled` or `mcsdadmin.enabled`), which the GF IG doesn't use | [GEN](general.html), [AD](administration-directory.html) | [Administration Directory](CapabilityStatement-knooppunt-administration-directory.html) |
{: .grid}

The LRZA, the NVI and Mitz are national services you don't run. [National services](national-services.html) lists
what the Knooppunt expects of them, for information only.

<div class="mermaid">
flowchart LR
  ehr[EHR applications]
  subgraph vendor[Run by the vendor]
    knpt[Knooppunt]
    qd[(Query Directory)]
    pip[(Policy Information Point)]
    ad[(Administration Directory, optional)]
  end
  subgraph national[National services]
    lrza[LRZA]
    nvi[NVI]
    mitz[Mitz]
  end
  remote[Other Knooppunten]
  lrza -- sync --> knpt
  knpt -- writes --> qd
  ehr -- searches --> qd
  ehr -- registers through --> knpt
  knpt -- registers --> lrza
  knpt -- reads --> pip
  knpt --> nvi
  knpt --> mitz
  knpt -. manages .-> ad
  remote -. reads .-> ad
</div>

You can host several of these on one server, for example as partitions of one HAPI FHIR server. That server must then
meet the requirements of each one. Read [QD-06](query-directory.html#qd-06) before you do this.

#### Names in other specifications

| This guide | GF Care Services Directory IG | IHE mCSD 4.0 |
|---|---|---|
| Query Directory | Directory (local replica), filled by an Update Client and searched by Query Clients | Directory, with Update Client and Query Client |
| The Knooppunt's LRZA registration | Data Source (ITI-130-NL) | Data Source (ITI-130) |
| Administration Directory | not used | Directory, in a federated deployment |
{: .grid}

### Reading the requirements

Each requirement has an ID made of a role prefix and a number, such as QD-06. IDs don't change and aren't reused. A
requirement that is dropped stays in the table, marked as withdrawn. [Changes](changes.html) lists what changed in
each Knooppunt release.

| Column | Meaning |
|---|---|
| Level | SHALL: required for correct operation. SHOULD: things work without it, but less well. |
| Test | A: the [conformance test suite](conformance-testing.html) checks it, in a test named after it, such as `Test_QD02_…`. M: you check it yourself. |
| Source | The Knooppunt code that depends on it. |
{: .grid}

Notes below each table explain the requirements that need it.

The [CapabilityStatements](artifacts.html) express what FHIR can express, such as interactions and search parameters,
each marked SHALL or SHOULD. Rules like the order of a transaction response only appear in the tables.

### Current limitations

These are known problems in the Knooppunt that affect your choice of server or its setup. They will be fixed. Until
then, plan around them.

| # | What you'll see | What to do | Related |
|---|---|---|---|
| L1 | The mCSD Admin application only pages through results on HAPI FHIR. | Use HAPI FHIR for the Administration Directory if you use the mCSD Admin application. | AD-M3 |
| L2 | The mCSD Admin application fails if the server doesn't return the resource after a create or update. | Make sure the server returns the resource by default. | AD-M1 |
| L3 | Authorization fails for a Consent without `provision`, or with a URA identifier that has no value. | Only store complete Consents in the PIP. | PIP-03 |
| L4 | Deleting a localization record from the NVI by search parameters probably fails. This isn't confirmed yet. | Report it if you see it. | National services |
| L5 | A failed Mitz subscription can be reported as successful. | Check the subscription in Mitz if in doubt. | National services |
| L6 | With the docker compose setup, every search that has a second page fails. | Set HAPI's `server_address` to the URL the Knooppunt uses, or leave it unset. | GEN-02 |
| L7 | A server that stops responding can block the mCSD sync, the mCSD Admin application or authorization. There's also no way to authenticate to another Administration Directory. | Monitor your servers' response times, and keep your Administration Directory readable without authentication. | GEN-08, QD-15, AD-07 |
| L8 | The LRZA sync sends `_sort` on `_history`, which FHIR R4 doesn't define. | Nothing, unless you run your own LRZA mock. | National services |
| L9 | After every restart, the first mCSD sync reads the full history of every directory. The mCSD sync and the LRZA sync also record a care provider's URA under different systems. | Keep each resource type's history under 1000 entries. Search on both URA systems. | AD-06 |
| L10 | The Helm chart installs HAPI FHIR 7.2.0 by default, which isn't tested. Its `hapi.fhir.version` setting has no effect. | Set `fhir.image.tag: v8.2.0-2`. | [HAPI](hapi.html) |
| L11 | With the mCSD sync on HAPI FHIR, a reference whose target isn't in the Query Directory yet, and isn't in the same sync, can stay unresolved after the target arrives. | Ignore placeholders when reading. There is no other workaround yet. | QD-10 |
| L12 | Right after a change, the sync can get search results that are up to 60 seconds old from HAPI FHIR. | The next sync picks up the change. | GEN-07 |
| L13 | Two Query Directories that sync the same LRZA can't share one HAPI FHIR server. The second one's writes fail. | Use a separate server for each Query Directory. | QD-06 |
{: .grid}
