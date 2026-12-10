Vendors run their own FHIR servers next to the Knooppunt. This guide lists what those servers must support, and how to
test a server before going live.

The requirements don't assume a particular server. The Knooppunt is developed and tested on HAPI FHIR, and
[Running on HAPI FHIR](hapi.html) shows how to configure it.

### Which servers you need

Addressing follows the [GF Care Services Directory IG](https://minvws.github.io/generiekefuncties-docs/en/csd.html).
Care providers' data lives in one national directory, the LRZA. The Knooppunt keeps a local copy of it, which your EHR
applications search, and it writes your care providers' own data to the LRZA on behalf of your EHR.

| Server | You need it when | Requirements | CapabilityStatement |
|---|---|---|---|
| Query Directory, the local copy of the LRZA | always | [GEN](general.html), [QD](query-directory.html) | [Query Directory](CapabilityStatement-knooppunt-query-directory.html) |
| Policy Information Point (PIP) | you use the Knooppunt's authorization (`pdp.enabled`) | [GEN](general.html), [PIP](pip.html) | [PIP](CapabilityStatement-knooppunt-pip.html) |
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
  end
  subgraph national[National services]
    lrza[LRZA]
    nvi[NVI]
    mitz[Mitz]
  end
  lrza -- sync --> knpt
  knpt -- writes --> qd
  ehr -- searches --> qd
  ehr -- registers through --> knpt
  knpt -- registers --> lrza
  knpt -- reads --> pip
  knpt --> nvi
  knpt --> mitz
</div>

You can host both on one server, for example as partitions of one HAPI FHIR server. That server must then meet the
requirements of each. Read [QD-06](query-directory.html#qd-06) before you do this.

#### Names in other specifications

| This guide | GF Care Services Directory IG | IHE mCSD 4.0 |
|---|---|---|
| Query Directory | Directory (local replica), filled by an Update Client and searched by Query Clients | Directory, with Update Client and Query Client |
| The Knooppunt's LRZA registration | Data Source (ITI-130-NL) | Data Source (ITI-130) |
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
| L1 | Authorization fails for a Consent without `provision`, or with a URA identifier that has no value. | Only store complete Consents in the PIP. | PIP-03 |
| L2 | Deleting a localization record from the NVI by search parameters probably fails. This isn't confirmed yet. | Report it if you see it. | National services |
| L3 | A failed Mitz subscription can be reported as successful. | Check the subscription in Mitz if in doubt. | National services |
| L4 | With the docker compose setup, every search that has a second page fails. | Set HAPI's `server_address` to the URL the Knooppunt uses, or leave it unset. | GEN-02 |
| L5 | A PIP that stops responding can block authorization: only reading resource content has a time limit. | Monitor the PIP's response times. | GEN-08 |
| L6 | The LRZA sync sends `_sort` on `_history`, which FHIR R4 doesn't define. | Nothing, unless you run your own LRZA mock. | National services |
| L7 | The Helm chart installs HAPI FHIR 7.2.0 by default, which isn't tested. Its `hapi.fhir.version` setting has no effect. | Set `fhir.image.tag: v8.2.0-2`. | [HAPI](hapi.html) |
| L8 | Two Query Directories that sync the same LRZA can't share one HAPI FHIR server. The second one's writes fail. | Use a separate server for each Query Directory. | QD-06 |
{: .grid}
