The Knooppunt is developed and tested on [HAPI FHIR](https://hapifhir.io/), the `hapiproject/hapi` image. This page
lists the HAPI settings that meet the requirements, and HAPI behaviour to watch out for.

### Version

| HAPI FHIR | Status |
|---|---|
| `hapiproject/hapi:v8.2.0-2` | Tested. CI runs the [conformance suite](conformance-testing.html) against it with the Helm chart's settings, with and without partitions. docker compose and the Knooppunt's own tests use it too. |
| `hapiproject/hapi:v7.2.0` | The Helm chart's default, but not tested. Set `fhir.image.tag: v8.2.0-2` until the default changes ([L10](index.html#current-limitations)). |
{: .grid}

### Settings

HAPI reads settings from `application.yaml` or from environment variables with the same names. The Helm chart passes
`fhir.configExtra` as environment variables.

| Setting | Value | Requirement | Status | Set in |
|---|---|---|---|---|
| `hapi.fhir.enforce_referential_integrity_on_write` | `false` | QD-02 | Required | compose, Helm, e2e tests |
| `hapi.fhir.auto_create_placeholder_reference_targets` | `true` | QD-03, QD-04 | Required | compose, Helm, e2e tests |
| `hapi.fhir.store_meta_source_information` | `SOURCE_URI` | QD-07 to QD-10 | Required with the mCSD sync | compose, Helm, e2e tests |
| `hapi.fhir.server_id_strategy` | `UUID` | QD-12 | Required with the mCSD sync | compose, Helm, e2e tests |
| `hapi.fhir.client_id_strategy` | `ALPHANUMERIC`, the default, or `ANY` | QD-05 | The default works, because the Knooppunt's ids are never purely numeric | compose, infra, e2e tests (`ANY`) |
| `server.tomcat.relaxed-query-chars` | the pipe character | GEN-04 | Required. The 8.2.0-2 image sets it already, but your own configuration may not | compose, Helm |
| `hapi.fhir.server_address` | the base URL the Knooppunt uses, or unset | GEN-02 | Required if you set it | compose ([L6](index.html#current-limitations)) |
| `hapi.fhir.partitioning.*` | for example `allow_references_across_partitions: false` | QD-06 | Only if several directories share the server | compose, infra, e2e tests, Helm (`fhir.multitenancy.enabled`) |
| `hapi.fhir.allow_cascading_deletes`, `hapi.fhir.delete_expunge_enabled`, `hapi.fhir.allow_multiple_delete` | `true` | none | Development and testing only, to reset test data | compose, infra, e2e tests |
| `hapi.fhir.fhir_version` | `R4`, the default | GEN-01 | The Helm chart and compose set `hapi.fhir.version` instead, which HAPI ignores ([L10](index.html#current-limitations)) | e2e tests |
{: .grid}

CI checks that the first three settings matter. On its defaults, HAPI fails QD-02 and QD-07. With the Helm settings
minus placeholders, it fails QD-03. The default `store_meta_source_information` is `NONE`, which turns `_source` off.

### Behaviour to know about

#### Placeholders

With `auto_create_placeholder_reference_targets` on, HAPI creates a placeholder for the target of an unresolved
reference. It has an id and the extension `http://hapifhir.io/fhir/StructureDefinition/resource-placeholder`, nothing
else. See [placeholder resources](query-directory.html#placeholder-resources) for how to handle them when reading.

A `:missing` search doesn't find placeholders, because HAPI doesn't index missing elements unless you turn on
`hapi.fhir.enable_index_missing_fields`. Search on a required element instead.

When the target arrives, its write updates the placeholder, with 200 instead of 201.

#### Conditional references without a match

For a reference like `Organization?_source=…` that matches nothing, HAPI points the reference at a new placeholder.
The Organization's later conditional write doesn't match it, because a placeholder has no `meta.source`. HAPI creates
a second Organization, and the reference stays on the placeholder ([L11](index.html#current-limitations)). Seen on
8.2.0-2.

#### Ids across partitions

Client-assigned ids must be unique across all partitions. A `PUT Basic/<id>` in one partition fails with 409 when
another partition already has `Basic/<id>`. Seen on 8.2.0-2. See [QD-06](query-directory.html#qd-06).

#### Partitions

Any `hapi.fhir.partitioning.*` setting turns partitioning on. From then on, every request needs a partition name in
its path, `[server]/fhir/<partition>/…`, and you create partitions with
`POST [server]/fhir/DEFAULT/$partition-management-create-partition`. Give each directory its own partition. Don't use
`DEFAULT`.

`$expunge` on everything wipes every partition. To reset one directory, delete its resources with `_cascade=delete`.

#### Other differences

- HAPI answers a stale `If-Match` with 409 instead of 412. For the LRZA, 409 is treated as 412.
- HAPI reuses the results of an identical search for 60 seconds (`hapi.fhir.reuse_cached_search_results_millis`).
  `Cache-Control: no-cache` turns this off for one request ([GEN-07](general.html#gen-07)).
- Only HAPI supports `_getpagesoffset`, which the mCSD Admin application needs ([L1](index.html#current-limitations)).
- HAPI doesn't support the `:identifier` modifier on reference search parameters, such as `List?subject:identifier=…`.
  That's why the NVI mock is HAPI with an extra interceptor.
- A Patient read with `_elements=identifier` comes back tagged `SUBSETTED`, which is fine.

### Example

These are the Helm chart's settings, the ones CI tests. CI uses the image's built-in database, while the chart uses
PostgreSQL by default (`fhir.postgres.enabled`). The requirements don't depend on the database.

```yaml
fhir:
  image:
    tag: v8.2.0-2
  configExtra:
    "hapi.fhir.server_id_strategy": "UUID"
    "hapi.fhir.store_meta_source_information": "SOURCE_URI"
    "hapi.fhir.enforce_referential_integrity_on_write": "false"
    "hapi.fhir.auto_create_placeholder_reference_targets": "true"
    "server.tomcat.relaxed-query-chars": "|"
```
