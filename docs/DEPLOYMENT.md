# Deployment

This page describes how to deploy the Knooppunt.

The diagrams on this page were created using [Structurizr](https://structurizr.com/), files are generated using `generate.sh`.

## Overview

![structurizr-GF_SystemContext.svg](images/structurizr-GF_SystemContext.svg)

### Deployment
The diagram below shows which containers must be deployed.

![structurizr-DataExchange_ContainerDiagram.svg](images/structurizr-DataExchange_ContainerDiagram.svg)

### Per Generic Function
The following sections show the containers involved per generic function.

#### GF Addressing

![structurizr-GF_Addressing_ContainerDiagram.svg](images/structurizr-GF_Addressing_ContainerDiagram.svg)

#### GF Localization

![structurizr-GF_Localization_ContainerDiagram.svg](images/structurizr-GF_Localization_ContainerDiagram.svg)

#### GF Authentication
![structurizr-GF_Authentication_ContainerDiagram.svg](images/structurizr-GF_Authentication_ContainerDiagram.svg)

#### GF Authorization
![structurizr-GF_Authorization_ContainerDiagram.svg](images/structurizr-GF_Authorization_ContainerDiagram.svg)

### Technology

The Knooppunt is provided as a Docker image: `docker pull ghcr.io/nuts-foundation/nuts-knooppunt:0.1.2`
(see the [repository](https://github.com/nuts-foundation/nuts-knooppunt/pkgs/container/nuts-knooppunt)) for the latest version.

Refer to the Nuts node documentation for details on how to set up and configure the embedded Nuts node.

The Knooppunt requires a FHIR server for the mCSD Directories, you can use HAPI FHIR server for this.

## Generic Functions

This chapter describes when/how to deploy specific generic functions of the Knooppunt.

See [CONFIGURATION.md](./CONFIGURATION.md) for detailed configuration options.
Only GF Addressing (LRZA) is enabled by default; see [Components](./CONFIGURATION.md#components) for how to enable the others.

### Addressing

To participate in the addressing generic function Knooppunt will connect to several FHIR APIs to synchronize data, according to the mCSD profile:
- a Root Administration Directory, authoritative on care organizations and their Administration Directory endpoints,
- Administration Directories of care organizations, discovered through the Root Administration Directory.
- a local Query Directory where the synchronisation process will put data received from other organisations

For your own Knooppunt, you need to:
- provide a FHIR API for the Query Directory
- provide a FHIR API for the Administration Directory, containing your care organization registrations, that other Knooppunt instances can query.
    - You can use the embedded mCSD Admin Editor web application (`/mcsdadmin`) to maintain this directory.
- configure the Root Administration Directory

A multi tenant HAPI server can be used for hosting both the admin and query directory. We recommend to keep this data
separate, but you can choose to combine the data in a single tenant if so desired.

The Query Directory receives resources before the resources they reference, so its FHIR server must accept and index
unresolved references. For HAPI FHIR, set:

- `hapi.fhir.enforce_referential_integrity_on_write: false`, so the write isn't rejected, and
- `hapi.fhir.auto_create_placeholder_reference_targets: true`, so the reference is indexed for `_include` and chained
  search. HAPI creates a placeholder for the missing target, which the target's own write later fills in. See
  [placeholder resources](./INTEGRATION.md#querying-the-query-directory-placeholder-resources) for how applications
  reading the Query Directory recognize them.

The Helm chart sets both in `fhir.configExtra`. Both are server-wide HAPI settings, so they apply to every tenant on the
same server.

Several Knooppunt instances can sync the LRZA into one Query Directory: they take turns through a lock in the Query
Directory (see [LRZA synchronization and restarts](./INTEGRATION.md#lrza-synchronization-and-restarts)). The lock uses
`Bundle.entry.request.ifMatch` in transactions, so the Query Directory's FHIR server must reject the whole transaction
when a version doesn't match, also when another transaction changed the resource in between, and must not answer reads
from a stale replica. Every sync takes the lock, so this also holds for a single instance. HAPI FHIR 7.2.0, 8.2.0 and
9.0.0 were checked by hand on PostgreSQL and on H2 (the check that a transaction is rejected at commit on PostgreSQL
only). `Test_QueryDirectoryLockContract` in `test/e2e/lrza` checks the If-Match behavior the lock relies on against the
HAPI image the e2e tests run.

#### Using the mCSD Administration Application

The Knooppunt contains a web-application to manually manage the mCSD Administration Directory entries (e.g. create organizations and endpoints).
This web-application uses the mCSD Administration Directory FHIR API to create/update/delete these resources.

Set [`mcsdadmin.enabled`](./CONFIGURATION.md) to `true` and [`mcsdadmin.fhirbaseurl`](./CONFIGURATION.md) to the FHIR base URL of the mCSD Administration Directory to use the embedded mCSD Admin (web-)Application.

> **_NOTE:_**
> Alternatively, the vendor can choose to manage the mCSD Administration Directory outside the Knooppunt,
> for example through an existing care organization/endpoint database or API.
>
> Examples when a vendor doesn't manage the mCSD Administration Directory through the embedded mCSD Admin (web-)Application include:
> - the vendor manages its mCSD information directly in a database (e.g. an SQL database)
> - the vendor syncs its mCSD information from another system (e.g. an ERP system) to the mCSD Administration Directory

### Localization

To enable the NVI-endpoint of the Knooppunt, you need to provide a base URL for the NVI service, as provided by the ministry of health (VWS).

Set [`nvi.enabled`](./CONFIGURATION.md) to `true` and [`nvi.baseurl`](./CONFIGURATION.md) to the base URL of the NVI service.

> **_NOTE:_** During preliminary testing, an example NVI is available on this URL:
>    ```
>    https://knooppunt-test.nuts-services.nl/nvi
>    ```

### Inbound data requests

To handle inbound data requests, you need to deploy a Policy Enforcement Point (PEP) in front of the Knooppunt.
This is typically a reverse proxy that performs authentication and authorization of incoming requests.

An example PEP using NGINX [can be found here](../pep).

#### Nuts node
The Knooppunt can be deployed with an embedded Nuts node. If a vendor has an existing Nuts node,
or wants to have the Nuts node deployed separately, the Knooppunt can use that Nuts node instead.

Use [`nuts.enabled`](./CONFIGURATION.md) to configure the embedded or existing Nuts node.

Note that you MUST configure the `url` (or `NUTS_URL`) property in the Nuts configuration to point to the **publicly accessible** base URL of the Knooppunt (the URL under which other Nuts nodes and clients can reach it). This is the URL the Nuts node advertises externally.
The Knooppunt runs the embedded Nuts node on `/nuts`, so if the Knooppunt is publicly reachable at `https://knooppunt.example.com/`, the Nuts node URL must be `https://knooppunt.example.com/nuts` (not an internal-only address such as `http://knooppunt:8080/nuts`).

### Tracing

The Knooppunt supports distributed tracing using OpenTelemetry. Traces can be sent to any OTLP-compatible collector (e.g. Jaeger, Grafana Tempo, or a vendor's existing observability platform).

To enable tracing, set [`tracing.otlpendpoint`](./CONFIGURATION.md) to the address of your OTLP collector.

Span names are formatted as `METHOD /path` (e.g. `POST /mcsd/update`). The component can be identified from the path prefix (`/mcsd/*`, `/nvi/*`, `/pdp/*`) and filtered using the `http.target` tag.

See [CONFIGURATION.md](./CONFIGURATION.md) for all tracing options.
