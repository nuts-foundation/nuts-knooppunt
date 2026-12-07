# Test data

This package provides scripts for injecting test data, for:

- end-to-end tests
- local docker compose setups

It creates the following test data structure with a central mCSD addressing
directory, plus the GF Sandbox demo-patient pool and its NVI localization
registrations.

## Care Organizations

### Ziekenhuis De Plataan
The consumer/requester hospital in the GF Sandbox BGZ demo. It localizes and
retrieves a patient's data from De Zonnebloem.
- URA: 00000010
- Vector package: `vectors/plataan` (patient-pool data, URA, endpoint-address
  env vars) + `vectors/lrza` (its Organization + Endpoint addressing data)
- HAPI tenants: `plataan-patients` (10, its own hospital-side clinical data)

### Zorgcentrum De Zonnebloem
A fictional elderly-care organization; the source (data holder) of the BGZ in the
demo. (The `sunflower` vector and "De Zonnebloem" are the same organization.)
- URA: 00000020
- Vector package: `vectors/sunflower` (patient-pool data) + `vectors/lrza`
  (addressing data)
- HAPI tenants: `sunflower-patients` (7)

### Care2Cure Hospital
A fictional hospital organization (second source, future scenarios), with no
patient-pool data of its own.
- URA: 00000030
- Vector package: `vectors/lrza`

## mCSD Directory Structure

### Central Addressing Directory (`lrza-root-directory`)
One directory (`vectors/lrza`, HAPI tenant `lrza-root-directory`) holds every
care organization's Organization + Endpoint resources directly — no per-org
admin tenant, no discovery hop — plus a HealthcareService for De Zonnebloem's
ward De Vlinder. Each organization gets its own file
(`sunflower.go`, `plataan.go`, `care2cure.go`) for readability.

It also holds the mandates (`mandates.go`): the OrganizationAffiliations by which De Zonnebloem and
De Plataan authorize the IT vendor operating the Knooppunt (ExampleSoft, KvK `90001234`) to register
their addressing resources. Care2Cure grants none. The directory is the mock LRZA
(`mock-components/lrza`), which refuses a vendor's writes without that mandate, so the seed writes as
the operator (`X-Mock-Operator: true`, see `hapi.Tenant.Operator`), whom its rules don't apply to.

`component/lrza` syncs it wholesale into the query directory, in both compose
(`KNPT_LRZA_LRZABASEURL`) and the Go e2e harness (`test/e2e/harness`), via
`POST /lrza/update`.

`component/mcsd` is **not** used for this directory and has no administration
directory configured in either. It syncs only a root directory's *discovery
pointers* — the `mcsd-directory`-payload Endpoints that point at further admin
directories — and deliberately never syncs a discoverable directory's own
Organizations (see `buildUpdateTransaction`'s `isDiscoverableDirectory` gate).
That makes it structurally unable to serve a flattened directory like this one.
Its decentralized e2e coverage has been retired accordingly; the sync mechanics
remain covered by the `httptest`-based unit tests in
`component/mcsd/component_test.go`. `component/lrza` is covered end to end by
`test/e2e/lrza`.

### Query Directory
The directory that contains the synced addressing resources after
`POST /lrza/update` runs.

## GF Sandbox demo-patient pool

The `vectors/pool` package holds a small, fixed pool of ~6 synthetic patients
(Anna Jansen plus structural clones). Every pool patient is a complete two-source
fixture:

- **De Plataan side** (`plataan-patients` tenant): Patient + Condition (atrial
  fibrillation) + MedicationRequest (apixaban).
- **De Zonnebloem side** (`sunflower-patients` tenant): Patient (same BSN, own
  local id) + AllergyIntolerance (penicillin-class) + MedicationRequests
  (metoprolol, metformin) + Conditions (type 2 diabetes, hypertension).
- **NVI localization**: one List per data category De Zonnebloem holds
  (`Patient`, `AllergyIntolerance`, `MedicationRequest`, `Condition`), so the
  patient is findable by BSN (pseudonymized) at the source. De Plataan's side is
  deliberately not seeded: publishing it is what the GF Sandbox demonstrates
  when a practitioner shares a patient.

All FHIR resource IDs are derived deterministically from the patient key, so
seeding is an idempotent PUT-by-fixed-id upsert. Clones keep the same BGZ
structure with superficially varied names/values so repeated demos don't look
identical. UI counts must be derived from the seed, never hard-coded.

### Synthetic BSNs — pending RvIG verification

Pool BSNs are validated only by the Dutch elfproef (11-proof; see
`lib/bsnutil/ValidElfproef`) and avoid `999911120` (a Nictiz-fixture collision).
They are **pending RvIG verification**: before a hosted/public demo they must be
cross-checked against the published RvIG test-BSN set and replaced if absent.

## Seeding and reset

`vectors.Load(hapiBaseURL)` seeds all FHIR resources (mCSD directories, PIP, and
the pool on both sides). It is **idempotent and non-destructive**: every write is
a PUT-by-fixed-id upsert and there is no `$expunge` on the normal path.

`vectors.SeedNVI(ctx, knooppuntInternalBaseURL)` registers each pool patient's NVI
Lists through the Knooppunt's internal `/nvi` endpoint. It is idempotent via
delete-then-create per subject+custodian+**client** (the Knooppunt's
`POST /nvi/List` is otherwise an unconditional create, which would accumulate
duplicates). The client scope is the OAuth client id in `List.source`, and it is
applied as a `source:identifier` search parameter rather than as a filter on the
records that come back: the NVI rewrites `source.identifier` into a Device
reference on storage, so a client-side comparison would match nothing and delete
nothing while every count still looked right.

`vectors.Load` writes the demo organizations into the seeded **local** central
addressing tenant (`lrza-root-directory`), which is what `KNPT_LRZA_LRZABASEURL`
must point at in compose. Pointing it at the external test LRZA instead fills
the query directory with unrelated organizations and none of the demo ones.

The compose `init` service runs `Load` + the Nuts subject bootstrap + `SeedNVI` +
an LRZA update. The update matters: the sync is request-driven (`POST
/lrza/update`) with no background timer, so without it the seeded organizations
never reach the query directory and the patient is findable but not addressable.

### Credential issuance

`did:web` DIDs embed a fresh UUID per subject creation, so an `X509Credential` —
which binds `credentialSubject.id` to a DID — cannot be generated ahead of time
and committed. Credentials therefore have to be issued *after* the subject
exists. The single `init` service (`test/testdata/cmd`) does this in order,
per organization: create the Nuts subject, mint its `X509Credential` (via a
direct import of `go-didx509-toolkit`'s `credential_issuer` package against
the committed test certificates), store it in the subject's wallet, then
register on the `bgz-test` discovery service.

Registration must come last: it builds a Verifiable Presentation from the
subject's wallet, which is empty until the credential is stored.

### Reset variants (used by the GF Sandbox backend)

- `vectors.ResetGlobal(ctx, target)`, where `target` is a `vectors.SandboxTarget`
  carrying the HAPI and Knooppunt base URLs, the mock Mitz base URL (nil when none
  is configured) and the NVI client id the caller publishes under — clears the
  mutable patient stores (removing user-created records, which have random ids a
  plain re-seed cannot overwrite), then reloads their fixtures and re-runs
  `SeedNVI`, removes the localization records the sandbox published on De Plataan's
  side, and clears the mock Mitz's subscriptions and restores its consent answers
  to the mock's configured default when one is configured. This is the "restore
  fixtures" path, and it returns every pool patient to the unshared state a demo
  starts from.

  The addressing directory and the `policy-information-point` tenant keep what the
  seed wrote. A demo never changes them, and the endpoint addresses in the directory
  come from the `SEED_*` variables, which only the seed is configured with: the
  sandbox runs the reset without them, so reloading the directory would publish the
  localhost defaults in their place, and the next LRZA sync would copy those into
  the query directory. `TestResetGlobal_LeavesTheDirectoryAsSeeded` guards this.

  Clearing is a search-and-delete per resource type with `_cascade=delete`, **not**
  `$expunge`. HAPI applies `expungeEverything=true` server-wide regardless of the
  tenant in the request path: it deletes every partition's data *and* the
  `PartitionEntity` rows, so one reset used to leave every tenant unresolvable
  (`Partition name "..." is not valid`) until the stack was rebuilt with
  `docker compose down -v`. The partition-scoped `?_expunge=true` form is correct
  but asynchronous (a Batch2 job on a 60s maintenance schedule), which is too slow
  for a reset behind a UI button. `TestResetGlobal_PreservesPartitions` guards this.
- `vectors.RecyclePatient(ctx, target, patientKey)` — restores one patient to its
  seeded, unshared state (re-registers its NVI Lists, re-PUTs its FHIR resources,
  clears that patient's consent subscription and restores that patient's consent
  answer) without touching any other patient. The subscription delete is scoped
  to one `providerid`/`patientid` pair and the consent delete to one BSN,
  precisely so a recycle cannot cancel a concurrent demo's subscription or
  change another patient's consent.

  The client id travels in the target rather than being read from a constant on
  each side: the sandbox publishes under `SANDBOX_NVI_CLIENT_ID` when it is set,
  and a cleanup holding a different id deletes nothing while reporting a restore.

  It also deletes the records added for that patient in De Zonnebloem's EHR
  (`sandbox/zonnebloem`). Those carry the `pool.UserCreatedTagSystem` /
  `pool.UserCreatedTagCode` tag and a server-assigned id that the fixed-id re-PUT
  cannot overwrite. An untagged record stays until a global reset.

### Known limitations

- **NVI Lists registered under a BSN outside the pool survive a global reset.**
  Pool BSNs are handled: `SeedNVI` restores De Zonnebloem's registrations and
  `ResetGlobal` removes De Plataan's by client id. A BSN that is not in the pool
  is reachable by neither.
  The NVI tenant's pseudonymization interceptor rejects any `List` search not
  scoped to a patient/subject/source, so they cannot be enumerated to be deleted,
  and `SeedNVI`'s delete-then-create only covers the pool's own BSNs. DESIGN §5.6
  wants those gone; that needs a custodian-scoped listing on the Knooppunt (or the
  seed tracking what it registered).
- **Mitz subscriptions and consent answers are only cleaned up when the mock is
  configured.**
  `ResetGlobal` issues a `DELETE /abonnementen/fhir/Subscription` and a
  `DELETE /mock/consent` against `SandboxTarget.MitzMockBaseURL`, which the
  sandbox fills from `MITZMOCK_URL`; `RecyclePatient` issues the first scoped to
  one `providerid`/`patientid` pair and the second as `DELETE /mock/consent/{bsn}`,
  so it cannot cancel a concurrent demo's subscription or change another
  patient's consent. The two cleanups are independent: both are attempted, and
  their warnings are joined into one `ErrPartialReset`. A consent delete restores
  the mock's configured default, sends no notification, and answers with a
  watermark, a timestamp later than every change the mock stored before it; when
  `SandboxTarget.OnMitzWatermark` is set it is called with the BSN (empty for all
  patients) and that watermark, which the sandbox uses to ignore notifications of
  changes made before the reset. With the URL unset
  the subscription and the consent answer survive, and both paths return `ErrPartialReset` so the UI
  reports a partial restore: the sandbox subscribes through the Knooppunt, which
  reaches Mitz whether or not `MITZMOCK_URL` was ever set, so reporting a clean
  consent state there would be untrue. Reaching a configured mock and failing is
  the same answer for the same reason: cleanup must not depend on a mock's
  availability, and it must not claim a clean slate it did not produce.
- **NVI delete-then-create is not atomic.** The seed is a single writer (boot and
  reset). The sandbox's live registration is serialized per patient within one
  process (see `sandbox/app/README.md`); two processes can still interleave.
- **The composed PDP is single-data-holder.** `KNPT_PDP_PIP_URL` points at
  `sunflower-patients`, because the PIP is a data-holder-side lookup and the
  composed Knooppunt acts as Zonnebloem's PDP. Once both demo organizations serve
  data, the PIP has to become per-tenant.
- **`data/nuts` is not a persistent volume.** Recreating the knooppunt container
  mints new DIDs; the seed re-runs credential issuance against whatever DIDs
  exist, so re-run the seed after such a restart.
- **There is no BGZ code, and there will not be one.** `List.code` is bound to
  `nl-gf-zorgcontext-vs`, whose 28 codes come from `nl-gf-data-categories-cs` and
  are data categories at FHIR resource granularity (`Condition`,
  `MedicationRequest`, `Patient`, ...). A patient summary is therefore the set of
  categories it contains, registered as one List each. An earlier IG used a
  single aggregate LOINC code and the published IG replaced it; `MEDAFSPRAAK`,
  which this seed used to register, is not a member of that value set at all.

## AC1 walkthrough: findable, addressable, retrievable

Issue [#542](https://github.com/nuts-foundation/nuts-knooppunt/issues/542) AC1:
*a fresh local or hosted deployment yields a findable, addressable and retrievable
patient without manual setup.*

From a clean checkout:

```bash
docker compose down -v      # only if you have an older stack lying around
docker compose up -d --wait
```

That is the whole setup. The PEPs, the mock Mitz and the credential pipeline are
all on the default path — no `--profile` needed.

The automated version of everything below is
`test/e2e/seed/ac1_retrieval_test.go`:

```bash
KNPT_E2E_COMPOSE=1 go test ./test/e2e/seed/ -run TestAC1 -v
```

> **⚠️ In-network vs host hostnames.** Inside the compose network the PEPs are
> `http://pep-zonnebloem:8080` and `http://pep-plataan:8080` — that is what the
> seeded mCSD Endpoints publish, and it is what other containers must use. From
> your shell on the host, the same PEPs are `http://localhost:9080` and
> `http://localhost:9081`. Using the in-network name from the host gives
> "could not resolve host"; this is the single likeliest source of confusion here.

### 1. Findable — locate the patient through the NVI

Anna Jansen's BSN is `999900006`. Ask the NVI which organizations hold data about
her, as Zonnebloem (URA `00000020`):

```bash
curl -s -H 'X-Tenant-ID: http://fhir.nl/fhir/NamingSystem/ura|00000020' \
  'http://localhost:8081/nvi/List?subject:identifier=http://fhir.nl/fhir/NamingSystem/bsn|999900006' \
  | jq '.total, .entry[].resource.id'
```

Expect a searchset Bundle with at least one `List`.

### 2. Addressable — resolve the custodian to an address via mCSD

```bash
QUERY_DIR='http://localhost:7050/fhir/knpt-mcsd-query'

ENDPOINT_REF=$(curl -s "$QUERY_DIR/Organization?identifier=urn:oid:2.16.528.1.1007.3.3|00000020" \
  | jq -r '.entry[0].resource.endpoint[0].reference')
echo "$ENDPOINT_REF"
```

Follow the returned `Endpoint/<id>` reference. Note the id is **not** the seeded
one: the query directory assigns its own ids when it ingests resources from the
central addressing directory, so always follow the reference rather than
hardcoding an id.

```bash
curl -s "$QUERY_DIR/$ENDPOINT_REF" | jq -r '.address'
```

Expect `http://pep-zonnebloem:8080/fhir` — Zonnebloem's **PEP**, not
`:7050`. An address on `:7050` would point straight at HAPI and bypass the whole
authorization chain.

### 3. Retrievable — request a token and read through the PEP

Ask De Plataan's subject (`00000010`) for an access token against Zonnebloem's
authorization server. The `X509Credential` proving De Plataan's identity is
already in its wallet — the seed put it there — so only the two per-request
self-attested credentials are supplied here:

```bash
ACCESS_TOKEN=$(curl -s -X POST \
  -H 'Content-Type: application/json' \
  'http://localhost:8081/nuts/internal/auth/v2/00000010/request-service-access-token' \
  -d '{
    "authorization_server": "http://localhost:8080/nuts/oauth2/00000020",
    "scope": "medicatieoverdracht-gf",
    "token_type": "Bearer",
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
          "patientId": "http://fhir.nl/fhir/NamingSystem/bsn|999900006",
          "registeredBy": "urn:oid:2.16.528.1.1007.3.1.12345"
        }
      }
    ]
  }' | jq -r '.access_token')

echo "${ACCESS_TOKEN:0:40}..."
```

Now retrieve Anna's medication through Zonnebloem's PEP:

```bash
curl -s -H "Authorization: Bearer $ACCESS_TOKEN" \
  'http://localhost:9080/fhir/MedicationRequest?patient=Patient/pool-anna-zonnebloem-patient' \
  | jq '.resourceType, .total'
```

Expect `"Bundle"` and a non-zero total. The request travelled
PEP → token introspection → PDP → PIP (BSN lookup) → Mitz (consent) → HAPI.

### 4. Negative — prove the PEP is really in the path

```bash
curl -s -o /dev/null -w '%{http_code}\n' \
  'http://localhost:9080/fhir/MedicationRequest?patient=Patient/pool-anna-zonnebloem-patient'
```

Expect `401`. If this returns `200`, the PEP is being bypassed and the success
above proved nothing.

### Troubleshooting

| Symptom | Likely cause | Where to look |
|---|---|---|
| Token request fails | The seed never stored De Plataan's credential, or never registered it on discovery | `docker compose logs init` |
| `401` on an authorized read | Token was not accepted — expired or malformed credential | `docker compose logs pep-zonnebloem`; check the certs have not expired (`test/e2e/pep/certs/README.md`) |
| `403` on an authorized read | PDP denied. Most often the PIP cannot resolve the patient's BSN, so no consent is asked and the policy fails closed | `KNPT_PDP_PIP_URL` must point at the tenant holding the patient (`sunflower-patients`); check `mitzmock` is up |
| `502` from the PEP | Upstream tenant path wrong | `FHIR_UPSTREAM_PATH` on the PEP service |
| "could not resolve host" | Used an in-network hostname from the host shell | Use `localhost:9080`, not `pep-zonnebloem:8080` |
| Connection refused on `:9080` | PEP not up yet, or host port taken | `docker compose ps`; ports `9080`/`9081` must be free |
| Discovery registration fails | `bgz-test` not defined, or the CA hash changed | `config/discovery/bgz-test.json`; never regenerate the test CA (see the certs README) |
| Step 2 finds no Organization | The LRZA sync did not run, or ran against the external LRZA | `docker compose logs init` should show "Running LRZA update"; `KNPT_LRZA_LRZABASEURL` must be the local `lrza-root-directory` tenant |
| Step 2 returns `null` for the address | Hardcoded Endpoint id | The query directory assigns its own ids — follow `Organization.endpoint[0].reference` instead |
