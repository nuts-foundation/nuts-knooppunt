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

The Knooppunt requires a FHIR server for the mCSD Query Directory, you can use HAPI FHIR server for this.

## Generic Functions

This chapter describes when/how to deploy specific generic functions of the Knooppunt.

See [CONFIGURATION.md](./CONFIGURATION.md) for detailed configuration options.
Only GF Addressing (LRZA) is enabled by default; see [Components](./CONFIGURATION.md#components) for how to enable the others.

### Addressing

Addressing follows the [GF Care Services Directory IG](https://minvws.github.io/generiekefuncties-docs/en/csd.html).
Care providers' addressing data lives in the LRZA, the national directory. The Knooppunt:

- syncs the LRZA into a local Query Directory, which your EHR applications search, and
- registers your care providers' own Organizations, Locations, HealthcareServices and Endpoints in the LRZA, on behalf
  of your EHR (see [INTEGRATION.md](./INTEGRATION.md#registering-addressing-resources-in-the-lrza)).

Both are on by default (`lrza.enabled`). You need to:

- provide a FHIR server for the Query Directory, and set `lrza.querybaseurl` to it;
- set `lrza.lrzabaseurl` and the mTLS certificate for the LRZA (see [CONFIGURATION.md](./CONFIGURATION.md)).

The Query Directory receives resources before the resources they reference, so its FHIR server must accept and index
unresolved references. For HAPI FHIR, set:

- `hapi.fhir.enforce_referential_integrity_on_write: false`, so the write isn't rejected, and
- `hapi.fhir.auto_create_placeholder_reference_targets: true`, so the reference is indexed for `_include` and chained
  search. HAPI creates a placeholder for the missing target, which the target's own write later fills in. See
  [placeholder resources](./INTEGRATION.md#querying-the-query-directory-placeholder-resources) for how applications
  reading the Query Directory recognize them.

The Helm chart sets both in `fhir.configExtra`. Both are server-wide HAPI settings, so they apply to every tenant on the
same server.

#### Using the mCSD Administration Application

The Knooppunt still contains the mCSD Admin application, a web application to manually manage organizations and
endpoints in an mCSD Directory. It is off by default and isn't part of the GF Care Services Directory IG.

Set [`mcsdadmin.enabled`](./CONFIGURATION.md) to `true` and [`mcsdadmin.fhirbaseurl`](./CONFIGURATION.md) to the FHIR
base URL of the directory to use it.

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

Span names are formatted as `METHOD /path` (e.g. `POST /lrza/update`). The component can be identified from the path prefix (`/lrza/*`, `/nvi/*`, `/pdp/*`) and filtered using the `http.target` tag.

See [CONFIGURATION.md](./CONFIGURATION.md) for all tracing options.
