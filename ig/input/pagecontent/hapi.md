The Knooppunt is developed and tested against [HAPI FHIR](https://hapifhir.io/) (the `hapiproject/hapi` JPA server
image). This page maps the requirements to HAPI settings, and lists the HAPI quirks that matter for them. It is the
only HAPI-specific page of this IG.

### Supported version

| HAPI FHIR | Status |
|---|---|
| `hapiproject/hapi:v8.2.0-2` | **Tested.** CI runs the [conformance suite](conformance-testing.html) against it with the Helm chart's settings, unpartitioned and partitioned. docker compose, the e2e tests and the mock images (`mock-components/hapi`) use it too. |
| `hapiproject/hapi:v7.2.0` | The Helm chart's default image (`helm/fhir/values.yaml`, `image.tag`), but not tested. Set `fhir.image.tag: v8.2.0-2` until the chart's default follows ([L10](index.html#current-limitations)). |
{: .grid}

### Settings

HAPI takes its settings from `application.yaml` or from environment variables with the same names. The Helm chart
puts the entries of `fhir.configExtra` in the HAPI container's environment (`helm/nuts-knooppunt/values.yaml`).

| Setting | Value | Requirement | Status | Set in |
|---|---|---|---|---|
| `hapi.fhir.enforce_referential_integrity_on_write` | `false` | QD-02 | required | compose, Helm, e2e harness |
| `hapi.fhir.auto_create_placeholder_reference_targets` | `true` | QD-03, QD-04 | required | compose, Helm, e2e harness |
| `hapi.fhir.store_meta_source_information` | `SOURCE_URI` | QD-07, QD-08, QD-09, QD-10 | required | compose, Helm, e2e harness |
| `hapi.fhir.server_id_strategy` | `UUID` | QD-12 | required | compose, Helm, e2e harness |
| `hapi.fhir.client_id_strategy` | `ALPHANUMERIC` (the default) or `ANY` | QD-05 | the default is enough: the Knooppunt's ids are UUIDs, never purely numeric | compose, infra, e2e harness (`ANY`) |
| `server.tomcat.relaxed-query-chars` | the pipe character | GEN-04 | required: the image's own `application.yaml` (8.2.0-2) already sets it, but a custom configuration may not | compose, Helm |
| `hapi.fhir.server_address` | the base URL the Knooppunt uses, or unset | GEN-02 | required when set | compose ([L6](index.html#current-limitations)) |
| `hapi.fhir.partitioning.*` | e.g. `allow_references_across_partitions: false` | QD-06 | when several directories share one server | compose, infra, e2e harness, Helm (`fhir.multitenancy.enabled`) |
| `hapi.fhir.allow_cascading_deletes`, `hapi.fhir.delete_expunge_enabled`, `hapi.fhir.allow_multiple_delete` | `true` | none | development and test only: resetting test data | compose, infra, e2e harness |
| `hapi.fhir.fhir_version` | `R4` (the default) | GEN-01 | the Helm chart and compose set `hapi.fhir.version` instead, which HAPI ignores ([L10](index.html#current-limitations)) | e2e harness |
{: .grid}

CI's negative controls show what the first three settings are for: HAPI on its own defaults fails QD-02 and QD-07, and
HAPI with the Helm settings but without `auto_create_placeholder_reference_targets` fails QD-03. HAPI's own default for
`store_meta_source_information` is `NONE`, which disables `_source`, so every requirement that needs `_source` fails
without it too.

### Quirks

- **Placeholders (QD-04).** With `auto_create_placeholder_reference_targets`, HAPI creates a resource with only an id
  and the extension `http://hapifhir.io/fhir/StructureDefinition/resource-placeholder` for the target of an unresolved
  reference. See [placeholder resources](query-directory.html#placeholder-resources) for how readers handle them.
- **`:missing` doesn't find placeholders.** HAPI doesn't index missing elements by default
  (`hapi.fhir.enable_index_missing_fields`), so `Endpoint?status:missing=true` doesn't return placeholders. Search on a required
  element instead.
- **A filled placeholder counts as updated.** The target's own write updates the placeholder, so its transaction
  response is 200, not 201, and the Knooppunt's sync report counts it as updated.
- **A conditional reference without a match becomes a placeholder (QD-10).** For `Organization?_source=…` without a
  match, HAPI creates a placeholder with a new id and points the reference at it. The target's later conditional write
  doesn't match that placeholder (it has no `meta.source`), so it creates a second resource and the reference stays on
  the placeholder ([L11](index.html#current-limitations)). Checked on 8.2.0-2.
- **409 instead of 412.** HAPI answers a stale `If-Match` with 409 Conflict; the FHIR specification says 412. The
  Knooppunt maps 409 to 412 for the LRZA.
- **Search cache (GEN-07).** HAPI reuses the results of an identical search for 60 s
  (`hapi.fhir.reuse_cached_search_results_millis`). `Cache-Control: no-cache` bypasses it.
- **Client-assigned ids are unique across partitions (QD-06).** A `PUT Basic/<id>` in one partition fails with 409 when
  another partition already has `Basic/<id>`. Checked on 8.2.0-2.
- **Partitioning switches on implicitly.** Any `hapi.fhir.partitioning.*` key turns partitioning on, and then every
  request needs a partition name in its path (`[server]/fhir/<partition>/…`). A partition must be created first, with
  `POST [server]/fhir/DEFAULT/$partition-management-create-partition`.
- **The `DEFAULT` partition.** With partitioning on, `[server]/fhir/DEFAULT` is the default partition. Don't point the
  Knooppunt at it for a directory: use a partition of its own per directory.
- **`$expunge` everything wipes all partitions.** Reset one directory by deleting its resources (with
  `_cascade=delete`), not with `$expunge`.
- **`_getpagesoffset` is HAPI-only.** The mCSD Admin application uses it ([L1](index.html#current-limitations)), so it
  works on HAPI only.
- **No `:identifier` modifier on reference search parameters.** HAPI doesn't support e.g.
  `List?subject:identifier=…`, which the NVI requires. That is why the mock NVI (`mock-components/nvi`) is HAPI with
  an interceptor.
- **`_elements` marks the result.** A Patient read with `_elements=identifier` carries the tag `SUBSETTED`; the PDP
  ignores it.

### Example

The Helm chart's `fhir.configExtra`, which CI checks against this IG. CI runs HAPI on the image's own embedded
database, while the chart runs it on PostgreSQL by default (`fhir.postgres.enabled`); the requirements don't depend on
the database.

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
