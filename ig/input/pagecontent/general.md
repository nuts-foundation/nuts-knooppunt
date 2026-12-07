These requirements apply to every FHIR server the Knooppunt calls: the [Query Directory](query-directory.html), the
[Administration Directory](administration-directory.html) and the [Policy Information Point](pip.html). They follow
from how the Knooppunt's FHIR client behaves: the `go-fhir-client` fork with the configuration in `lib/fhirutil`, over
the HTTP clients of `lib/httpclient`.

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| GEN-01 | The server speaks FHIR R4 (4.0.1) in JSON: it accepts `application/fhir+json` request bodies and answers `Accept: application/fhir+json` with JSON. | SHALL | A | `lib/fhirutil/client.go` |
| GEN-02 | `Bundle.link` with relation `next` is an **absolute** URL that starts with the base URL as configured in the Knooppunt. The Knooppunt refuses any other next link. | SHALL | A | `fhirclient.Paginate` (`searching.go`) |
| GEN-03 | Search by GET, with the parameters in the query string, is supported. The sync clients and the PDP search by GET; the mCSD Admin application searches by POST (AD-M2). | SHALL | A | `fhirutil.QueryDirectoryClientConfig`, `AdministrationDirectoryClientConfig`, `PIPClientConfig` |
| GEN-04 | A token search value with an unencoded pipe character (`identifier=system` + pipe + `value`) is accepted. The Knooppunt itself encodes it, but EHR applications, and requests passed on by the PEP, often don't. | SHALL | A | EHR applications, `pep/` |
| GEN-05 | An error response carries an OperationOutcome body; a 2xx response never carries an OperationOutcome with an issue of severity error or fatal, which the Knooppunt treats as an error. | SHOULD | A | `go-fhir-client` (`operation_outcome.go`) |
| GEN-06 | A response body, such as a search page or a transaction response, stays under 10 MiB. The Knooppunt refuses a larger one. | SHALL | M | `fhirclient.DefaultConfig` (`MaxResponseSize`) |
| GEN-07 | A request with `Cache-Control: no-cache` is never answered from a cache of earlier search results. The Knooppunt sends it to the Administration Directory (through the mCSD Admin application), the NVI and Mitz. | SHALL | A | `fhirutil.ClientConfig` |
| GEN-08 | Responses fit within the Knooppunt's client timeouts where they apply: the response headers within 30 s, the whole request within 2 minutes. | SHOULD | M | `lib/httpclient` |
| GEN-09 | OperationOutcome diagnostics don't echo patient data. The Knooppunt redacts known patterns before logging, but can't recognize everything. | SHOULD | M | `lib/fhirutil/redact.go` |
{: .grid}

### Notes

- **GEN-02.** The base URL is the one in the Knooppunt's configuration, character for character: scheme, host, port and
  path. A server behind a reverse proxy must build its links from the URL the Knooppunt uses, not from its own internal
  address (see [L6](index.html#current-limitations)).
- **GEN-06.** The 10 MiB limit bounds a search page of 100 resources (the page size the syncs use) and the response to a
  transaction: up to 100 entries from the LRZA sync, up to 1000 from the mCSD sync. Directories with very large resources (embedded photos, long texts) should be checked.
- **GEN-07.** HAPI FHIR reuses the results of an identical search for 60 s by default. The mCSD Admin application sends
  `Cache-Control: no-cache`, so it sees its own writes at once. The sync clients don't yet
  ([L12](index.html#current-limitations)).
- **GEN-08.** The timeouts apply to the LRZA sync's clients today, for the LRZA and the Query Directory: a transaction of
  100 entries must complete within the 30 s header timeout (QD-15). The other clients, the mCSD sync's included, have
  none yet ([L7](index.html#current-limitations)).
