This page is for information only. It lists what the Knooppunt expects from the national services, which the government
runs and national IGs specify. Vendors don't run these services, so there are no conformance tests for them. The list
helps when you test against a mock or an acceptance environment, or when a national service changes.

| Service | What the Knooppunt expects | CapabilityStatement |
|---|---|---|
| LRZA, sync (the Knooppunt as Update Client, ITI-90-NL and ITI-91-NL) | `GET Type?_count=100&_sort=-_lastUpdated` for a full sync. `GET Type/_history` with `_count`, `_since` and `_sort` for later syncs ([L8](index.html#current-limitations)). `_since` with nanoseconds. Next links that stay valid for up to 6 hours. `429` with `Retry-After` when the LRZA limits the rate. | [LRZA](CapabilityStatement-knooppunt-lrza.html) |
| LRZA, registration (the Knooppunt as Data Source, ITI-130-NL) | `Prefer: return=representation`. An `ETag` or `meta.versionId`, and `412` on a stale `If-Match` (`409` is treated the same). `urn:uuid` fullUrls in transactions. `POST Provenance`. Withdrawal by update, because there's no delete. | [LRZA](CapabilityStatement-knooppunt-lrza.html) |
| NVI | Search by GET only. `GET List?subject:identifier=…&source:identifier=…&code=…`. A transaction of Lists. Delete by search parameters ([L4](index.html#current-limitations)). No paging: the Knooppunt answers a next link with `422`. | [NVI](CapabilityStatement-knooppunt-nvi.html) |
| Mitz | `POST Subscription` returns the new id in `Location`. Errors come with an OperationOutcome ([L5](index.html#current-limitations)). | [Mitz](CapabilityStatement-knooppunt-mitz.html) |
{: .grid}

The specifications:

- LRZA: the [GF Care Services Directory IG](https://build.fhir.org/ig/minvws/generiekefuncties-docs/branches/1.0.0/en/csd.html),
  ITI-90 and ITI-130.
- NVI: the [GF Localization IG](https://minvws.github.io/generiekefuncties-docs/).
- Mitz: the Mitz connection specification, `mitz-public.openapi.yaml` in the Knooppunt repository.
