This page is **informative**. It records what the Knooppunt relies on from the national services, which national IGs
specify and the government runs. Vendors don't operate them, so there are no conformance tests. It is useful when
testing against a mock or an acceptance environment, and when a national service changes.

| Service | What the Knooppunt relies on | CapabilityStatement |
|---|---|---|
| LRZA (sync) | `GET Type?_count=100&_sort=-_lastUpdated` for the full sync; `GET Type/_history` with `_count`, `_since` and `_sort` (`_sort` isn't an R4 history parameter, [L8](index.html#current-limitations)); `_since` in RFC 3339 with nanoseconds; next links that stay valid for the whole feed, up to 6 hours; 429 with `Retry-After` when rate limiting. | [LRZA](CapabilityStatement-knooppunt-lrza.html) |
| LRZA (registration) | `Prefer: return=representation`; an `ETag` or `meta.versionId`; `If-Match`, with 412 for a stale version (the Knooppunt maps 409 to 412); `urn:uuid` fullUrls in transactions; `POST Provenance`; withdrawal by update, as there is no delete. | [LRZA](CapabilityStatement-knooppunt-lrza.html) |
| NVI | Search by GET only; `GET List?subject:identifier=…&source:identifier=…&code=…`; a transaction of Lists; delete by search parameters ([L4](index.html#current-limitations)); no paging: a next link becomes a 422 to the caller. | [NVI](CapabilityStatement-knooppunt-nvi.html) |
| Mitz | `POST Subscription` returns the new id in `Location`; errors carry an OperationOutcome ([L5](index.html#current-limitations)). | [Mitz](CapabilityStatement-knooppunt-mitz.html) |
{: .grid}

The specifications:

- LRZA: the [GF Care Services Directory IG](https://build.fhir.org/ig/minvws/generiekefuncties-docs/branches/1.0.0/en/csd.html),
  ITI-90/ITI-130.
- NVI: the [GF Localization IG](https://minvws.github.io/generiekefuncties-docs/).
- Mitz: the Mitz connection specification (`mitz-public.openapi.yaml` in the Knooppunt repository).
