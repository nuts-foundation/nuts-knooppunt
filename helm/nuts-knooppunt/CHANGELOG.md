# Changelog

All notable changes to the nuts-knooppunt Helm chart will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Several Knooppunt instances (`replicaCount` above 1, or autoscaling) can sync the LRZA into one Query Directory: they
  take turns through a lock in the Query Directory. Older versions sync without that lock, so during a rolling upgrade
  an old pod can still run a sync next to a new one, and a stale or deleted resource can then stay in the Query
  Directory until it changes in the LRZA again. That also applies with `replicaCount: 1`, because the default rolling
  update starts the new pod before the old one stops. To rule it out, scale the old release to zero first or use a
  `Recreate` rollout for this upgrade.
- HAPI FHIR configuration properties in `fhir.configExtra`, required by the LRZA sync into the mCSD Query Directory:
  - `hapi.fhir.enforce_referential_integrity_on_write: false` - Accept resources whose references don't resolve yet
  - `hapi.fhir.auto_create_placeholder_reference_targets: true` - Create a placeholder for a missing reference target,
    so the reference is indexed for `_include` and chained search. Placeholders carry the
    `http://hapifhir.io/fhir/StructureDefinition/resource-placeholder` extension.
- Limits on inbound requests:
  - `config.http.public.maxbodysize` and `config.http.internal.maxbodysize` - Largest request body in bytes
    a route reads (defaults: 1 MiB public, 10 MiB internal). A route that reads past it answers `413`, also through
    the `/nuts` proxy, except the mCSD admin forms (`400`); `/mitz/notify` accepts at most 1 MiB.
  - Both HTTP servers now have fixed timeouts (10s to read headers, 60s to read the request, 120s idle) and a 64 KiB
    header limit (`431` above it). The public server also has a 60s write timeout.
  - The internal API now checks the request Content-Type against `openapi.yaml`.
- README: "Ingress hardening" section on body size and rate limits at the ingress or gateway, with
  ingress-nginx annotations as an example.

### Changed
- `/lrza/update`: calls that come in while a sync runs, also on another instance, usually share the next sync. The
  call that runs it gets `status: completed` with its report; a call covered by a sync another call ran gets
  `status: covered` and no counts.
- Internal API: a body over the limit now gets `413` with a FHIR OperationOutcome (issue code `too-long`) instead of
  the `400` for a body that cannot be decoded.
- Internal API: a missing or wrong Content-Type on an operation that takes a body now gets `415` with an
  OperationOutcome. `application/json` is accepted wherever `application/fhir+json` is declared.
- Knooppunt components are turned on or off with `config.<component>.enabled`. Only GF Addressing (`config.lrza`) is
  enabled by default, and it requires `config.lrza.lrzabaseurl`: a default install fails to start until this is set.
- GF Localization (NVI), Mitz, PDP, the mCSD update client and the mCSD admin web interface are disabled by default.
  Set `config.nvi.enabled`, `config.mitz.enabled`, `config.pdp.enabled`, `config.mcsd.enabled` or
  `config.mcsdadmin.enabled` to `true` to use them.
- `config.mcsd` is no longer set by default.
- The bundled PEPs (`pep-zonnebloem`, `pep-plataan`) ask the Knooppunt's PDP for decisions, so they now also need
  `config.pdp.enabled: true`.

## [0.1.3] - 2025-01-12

### Added
- HTTP interface configuration section in values.yaml
  - `config.http.public.address` - TCP address for public HTTP interface (default: `:8080`)
  - `config.http.public.url` - Optional public base URL
  - `config.http.internal.address` - TCP address for internal HTTP interface (default: `:8081`)
  - `config.http.internal.url` - Optional internal base URL
- Complete Nuts Knooppunt application configuration section in values.yaml
  - mCSD (Mobile Care Services Discovery) configuration
  - mCSD Admin configuration
  - MITZ Connector configuration
  - PDP (Policy Decision Point) configuration
- `config.mcsd.adminexclude` - List of FHIR base URLs to exclude from administration directories to prevent self-syncing

### Changed
- Configuration is now rendered into knooppunt.yml ConfigMap for better configuration management

## [0.1.2] - 2024-12-XX

### Added
- HAPI FHIR configuration properties in `fhir.configExtra`:
  - `hapi.fhir.server_id_strategy: UUID` - Generate UUIDs for resources instead of integers
  - `hapi.fhir.store_meta_source_information: SOURCE_URI` - Store meta.source as provided by client
  - `server.tomcat.relaxed-query-chars: |` - Prevent encoding of pipe character in queries
  - `hapi.fhir.version: R4` - Set FHIR version to R4
- `fhir.multitenancy.enabled: false` - Multitenancy configuration option

## [0.1.1] - 2024-12-XX

### Changed
- Updated default nuts-knooppunt image tag from `0.1.2` to `0.2.0`

## [0.1.0] - 2024-11-XX

### Added
- Initial Helm chart release for nuts-knooppunt
- Kubernetes deployment templates
- Service configuration with ClusterIP type
- Ingress support with configurable hostnames and paths
- HTTPRoute support for Gateway API
- Liveness and readiness probes on `/status` endpoint
- Autoscaling configuration (disabled by default)
- ServiceAccount with configurable annotations
- HAPI FHIR subchart integration
  - PostgreSQL database support
  - Configurable storage (5Gi default)
- NUTS Node subchart integration
  - Database secret conversion from postgresql:// to postgres:// scheme
  - Filesystem storage for crypto keys
  - Persistent volume claim support
- Security contexts for pods and containers
- Resource limits and requests (commented out by default)
- Volume and volumeMount support
