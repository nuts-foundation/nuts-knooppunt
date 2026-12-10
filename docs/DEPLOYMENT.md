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

The Knooppunt requires FHIR servers for the mCSD Directories and the Policy Information Point. You can use any FHIR
server that meets the [Knooppunt FHIR server requirements IG](../ig/input/pagecontent/index.md) (`ig/`); the Knooppunt is tested against HAPI FHIR. Check your server with the IG's
conformance test suite (`test/conformance`) before going live.

## Generic Functions

This chapter describes when/how to deploy specific generic functions of the Knooppunt.

See [CONFIGURATION.md](./CONFIGURATION.md) for detailed configuration options.
Only GF Addressing (LRZA) is enabled by default; see [Components](./CONFIGURATION.md#components) for how to enable the others.

### Addressing

Addressing follows the [GF Care Services Directory IG](https://build.fhir.org/ig/minvws/generiekefuncties-docs/branches/1.0.0/en/csd.html).
Care providers' addressing data lives in the LRZA, the national directory. The Knooppunt:

- syncs the LRZA into a local Query Directory, which your EHR applications search, and
- registers your care providers' own Organizations, Locations, HealthcareServices and Endpoints in the LRZA, on behalf
  of your EHR (see [INTEGRATION.md](./INTEGRATION.md#registering-addressing-resources-in-the-lrza)).

Both are on by default (`lrza.enabled`). You need to:

- provide a FHIR server for the Query Directory, and set `lrza.querybaseurl` to it;
- set `lrza.lrzabaseurl` and the mTLS certificate for the LRZA (see [CONFIGURATION.md](./CONFIGURATION.md)).

The Query Directory must meet the [Knooppunt FHIR server requirements IG](../ig/input/pagecontent/index.md) (`ig/`):
for example, it must accept and index references to resources that don't exist yet. For HAPI FHIR, its
[Running on HAPI FHIR](../ig/input/pagecontent/hapi.md) page lists the settings; the Helm chart sets them in
`fhir.configExtra`.

#### Optional: an mCSD federation of directories

The Knooppunt also supports the older federated model, which the GF IG doesn't use. Each care organization publishes
its data in its own mCSD Administration Directory, and Knooppunten find those through a Root Administration Directory
and copy them into their Query Directories. It is off by default. To take part:

- enable the mCSD update client (`mcsd.enabled`), and configure the Root Administration Directory
  (`mcsd.admin.<key>.fhirbaseurl`) and the Query Directory (`mcsd.query.fhirbaseurl`);
- provide a FHIR server for your own Administration Directory, which other Knooppunten read. You can manage it with the
  embedded mCSD Admin application (below), or outside the Knooppunt, for example by syncing it from an existing
  database or ERP system.

The mCSD sync adds requirements for the Query Directory, and the Administration Directory has its own; both are in
the [IG](../ig/input/pagecontent/index.md). One multi-tenant HAPI server can host both directories, as separate
partitions.

##### Using the mCSD Administration Application

The Knooppunt contains a web application to manage the mCSD Administration Directory entries, e.g. to create
organizations and endpoints. Set [`mcsdadmin.enabled`](./CONFIGURATION.md) to `true` and
[`mcsdadmin.fhirbaseurl`](./CONFIGURATION.md) to the FHIR base URL of the Administration Directory.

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
