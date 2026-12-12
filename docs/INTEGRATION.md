# Knooppunt Integration Guide

This document describes how to integrate with the Knooppunt.

## Table of Contents

- [Addressing](#addressing)
    - [LRZA synchronization and restarts](#lrza-synchronization-and-restarts)
    - [Registering addressing resources in the LRZA](#registering-addressing-resources-in-the-lrza)
- [Localization (NVI)](#nvi)
- [Online Consent (MITZ)](#consent-mitz)
- [Authentication](#authentication)
- [Authorization](#authorization)
    - [Prerequisites](#prerequisites)
    - [Evaluation](#evaluation)
    - [Explicit consent using MITZ](#explicit-consent-using-mitz-de-gesloten-vraag)
    - [Policy Information Point](#policy-information-point)
    - [Security Considerations](#security-considerations)

---

## Addressing

This chapter describes how to integrate with the addressing generic function of the Knooppunt,
based on the mCSD (Mobile Care Services Discovery) profile. It provides the following:

- Synchronization from remote mCSD Administration Directories to your local mCSD Query Directory, so it can be used to
  find organizations, endpoints, etc.
- Optional: an embedded mCSD Administration Directory web application to manage your local mCSD Administration
  Directory.

### Pre-requisites

You need to provide an mCSD Administration Directory, which is typically:

- A FHIR façade over an existing database or API, or
- a FHIR server (e.g. HAPI FHIR) in which mCSD resources are managed, either:
    - manually, e.g. using the embedded mCSD Admin web application (configure `mcsdadmin.fhirbaseurl`),
    - synchronized from another source in some way.

You also need to provide a FHIR server as mCSD Query Directory, to which mCSD resources are synchronized, e.g. HAPI
FHIR.

Then, configure:

- the Root Administration Directory to synchronize from (`mcsd.admin.<key>.fhirbaseurl`),
- the local Query Directory to synchronize to (`mcsd.query.fhirbaseurl`), and
- (optional) directories to exclude from synchronization (`mcsd.adminexclude`), which is useful to prevent
  self-referencing loops when your own query directory appears as a discovered Endpoint.

### Triggering synchronization

To synchronize remote mCSD Directories to your local query directory, use the following endpoint to trigger a
synchronization (requires `mcsd.enabled: true`):

```http
POST http://localhost:8081/mcsd/update
```

It will return a JSON report of the update per mCSD Administration Directory that was synchronized from, e.g.:

```json
{
  "https://example.com/mcsd": {
    "created": 1,
    "updated": 5,
    "deleted": 0,
    "warnings": [
      "Some-warning-message"
    ],
    "errors": [
      "Some-error-message"
    ]
  }
}
```

### Using the mCSD Administration Application

The Knooppunt contains a web-application to manually manage the mCSD Administration Directory entries (e.g. create
organizations and endpoints).

You can find the mCSD Admin application (requires `mcsdadmin.enabled: true`) at:

```http
http://localhost:8080/mcsdadmin
```

### Querying the Query Directory: placeholder resources

Synchronization writes resources into the Query Directory before the resources they reference: an Organization and its
Endpoints reference each other, and the LRZA sync applies each page of results as its own transaction. So that such a
reference is still found by `_include` and chained search once its target arrives, the Query Directory (HAPI FHIR with
`hapi.fhir.auto_create_placeholder_reference_targets: true`, see [DEPLOYMENT.md](./DEPLOYMENT.md#addressing)) creates a
*placeholder* for a missing target, which the target's own write later fills in.

A placeholder has only an id and this extension:

```json
{
  "resourceType": "Endpoint",
  "id": "4bb9f06f-224b-5550-91fa-babfe9bb7d70",
  "extension": [
    {
      "url": "http://hapifhir.io/fhir/StructureDefinition/resource-placeholder",
      "valueBoolean": true
    }
  ]
}
```

Normally a placeholder exists only during a synchronization run. It stays when a reference points at a resource the
source directory doesn't publish, so applications reading the Query Directory should not assume every resource is
complete:

- **Ignore resources carrying the extension above.** This applies in particular to resources returned through
  `_include` or read by following a reference, which can be placeholders.
- **Search on elements the profile requires** where you can, e.g. `Endpoint?status=active` or
  `Organization?identifier=<system>|<value>`. A placeholder has none of them, so it never matches. Note that
  `:missing` searches do not find placeholders, because HAPI doesn't index missing elements by default.

Because a placeholder already exists when its target arrives, the synchronization report counts that write as
`updated` rather than `created`.

### LRZA synchronization and restarts

- **First sync** into an empty Query Directory is a full sync. **Later syncs**, also after a restart, read only the
  changes since then, including deletions.
- The Knooppunt keeps track of this in the Query Directory itself, in a `Basic` resource with code
  `http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-state`. Applications reading the Query
  Directory can ignore it.
- **Several Knooppunt instances can sync into one Query Directory**, for example replicas behind a load balancer. One
  syncs at a time. A call to `/lrza/update` or a sync after a write that comes in while a sync runs, on any instance,
  waits for it, and runs none of its own when an incremental sync that claimed the lock after the call came in has
  completed meanwhile, so such calls usually share the next sync. `/lrza/update` then answers with status `covered` and
  no counts, instead of `completed` with the counts of its own sync. The instances coordinate through a second `Basic`
  resource, with code `http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-lock`, which applications
  can ignore too. An instance that stops releases it if it can reach the Query Directory; one that crashes holds it
  until 10 minutes after its last write (measured by the Query Directory's clock against the waiting instance's, so keep
  their clocks within a few minutes of each other). All instances must have the same `lrza.lrzabaseurl` and
  `lrza.querybaseurl`: the lock, the saved time and the ids of the synced resources are derived from the LRZA base URL,
  so two spellings of the same LRZA don't share a lock.
- **To force a full sync**, delete the sync-state resource, not the lock:
  `DELETE <query directory>/Basic?code=http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-state`.
  Do the same when syncs fail because the saved time is invalid. A sync that runs at that moment can't put it back
  (its save fails), so the next sync is a full one.
- **To start the Query Directory over**, which also removes resources that a full sync no longer sees because they were
  deleted from the LRZA before: stop all Knooppunt instances, delete the lock first
  (`DELETE <query directory>/Basic?code=http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza|sync-lock`,
  repeated until it succeeds), then delete all other resources in the Query Directory, the sync-state resource
  included, and start the instances again. A sync that ran during such a multi-request wipe could save its time after
  writing resources the wipe then deleted, and no later sync would bring those back. Deleting the lock first makes the
  Query Directory reject a write that a stopped instance sent before it stopped and that is still being processed; a
  write stored before that is deleted with the rest.
- **Before expunging the Query Directory or replacing its database**, also restart every replica of the Query
  Directory's FHIR server after stopping the Knooppunt instances, so none of them is still processing a write of a
  stopped instance.
- **The job that calls `/lrza/update`** (cron, say) should not start a run while the previous one still runs: prevent
  overlapping runs at the scheduler (`concurrencyPolicy: Forbid` for a Kubernetes CronJob, otherwise for example
  `flock` around the call). Don't give the call a timeout shorter than a full sync, which can take hours (see
  [CAPACITY.md](../component/lrza/CAPACITY.md)): a cancelled call cancels its sync, and a full sync that is cancelled
  every time never finishes.

### Registering addressing resources in the LRZA

Besides reading the LRZA, the Knooppunt can write to it: your EHR registers and updates the care provider's own
addressable entities (Organization, Location, HealthcareService and Endpoint) through the Knooppunt, which acts as the
ITI-130-NL *Data Source* of the
[GF Care Service Directory IG](https://build.fhir.org/ig/minvws/generiekefuncties-docs/branches/1.0.0/en/csd.html).
It is available whenever the LRZA connection is configured (`lrza.lrzabaseurl`, see
[CONFIGURATION.md](./CONFIGURATION.md)).

The Knooppunt connects to the LRZA as the *authorized party* (the IT vendor): one mTLS certificate serves every tenant.
Before writes succeed, each care provider must grant the vendor a mandate, by registering an `OrganizationAffiliation`
in the LRZA itself (the vendor may not write it). Without it, the LRZA refuses the write with `403`, which the Knooppunt
passes on.

All operations are on the internal interface and require the `X-Tenant-ID` header (see [NVI](#nvi)). Ids are the
LRZA's own: the id the LRZA assigns on create is the id you read, update and withdraw by.

| Operation                                    | Effect                                                                                           |
|----------------------------------------------|--------------------------------------------------------------------------------------------------|
| `POST /lrza/fhir`                            | Transaction Bundle (all-or-nothing). Entries may `POST`, `PUT` or `DELETE`, and refer to each other by `urn:uuid` fullUrl. |
| `POST /lrza/fhir/{resourceType}`             | Create. Returns `201` with `Location` and `ETag`.                                                |
| `GET /lrza/fhir/{resourceType}/{id}`         | Read the current version from the LRZA itself (not the Query Directory), with its `ETag`.         |
| `PUT /lrza/fhir/{resourceType}/{id}`         | Update. Optional `If-Match`.                                                                     |
| `DELETE /lrza/fhir/{resourceType}/{id}`      | Withdraw: a status change, not a delete (see below). Returns the withdrawn resource.             |

For example, registering a FHIR endpoint:

```http
POST http://localhost:8081/lrza/fhir/Endpoint
X-Tenant-ID: http://fhir.nl/fhir/NamingSystem/ura|00000020
Content-Type: application/fhir+json

{
  "resourceType": "Endpoint",
  "status": "active",
  "connectionType": {
    "system": "http://terminology.hl7.org/CodeSystem/endpoint-connection-type",
    "code": "hl7-fhir-rest"
  },
  "payloadType": [
    {
      "coding": [
        {
          "system": "http://fhir.generiekefuncties.nl/csd/CodeSystem/nl-gf-data-categories-cs",
          "code": "Patient"
        }
      ]
    }
  ],
  "address": "https://fhir.example.org/r4"
}
```

and then linking it to the care provider's Organization, using the `ETag` of the version read:

```http
GET http://localhost:8081/lrza/fhir/Organization/e5909595-767e-41c1-9b00-a23ddf33e5d1
X-Tenant-ID: http://fhir.nl/fhir/NamingSystem/ura|00000020

PUT http://localhost:8081/lrza/fhir/Organization/e5909595-767e-41c1-9b00-a23ddf33e5d1
X-Tenant-ID: http://fhir.nl/fhir/NamingSystem/ura|00000020
If-Match: W/"3"
Content-Type: application/fhir+json

{ ...the Organization as read, with the Endpoint added to "endpoint"... }
```

#### Which resources a tenant may write

The LRZA authorizes the Knooppunt's certificate, not the tenant, so the Knooppunt makes sure each tenant only writes its
own resources:

- An Organization belongs to the tenant when it carries the tenant's URA (`urn:oid:2.16.528.1.1007.3.3`), or when its
  `partOf` chain leads to one that does (a department).
- A Location, HealthcareService or Endpoint belongs to the tenant when its `managingOrganization` (Location, Endpoint)
  or `providedBy` (HealthcareService) does.
- An update or withdrawal requires both the current version in the LRZA and the new version to belong to the tenant,
  so a resource can't be moved away from another tenant.
- `Organization.endpoint`, `Location.endpoint` and `HealthcareService.endpoint` may only refer to Endpoints the tenant
  manages, and `HealthcareService.location` and `Location.partOf` only to Locations the tenant manages.
- Resource ids must be FHIR ids (1-64 letters, digits, `-` and `.`); anything else is rejected with `400`.
- Only Organization, Location, HealthcareService and Endpoint can be written: the types the IG lets a Data Source
  write, and the ones whose owner the Knooppunt can check. OrganizationAffiliation (the mandate) is registered by the
  care provider itself, and Provenance resources are created by the Knooppunt.

#### What the Knooppunt fills in

You can send plain FHIR R4; the Knooppunt adds what the IG's profiles require. It never overwrites an element you set.

- The nl-gf profile in `meta.profile` (`http://fhir.generiekefuncties.nl/csd/StructureDefinition/nl-gf-*`).
- URA identifiers: `http://fhir.nl/fhir/NamingSystem/ura` becomes `urn:oid:2.16.528.1.1007.3.3`, with `use=official`
  and the custodian `assigner` the CustodianAssignedIdentifier profile requires.
- A custodian-assigned identifier for a Location, HealthcareService, or Organization without a URA. If you send your own
  identifier for the resource (`system` and `value`, no `assigner`), the tenant is set as its custodian `assigner`, so
  the resource is identifiable in the LRZA by the id your EHR already uses. An update that leaves it out keeps the
  current version's; otherwise one is generated (`urn:ietf:rfc:3986` / `urn:uuid:<uuid>`).
- Endpoint: `managingOrganization` defaults to the tenant's Organization in the LRZA; a `hl7-fhir-rest` Endpoint
  without a FHIR version in `payloadMimeType` gets `application/fhir+json; fhirVersion=4.0`.

#### Withdrawal

The IG asks not to delete resources from the LRZA, so consumers see them go inactive. A `DELETE` (also in a
transaction) is rewritten to an update of the current version: Organization and HealthcareService get `active=false`,
Location `status=inactive`, and Endpoint `status=off` with `period.end` set to now.

#### Optimistic locking

Every update carries an `If-Match`. If you send one, it is forwarded unchanged; if you don't, the Knooppunt sends the
version it read for the ownership check (in a transaction: `request.ifMatch`). When someone else changed the resource
in the meantime, the LRZA answers `412 Precondition Failed`: read the resource again, re-apply your change and retry.

#### Errors

Errors are returned as an `OperationOutcome`. The LRZA's own OperationOutcome is passed through, so you see why it
rejected a request.

| Status        | Meaning                                                                                           |
|---------------|---------------------------------------------------------------------------------------------------|
| `400`         | Malformed request, or a resource type other than Organization, Location, HealthcareService or Endpoint. |
| `403`         | Not the tenant's resource (checked by the Knooppunt), or no mandate (checked by the LRZA). |
| `404`         | The resource doesn't exist in the LRZA.                                                            |
| `412`         | Stale version (see above).                                                                         |
| `422`         | Failed validation, with one issue (and `expression`) per problem; by the Knooppunt or by the LRZA.  |
| `429`, `5xx`  | The LRZA is rate limiting or unavailable. The Knooppunt already retried (`429` always, `5xx` only for reads, updates and withdrawals, never for a create or transaction); `Retry-After` is passed on. |

#### After a write

- When `lrza.querybaseurl` is set, every write requests an LRZA sync into the Query Directory, so the change shows up
  there shortly, without waiting for the next `/lrza/update`. The sync starts about 5 seconds after the write, so a
  burst of writes is picked up by one sync. A sync that fails is retried after 30 seconds, then with a delay that
  doubles up to 5 minutes, until it succeeds.
- When a signing certificate is configured for the tenant (`lrza.registration.signing.<ura>`), the Knooppunt signs the
  stored resource (a detached JWS over its `json#static` canonical form) and registers a Provenance carrying the
  signature. Signing is optional in the IG, so a signing failure doesn't undo the write; the Knooppunt logs it.

## NVI

This chapter describes how to integrate with the NVI (Nederlandse VerwijsIndex) service using the Knooppunt.

The Knooppunt handles BSN pseudonymization transparently: BSNs in `subject.identifier` and search/delete parameters are
converted to NVI transport tokens before forwarding to NVI. You always work with plain BSNs on the Knooppunt side.

### Prerequisites

Before you can use the NVI integration, you need to request the following from iRealisatie:

1. **UZI/mTLS certificate** — used to authenticate to the MinVWS OAuth2 token endpoint. iRealisatie issues this
   certificate for the proeftuin environment.
2. **Test URA number** — a fake URA number assigned to your organization for use in the proeftuin environment.

The test URA must be included in every `List` resource you register, as the `nl-gf-localization-custodian` extension:

```json
{
  "resourceType": "List",
  "extension": [
    {
      "url": "http://minvws.github.io/generiekefuncties-docs/StructureDefinition/nl-gf-localization-custodian",
      "valueReference": {
        "identifier": {
          "system": "http://fhir.nl/fhir/NamingSystem/ura",
          "value": "<your-test-ura>"
        }
      }
    }
  ],
  "..."
}
```

This extension identifies your organization as the custodian of the registration in the NVI.

### Configuration

Three sections in `knooppunt.yml` are required:

```yaml
# NVI service endpoint and audience (URA of the NVI service provider)
nvi:
  enabled: true
  baseurl: "https://nvi.proeftuin.gf.irealisatie.nl/v1-poc/fhir"
  audience: "90000901"

# mTLS client certificate used to authenticate to the MinVWS OAuth2 token endpoint
authn:
  minvws:
    tlscertfile: "/path/to/uzi-certificate.pfx"
    tlskeypassword: "<pfx-password>"
    tokenendpoint: "https://oauth.proeftuin.gf.irealisatie.nl/oauth/token"

# Pseudonymization service used to convert BSNs to NVI transport tokens
pseudo:
  prsurl: "https://pseudoniemendienst.proeftuin.gf.irealisatie.nl"
```

| Property                      | Description                                                              |
|-------------------------------|--------------------------------------------------------------------------|
| `nvi.baseurl`                 | Base URL of the NVI FHIR endpoint                                        |
| `nvi.audience`                | URA of the NVI service provider, used as the pseudonymization audience   |
| `authn.minvws.tlscertfile`    | Path to the UZI/mTLS certificate (PFX or PEM) for OAuth2 authentication  |
| `authn.minvws.tlskeypassword` | Password for the PFX certificate (omit when using separate PEM key file) |
| `authn.minvws.tokenendpoint`  | OAuth2 token endpoint of the MinVWS authorization server                 |
| `pseudo.prsurl`               | Base URL of the pseudonymization service (PRS)                           |

### Required request header: X-Tenant-ID

Every request to the NVI endpoints must include the `X-Tenant-ID` header identifying your organization:

```http
X-Tenant-ID: http://fhir.nl/fhir/NamingSystem/ura|<your-ura>
```

This header is required because BSN pseudonymization is tenant-specific: the Knooppunt uses your URA to generate
transport tokens, so the same BSN produces a different token for each organization. Without this header the
Knooppunt cannot pseudonymize the BSN and will return `400 Bad Request`.

The URA value must match the one you received from iRealisatie (see [Prerequisites](#prerequisites)) and the
`nl-gf-localization-custodian` extension in your `List` resources.

### Registering a List (via Bundle)

To register a `List` resource wrapped in a transaction `Bundle` (see for
example: [nvi.http](/docs/test-scripts/nvi.http)):

```http
POST http://localhost:8081/nvi
Content-Type: application/fhir+json
```

The bundle must contain a `List` resource. The `subject.identifier` BSN is pseudonymized before forwarding.

### Registering a List directly

To register a `List` resource directly without wrapping it in a Bundle (see for
example: [nvi.http](/docs/test-scripts/nvi.http)):

```http
POST http://localhost:8081/nvi/List
Content-Type: application/fhir+json
```

### Reading a List by ID

```http
GET http://localhost:8081/nvi/List/{id}
```

### Searching for List resources

```http
GET  http://localhost:8081/nvi/List?<params>
POST http://localhost:8081/nvi/List/_search
Content-Type: application/x-www-form-urlencoded
```

At least one of the following parameters is required:

| Parameter            | Description                                  |
|----------------------|----------------------------------------------|
| `patient:identifier` | Patient BSN (`<system>\|<value>`)            |
| `subject:identifier` | Subject BSN (`<system>\|<value>`)            |
| `source:identifier`  | Source device identifier (not pseudonymized) |

Additional optional parameters:

| Parameter | Description                                                                                                        |
|-----------|--------------------------------------------------------------------------------------------------------------------|
| `code`    | List category code (`http://minvws.github.io/generiekefuncties-docs/CodeSystem/nl-gf-data-categories-cs\|<value>`) |

BSN values in `patient:identifier` and `subject:identifier` are pseudonymized before forwarding to NVI.

### Deleting a List by ID

```http
DELETE http://localhost:8081/nvi/List/{id}
```

Returns `204 No Content` on success.

### Deleting List resources by parameters

```http
DELETE http://localhost:8081/nvi/List?<params>
```

At least one of the following parameters is required:

| Parameter            | Description                                  |
|----------------------|----------------------------------------------|
| `patient:identifier` | Patient BSN (`<system>\|<value>`)            |
| `subject:identifier` | Subject BSN (`<system>\|<value>`)            |
| `source:identifier`  | Source device identifier (not pseudonymized) |

Additional optional parameters:

| Parameter | Description                                                                                                        |
|-----------|--------------------------------------------------------------------------------------------------------------------|
| `code`    | List category code (`http://minvws.github.io/generiekefuncties-docs/CodeSystem/nl-gf-data-categories-cs\|<value>`) |

BSN values in `patient:identifier` and `subject:identifier` are pseudonymized before forwarding to NVI.
Returns `204 No Content` on success.

The file [nvi.http](/docs/test-scripts/nvi.http) in the repository contains additional examples.

## Consent MITZ

The Knooppunt acts as a gateway that simplifies MITZ integration by:

- **Abstracting complexity**: Handles technical details like mTLS authentication and FHIR validation
- **Providing unified APIs**: Offers consistent FHIR-based endpoints
- **Managing authentication**: Handles client certificates and service-to-service authentication
- **Configuration-based endpoints**: Uses configured notification endpoints for subscriptions

### Architecture

```
┌──────────────┐         HTTP/FHIR          ┌─────────────┐       HTTPS/mTLS      ┌──────────────┐
│              │  ────────────────────────► │             │  ───────────────────► │              │
│  Your EHR/   │                            │  Knooppunt  │                       │     MITZ     │
│  XIS System  │  ◄──────────────────────── │             │  ◄─────────────────── │  (Consent)   │
│              │                            │             │                       │              │
└──────────────┘                            └─────────────┘                       └──────────────┘
```

### Endpoints on the knooppunt

| Endpoint             | Method | Purpose                                   |
|----------------------|--------|-------------------------------------------|
| `/mitz/Subscription` | POST   | Create a consent subscription             |
| `/mitz/notify`       | POST   | Receive consent notifications (from MITZ) |

### Creating a Consent Subscription

Subscribe to consent notifications.

#### Request

```bash
curl -X POST http://localhost:8081/mitz/Subscription \
  -H "Content-Type: application/fhir+json" \
  -d '{
    "resourceType": "Subscription",
    "status": "requested",
    "reason": "OTV",
    "criteria": "Consent?_query=otv&patientid=123456789&providerid=00000001&providertype=Z3",
    "channel": {
      "type": "rest-hook",
      "payload": "application/fhir+json"
    }
  }'
```

#### Request Fields

**Required**:

- `status`: Must be `"requested"`
- `reason`: Must be `"OTV"` (Ontvangen Toestemmingen Vraag)
- `criteria`: Query string with:
    - `patientid`: Patient BSN (9 digits)
    - `providerid`: Provider URA (8 digits)
    - `providertype`: Healthcare provider type (e.g., `Z3` for hospitals)
- `channel.type`: Must be `"rest-hook"`

**Optional**:

- `channel.endpoint`: Notification callback URL (uses configured `notify_endpoint` if omitted)
- `channel.payload`: Content type (defaults to `"application/fhir+json"`)

#### Response

```json
{
  "resourceType": "Subscription",
  "id": "8904A5ED-713A-4A63-9B24-954AC7B7052D",
  "status": "requested",
  "reason": "OTV",
  "criteria": "Consent?_query=otv&patientid=123456789&providerid=00000001&providertype=Z3",
  "channel": {
    "type": "rest-hook",
    "endpoint": "https://platform.example.com/mitz/notify",
    "payload": "application/fhir+json"
  }
}
```

**HTTP Status**: 201 Created

### Notification Endpoint Configuration

The Knooppunt must be configured with a notification endpoint URL where MITZ will send consent change notifications.

#### Configuration

Set the `notify_endpoint` in your Knooppunt configuration (`knooppunt.yml`):

```yaml
mitz:
  enabled: true
  mitzbase: "https://tst-api.mijn-mitz.nl/tst-us/mitz"
  notify_endpoint: "https://your-platform.example.com/mitz/notify"
  # ... other MITZ settings
```

#### Endpoint Requirements

- **URL**: The endpoint URL where MITZ should send consent change notifications
- **Publicly accessible**: Must be reachable from MITZ infrastructure
- **Allow-listed**: Must be allow-listed by the MITZ team.
- **HTTPS recommended**: Use HTTPS for secure communication

#### Endpoint Precedence

1. **Explicit endpoint in request**: If `channel.endpoint` is provided in the subscription request, it takes precedence
2. **Configured endpoint**: If no endpoint is provided in the request, the configured `notify_endpoint` is used
3. **Missing endpoint**: If neither is provided, a warning is logged and the subscription may fail at MITZ

**Recommendation**: Always configure `notify_endpoint` to ensure subscriptions work without requiring clients to specify
endpoints.

### Subscription Behavior

1. **Validation**: Knooppunt validates the subscription meets MITZ requirements
2. **Extension Addition**: Automatically adds gateway and source system OIDs
3. **Endpoint Setting**: Uses configured `notify_endpoint` if no endpoint provided in request (
   see [Notification Endpoint Configuration](#notification-endpoint-configuration))
4. **Forwarding**: Sends subscription to MITZ with mTLS authentication
5. **Response**: Returns created subscription with ID

### Notification Handling

When consent changes occur, MITZ sends notifications to the configured endpoint, which is the Knooppunt's
`/mitz/notify`.

The Knooppunt does not interpret a notification, and it does not authenticate its sender: `/mitz/notify` is on the
public interface and takes a `POST` from anyone who can reach it. A notification larger than 1 MiB is answered `413`.
Any other is acknowledged with `204` and discarded, unless `mitz.notifyforwardurl` is set. With that setting it relays
the notification to the configured URL:

- the body is sent on unchanged, with the `Content-Type` it arrived with, in one `POST`;
- the relay has a timeout of 5 seconds, and the Knooppunt does not retry it;
- MITZ is answered `204` once the target answered with a 2xx, and `502` in every other case: the target could not be
  reached, answered late, redirected, or answered with another status.

MITZ retries a notification it got no acknowledgement for until it is delivered (PvE Aansluiting Uitwisselingssystemen
3.8.0, AUS-TR-e0150). A `502` after a timeout does not mean the target did not process the notification: it may have,
and answered too late, so the target can receive it again. The relay holds nothing itself. The MITZ implementation
guide (Migreren-Abonneren-Notificeren-Registreren Toestemming 3.8.0.ad1) has an exchange system buffer a notification,
answer MITZ, and deliver it to the source system on its own; this relay attempts delivery synchronously, acknowledges
with `204` only after the target's 2xx, and otherwise answers `502`, leaving redelivery to MITZ.

The relay passes on whatever reaches `/mitz/notify`, so restrict who can reach it before you set
`mitz.notifyforwardurl`, at the edge where your deployment terminates TLS: require mutual TLS and accept only MITZ's
own PKIoverheid certificate, not every certificate its CA issued. MITZ authenticates with that certificate on the
connections it sets up as well (PvE Aansluiting Uitwisselingssystemen 3.8.0, AUS-BVL-e4010). The Knooppunt cannot do
this itself, because it does not see that edge. The target receives the notification as unauthenticated input and
should treat it so: check what it acts on, and expect duplicates and notifications it did not ask for.

```yaml
mitz:
  notifyendpoint: "https://knooppunt.example.com/mitz/notify"
  notifyforwardurl: "https://ehr.example.com/consent-notifications"
```

## Authentication

This chapter describes how to use the Knooppunt to authenticate data exchanges.

The generic functions have not specified authentication and authorization yet. Until they do, the Knooppunt uses what
the Nuts node offers: the requesting organization proves who it is with the credentials in its wallet, and states the
rest in self-asserted credentials, such as who its end user is and, where the use case asks for it, the patient's
enrollment. Which credential types those are depends on the authorization server's access policy: the default policy for
`medicatieoverdracht-gf` expects a `HealthCareProfessionalDelegationCredential` and a `PatientEnrollmentCredential`, the
GF Sandbox's bgz policy a `NutsEmployeeCredential`. Nothing verifies a self-asserted credential beyond the
organization's own identity: the organization vouches for it, whatever the credential type is called. This is an interim
solution: once the generic functions specify authentication and authorization, the Knooppunt implements that instead.

The EHR will need to:

- Use the Knooppunt to request access tokens for data exchanges
- Pass what the use case asks for, such as the end user and the patient's enrollment, as self-asserted credentials in
  that request

The Knooppunt will:

- Perform access token requests at remote EHRs for outbound data exchanges (Nuts node).
- Validate the credentials of the requesting party for inbound data exchanges (Nuts node).

For more information on the Knooppunt's authentication endpoints, see
the [Nuts node API reference](https://nuts-node.readthedocs.io/en/v6.2/pages/integrating/api.html).

### Getting an access token

Use the Nuts node's "request service access token" endpoint to get an access token:

```http
POST http://localhost:8081/nuts/auth/v2/{subjectID}/request-service-access-token
Content-Type: application/json

{
  "authorization_server": "https://example.com/oauth2",
  "scope": "medicatieoverdracht-gf",
  "credentials": [
    {
      "@context": ["https://www.w3.org/2018/credentials/v1"],
      "type": ["VerifiableCredential", "HealthCareProfessionalDelegationCredential"],
      "credentialSubject": {
        "registeredBy": "http://fhir.nl/fhir/NamingSystem/uzi-nr-pers|000012345",
        "roleCode": "http://fhir.nl/fhir/NamingSystem/role-code-pers|01.015",
        "facilityType": "Z3"
      }
    },
    {
      "@context": ["https://www.w3.org/2018/credentials/v1"],
      "type": ["VerifiableCredential", "PatientEnrollmentCredential"],
      "credentialSubject": {
        "patientId": "http://fhir.nl/fhir/NamingSystem/bsn|{bsn}",
        "registeredBy": "urn:oid:2.16.528.1.1007.3.1.12345"
      }
    }
  ]
}
```

The `credentials` are self-asserted: leave out `issuer` and `credentialSubject.id`, the Nuts node fills both in with the
requester's DID. Which credentials an authorization server expects depends on its access policy; the example matches
the default policy for `medicatieoverdracht-gf` (`config/policy/accesspolicy.json`).

Note that to successfully negotiate an access token, the local Nuts node must have been loaded with the right
credentials.
Which credentials are required, depends on the use case.

### Verifying access tokens

Use the token introspection endpoint to verify the access token:

```http
POST http://localhost:8081/nuts/auth/v2/accesstoken/introspect
Content-Type: application/x-www-form-urlencoded

token=eyJhbGciOi...
```

The response contains claims about the requesting party and, if the request carried them, about the end user.

Example:

```json
{
  "active": true,
  "client_id": "https://nodeB/oauth2/vendorB",
  "cnf": {
    "jkt": "ESawEozHRACsFtrnGysiMwUu2vz9jpeWNToSBEBa9CQ"
  },
  "exp": 1771330157,
  "iat": 1771329257,
  "iss": "https://nodeA/oauth2/vendorA",
  "scope": "test",
  "organization_ura": "12345678",
  "organization_name": "Hospital East",
  "organization_city": "Amsterdam",
  "user_id": "87654321",
  "user_role": "01.041"
}
```

Note that the returned fields depend on the Nuts Access Policy that was loaded in the Knooppunt.

## Authorization

This chapter describes how to use the Knooppunt to support in making authorization decisions for data exchanges using
its policy decision
point (PDP). The PDP is called by the Policy Enforcement Point (PEP) on every inbound request.
The PEP passes the [token introspection result](#verifying-access-tokens) together with details about the incoming
request to the PDP, which then returns an allow/deny decision.

The supported policies are embedded, and can be found in `/component/pdp/policies`.

### Prerequisites

- **Policy enforcement point (PEP)**: a reverse proxy (e.g. NGINX or HAProxy) that introspects incoming access tokens
  and calls the PDP. A reference NGINX implementation is available in the [/pep](/pep) directory.
- **Policy information point (PIP)**: a FHIR R4 REST-compatible API for:
    - policies that use implicit consent (e.g. eOverdracht)
    - policies that use explicit consent from Mitz, which require looking up the patient BSN from the FHIR resource ID.
- **MITZ**: the MITZ module must be configured for policies that require explicit patient consent (implemented through
  MITZ' _gesloten vraag_)

### Evaluation

The PDP evaluates the request against the policies associated with the provided scopes. The checks performed depend
on the policy; examples include FHIR Capability Statement conformance, required search parameters, explicit patient
consent, and implicit consent (_veronderstelde toestemming_).

The endpoint can be reached on the internal port (`:8081`) of Knooppunt on `/pdp/v1/data/knooppunt/authz`.

#### PDP Request

The request must be in JSON format, and can contain the following properties:

| Field                                 | Required | Description                                                                                                         | Example                                          |
|---------------------------------------|----------|---------------------------------------------------------------------------------------------------------------------|--------------------------------------------------|
| `subject.scope`                       | Required | Space-separated OAuth scopes that determine which policies are evaluated                                            | `"bgz"`                                          |
| `subject.client_id`                   | Optional | Client identifier from the access token                                                                             | `"https://example.com/oauth2"`                   |
| `subject.organization_ura`            | Required | URA of the requesting organization                                                                                  | `"00000666"`                                     |
| `subject.organization_name`           | Optional | Name of the requesting organization                                                                                 | `"Hospital West"`                                |
| `subject.organization_facility_type`  | Optional | Facility type code of the requesting organization                                                                   | `"Z3"`                                           |
| `subject.user_id`                     | Optional | Identifier of the end user; omit if no user is involved                                                             | `"000095254"`                                    |
| `subject.user_role`                   | Optional | Role code of the end user; omit if no user is involved                                                              | `"01.015"`                                       |
| `request.method`                      | Required | HTTP method                                                                                                         | `"GET"`                                          |
| `request.protocol`                    | Required | HTTP protocol version                                                                                               | `"HTTP/1.0"`                                     |
| `request.path`                        | Required | Request path without query string                                                                                   | `"/Patient"`                                     |
| `request.query_params`                | Optional | Query parameter names mapped to arrays of values                                                                    | `{"_include": ["Patient:general-practitioner"]}` |
| `context.connection_type_code`        | Required | Type of connection; use `hl7-fhir-rest` for FHIR REST APIs                                                          | `"hl7-fhir-rest"`                                |
| `context.data_holder_organization_id` | Required | URA of the organization that holds the data being requested                                                         | `"00000659"`                                     |
| `context.data_holder_facility_type`   | Optional | Facility type code of the data-holding organization                                                                 | `"Z3"`                                           |
| `context.patient_bsn`                 | Optional | BSN of the patient; may be omitted if the PIP is configured and the patient ID can be derived from the request path | `"900186021"`                                    |

The `subject` can be set directly to the claims from the token introspection response (
see [Verifying access tokens](#verifying-access-tokens)) — no transformation needed.

An example requests looks like this:

```http request
POST http://localhost:8081/pdp/v1/data/knooppunt/authz
Content-Type: application/json

{
  "input": {
    "subject": {
      "user_id": "000095254",
      "user_role": "01.015",
      "organization_ura": "00000666",
      "organization_facility_type": "Z3",
      "scope": "bgz"
    },
    "request": {
      "method": "GET",
      "protocol": "HTTP/1.0",
      "path": "/Patient",
      "query_params": {
        "_include": ["Patient:general-practitioner"]
      }
    },
    "context": {
      "data_holder_organization_id": "00000659",
      "data_holder_facility_type": "Z3",
      "connection_type_code": "hl7-fhir-rest"
    }
  }
}
```

The file [pdp.http](/docs/test-scripts/pdp.http) in the repository contains additional examples.

#### PDP Response

The response is a JSON object. The PEP must use the root `allow` field to allow or deny access.

The `policies` field is informational (e.g. for logging) and shows the result per policy.

| Field                                   | Description                                           |
|-----------------------------------------|-------------------------------------------------------|
| `allow`                                 | `true` if the request is allowed, `false` otherwise   |
| `policies`                              | Object containing the result per evaluated policy     |
| `policies.<name>.allow`                 | Whether this policy allowed the request               |
| `policies.<name>.reasons`               | Array of reasons explaining the decision              |
| `policies.<name>.reasons[].code`        | Reason code (e.g. `not_allowed`, `pip_error`, `info`) |
| `policies.<name>.reasons[].description` | Human-readable explanation                            |

Example response:

```json
{
  "allow": true,
  "policies": {
    "bgz": {
      "allow": true,
      "reasons": [
        {
          "code": "info",
          "description": "MITZ consent granted"
        }
      ]
    }
  }
}
```

### Explicit consent using MITZ (_de gesloten vraag_)

Some policies like `bgz` query MITZ (_de gesloten vraag_) to verify whether the patient has given consent for this
exchange.

For this to work you will need to configure the Mitz module of Knooppunt and integrate a policy information point (see
above). Otherwise, access will be rejected.

### Policy Information Point

To come to a policy decision the PDP might need additional information from a policy information point (PIP).

Read our [configuration guide](/docs/CONFIGURATION.md) to see the options for configuring this endpoint.

The PIP must be a FHIR R4 REST-compatible API. It is called exclusively by the Knooppunt and should not be
directly accessible to external parties (see [Security Considerations](#security-considerations)). If the EHR
exposes a single FHIR API that also serves as the PIP, other access control meeans on the EHR side should prevent
unauthorized use of the PIP endpoints.

The PIP must support the following capabilities:

| # | Capability             | Endpoint                                        | Required                                          |
|---|------------------------|-------------------------------------------------|---------------------------------------------------|
| 1 | Patient BSN lookup     | `GET /Patient/{id}?_elements=identifier`        | Always                                            |
| 2 | Implied consent search | `GET /Consent?data={ResourceType}/{resourceId}` | Always                                            |
| 3 | Resource content fetch | `GET /{ResourceType}/{id}`                      | Only when `pdp.pip.resourcecontentenabled = true` |

A FHIR CapabilityStatement for the PIP server is available at
[/docs/pip-capability-statement.json](/docs/pip-capability-statement.json).

#### Patient BSN Lookup

The PDP performs the following call to resolve a patient resource ID to a BSN:

```http
GET /Patient/{id}?_elements=identifier
```

The PDP looks for an identifier with system `http://fhir.nl/fhir/NamingSystem/bsn` and uses its value as the BSN.

Example response:

```json
{
  "resourceType": "Patient",
  "id": "3E439979-017F-40AA-594D-EBCF880FFD97",
  "identifier": [
    {
      "system": "http://fhir.nl/fhir/NamingSystem/bsn",
      "value": "176286603"
    }
  ]
}
```

#### Implied consent lookup

Some policies use **implied consent** to control access to specific FHIR resources. Rather than
querying MITZ for population-level consent, the PDP searches the EHR's PIP for `Consent` resources that
explicitly permit or deny access to an individual resource, using the `data` search parameter:

```http
GET /Consent?data={ResourceType}/{resourceId}
```

This returns all Consent resources whose `provision.data.reference` refers to the given resource.
The PDP follows pagination links automatically, so the PIP may return results across multiple pages.

This is triggered whenever the PDP input includes a resource ID and type with connection type `hl7-fhir-rest`.
The `eoverdracht_sender` policy is an example that relies on this mechanism: it checks that a Consent with
scope `eoverdracht` permits the requesting organization to access the specific resource.

##### Resource Requirements

For a Consent resource to influence the policy decision, it must satisfy all of the following conditions:

| Field                                           | Required value                                                                               |
|-------------------------------------------------|----------------------------------------------------------------------------------------------|
| `status`                                        | `active`                                                                                     |
| `scope.coding[0].code`                          | The policy scope (e.g. `eoverdracht`)                                                        |
| `scope.coding[0].system`                        | `http://nuts-foundation.github.io/nl-generic-functions-ig/CodeSystem/nl-gf-consent-scope`    |
| `organization[].identifier.system`              | `http://fhir.nl/fhir/NamingSystem/ura`                                                       |
| `organization[].identifier.value`               | URA of the data-holding organization (`context.data_holder_organization_id`)                 |
| `provision.type`                                | `permit` or `deny`                                                                           |
| `provision.action[].coding`                     | Must include code `access` from system `http://terminology.hl7.org/CodeSystem/consentaction` |
| `provision.actor[].reference.identifier.system` | `http://fhir.nl/fhir/NamingSystem/ura`                                                       |
| `provision.actor[].reference.identifier.value`  | URA of the requesting organization (`subject.organization.ura`)                              |
| `provision.data[].reference.reference`          | Reference to the governed resource (e.g. `Task/12AF22F3-...`)                                |

Only Consent resources where **both** the data holder's URA matches `context.data_holder_organization_id`
**and** the actor's URA matches `subject.organization.ura` are applied to the policy decision.

##### Ruling Precedence

When multiple matching Consent resources exist for the same scope:

- **`deny` supersedes `permit`**: if any Consent has `provision.type = deny` for a given scope, that scope is
  denied even if a `permit` Consent with equal specificity also exists.

##### Example

The following Consent permits organization `00000040` to access a specific `Task` and `Composition` resource held by
organization `00000030` under the `eoverdracht` scope:

```json
{
  "resourceType": "Consent",
  "status": "active",
  "scope": {
    "coding": [
      {
        "system": "http://nuts-foundation.github.io/nl-generic-functions-ig/CodeSystem/nl-gf-consent-scope",
        "code": "eoverdracht"
      }
    ]
  },
  "organization": [
    {
      "identifier": {
        "system": "http://fhir.nl/fhir/NamingSystem/ura",
        "value": "00000030"
      }
    }
  ],
  "provision": {
    "type": "permit",
    "action": [
      {
        "coding": [
          {
            "system": "http://terminology.hl7.org/CodeSystem/consentaction",
            "code": "access"
          }
        ]
      }
    ],
    "actor": [
      {
        "reference": {
          "identifier": {
            "system": "http://fhir.nl/fhir/NamingSystem/ura",
            "value": "00000040"
          }
        }
      }
    ],
    "data": [
      {
        "reference": {
          "reference": "Task/12AF22F3-2DE5-47E1-B3CB-B053C8621F84",
          "type": "Task"
        }
      },
      {
        "reference": {
          "reference": "Composition/21ef0423-018b-40e7-adfd-7f4317f01c8f",
          "type": "Composition"
        }
      }
    ]
  }
}
```

Note that some fields required by FHIR R4 but ignored by the PDP are omitted for brevity.

When the PDP evaluates a request for `Task/12AF22F3-2DE5-47E1-B3CB-B053C8621F84`, it calls
`GET /Consent?data=Task/12AF22F3-2DE5-47E1-B3CB-B053C8621F84` on the PIP, finds this Consent,
and uses it to evaluate the `eoverdracht_sender` policy, which then allows the request.

#### Resource Content Fetch

When `pdp.pip.resourcecontentenabled = true`, the PDP fetches the full content of the targeted resource and
makes it available to policies as `resource.content`. This allows policies to make decisions based on the
actual data in the resource.

The PDP performs the following call:

```http
GET /{ResourceType}/{id}
```

The response must be the full FHIR resource in JSON format. Example:

```http
GET /Task/12AF22F3-2DE5-47E1-B3CB-B053C8621F84
```

```json
{
  "resourceType": "Task",
  "id": "12AF22F3-2DE5-47E1-B3CB-B053C8621F84",
  "status": "requested",
  "..."
}
```

This capability is disabled by default and only needs to be supported when the feature flag is enabled and authorization
policies that use resource content are deployed.

### Security Considerations

- **Use token introspection for identity claims**: Never use identity claims provided by the client directly as
  `subject` input. Always derive identity claims from the token introspection response.
- **Deny on error**: If the PDP is unreachable or returns an error, the PEP must deny access. Never default to allow.
- **PIP access**: The PIP should only be accessible from the Knooppunt, not from external parties, as it exposes
  patient data used for authorization decisions.
- **Minimize PIP data exposure**: The PIP should honor the `_elements` parameter so that only the requested fields
  are returned, minimizing the patient data sent to the PDP.

