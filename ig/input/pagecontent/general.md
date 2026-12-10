These requirements apply to every FHIR server you run for the Knooppunt: the [Query Directory](query-directory.html),
and if you use them, the [Policy Information Point](pip.html) and the [Administration Directory](administration-directory.html).

| ID | Requirement | Level | Test | Source |
|---|---|---|---|---|
| GEN-01 | The server SHALL support FHIR R4 (4.0.1) in JSON, for both requests and responses. | SHALL | A | `lib/fhirutil/client.go` |
| GEN-02 | The server SHALL return `next` links as absolute URLs under the base URL the Knooppunt is configured with. | SHALL | A | `fhirclient.Paginate` (`searching.go`) |
| GEN-03 | The server SHALL support search by GET, with the parameters in the query string. | SHALL | A | `fhirutil.QueryDirectoryClientConfig`, `AdministrationDirectoryClientConfig`, `PIPClientConfig` |
| GEN-04 | The server SHALL accept an unencoded pipe character in a token search value. | SHALL | A | EHR applications, `pep/` |
| GEN-05 | The server SHOULD return an OperationOutcome with every error, and SHOULD NOT return one with error or fatal issues in a 2xx response. | SHOULD | A | `go-fhir-client` (`operation_outcome.go`) |
| GEN-06 | The server SHALL keep each response body, such as a search page or a transaction response, under 10 MiB. | SHALL | M | `fhirclient.DefaultConfig` (`MaxResponseSize`) |
| GEN-07 | The server SHALL NOT answer a request with `Cache-Control: no-cache` from cached search results. | SHALL | A | `fhirutil.ClientConfig` |
| GEN-08 | The server SHOULD send the response headers within 30 seconds and the whole response within 2 minutes. | SHOULD | M | `lib/httpclient` |
| GEN-09 | OperationOutcome diagnostics SHOULD NOT contain patient data. | SHOULD | M | `lib/fhirutil/redact.go` |
{: .grid}

### Notes

#### GEN-02

Other next links are refused. Scheme, host, port and path must all match. Behind a reverse proxy, build links from
the public URL, not the internal one ([L6](index.html#current-limitations)).

#### GEN-03

The mCSD Admin application searches by POST instead ([AD-M2](administration-directory.html#managed-through-the-mcsd-admin-application)).

#### GEN-04

EHR applications often send the pipe unencoded, and the PEP passes their requests on unchanged.

#### GEN-05

A 2xx response with such an OperationOutcome is treated as a failure.

#### GEN-06

Larger responses are refused. Search pages hold 100 resources, and transactions up to 1000 entries. Check this if
your directory holds large resources, such as embedded photos.

#### GEN-07

The mCSD Admin application sends this header to see its own changes immediately. HAPI FHIR otherwise reuses search
results for 60 seconds. The syncs don't send it ([L12](index.html#current-limitations)).

#### GEN-08

Only the LRZA sync applies these timeouts today ([L7](index.html#current-limitations)).

#### GEN-09

Known patterns are removed from diagnostics before logging, but not every kind of patient data can be recognized.
