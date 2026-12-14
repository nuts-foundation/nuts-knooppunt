# infra/cluster

Terraform for the OVHcloud Managed Kubernetes Service (MKS) cluster and
node pool backing the GF test environment. See
[`infra-identity`](https://github.com/nuts-foundation/infra-identity)'s
`DESIGN.md` for the access model (admins vs. ops) this cluster plugs into.

## What's here

- `ovh_cloud_project_kube.test` — MKS cluster, region `DE1`, free control
  plane plan, `MINIMAL_DOWNTIME` update policy.
- `ovh_cloud_project_kube_nodepool.test` — 2x `d2-8` nodes, fixed
  (autoscaling off). Accepted tradeoff: upgrades may cause brief downtime
  since a drain can leave everything on one node.

The test stack itself (Helm charts, environment values) lives in
`helm/` and `infra/ovhcloud-test`, deployed via `ci.yaml` on every push
to `main` (see "CI deploy" below).

TLS for the test environment's public ingresses is cert-manager, installed
and configured the same way ingress-nginx is - manually, not through
Terraform. See `infra/cert-manager/README.md`.

## Setup

Provider credentials (never committed):

```
export OVH_APPLICATION_KEY=...
export OVH_APPLICATION_SECRET=...
export OVH_CONSUMER_KEY=...
```

**Current status**: cluster and node pool are applied and running
(`gf-test`, region DE1, 2x `d2-8`). A credential with write access to
`/cloud/project/*` exists; get one via `api.ovh.com/createToken` scoped to
that path if you need your own.

State backend (S3-compatible, separate bucket/credentials from
`infra-identity`'s state — don't reuse):

```
terraform init \
  -backend-config="bucket=..." \
  -backend-config="key=cluster.tfstate" \
  -backend-config="region=de" \
  -backend-config="endpoints={s3=\"https://s3.de.io.cloud.ovh.net\"}" \
  -backend-config="skip_credentials_validation=true" \
  -backend-config="skip_region_validation=true" \
  -backend-config="skip_requesting_account_id=true" \
  -backend-config="skip_s3_checksum=true" \
  -backend-config="use_path_style=true"
```

Bucket doesn't exist yet — create it the same way as
`infra-identity-tfstate` (OVHcloud Object Storage, private, region
matching the cluster).

No kubeconfig output here on purpose — it's self-served per person from
the Control Panel (admins via their role, ops via the
`kube/kubeconfig/create` IAM action), and that stays the intended
day-to-day path.

That said, omitting the output does **not** keep the kubeconfig out of
Terraform state. The OVH provider stores the full kubeconfig, including
the client's private key, as attributes on the `ovh_cloud_project_kube`
resource regardless of whether any output references them ([provider
source](https://github.com/ovh/terraform-provider-ovh/blob/v2.19.0/ovh/resource_cloud_project_kube.go#L982-L1000)).
Anyone with read access to this state (the S3 backend bucket) already has
a working cluster credential — treat access to that bucket accordingly.

## CI deploy

`.github/workflows/ci.yaml` deploys on every push to `main` (the decision
on nuts-knooppunt#564: one environment, every commit). It's inert until
it has a credential - to activate it:

1. Self-serve a kubeconfig for CI the same way a person would (see
   above), scoped as narrowly as the OVH Control Panel allows. Don't
   reuse a personal kubeconfig - if it's ever rotated or revoked, CI
   deploys silently start failing.
2. Base64-encode it and add it as `OVHCLOUD_TEST_KUBECONFIG` in this
   repo's `ovhcloud-test` GitHub Environment (Settings → Environments
   → New environment, then add the secret there, not as a repo-wide
   secret - scopes it to only this workflow).

This credential is cluster-admin-equivalent (see above) - treat adding it
with the same care as the Terraform state bucket access.

`ci.yaml` can also be run manually from main (Actions tab → "Build and deploy test" → Run workflow). With the `commit` input left empty it builds and deploys the head of main, the same as a push. Disabling the workflow, for example to keep the environment unchanged during a demo, also stops the image builds, so this is how to catch up after enabling it again.

With a `commit` input it redeploys a commit that was already built and pushed to main, for rollback or retrying a deploy without rebuilding. That only works for a commit that already has `sha-<short-sha>` images published; it doesn't build arbitrary commits on demand.

### Failure alerts

When the deploy or `infra/ovhcloud-test/smoke-test.sh` fails, CI posts to
the Nuts Slack. The smoke test runs after each
deploy and every day at 9:00 Amsterdam winter time (`smoke-test.yaml`), and checks that each public host
serves real content. Nothing is posted on success.

The Slack incoming webhook URL is the repo secret `SLACK_WEBHOOK` (repo-wide,
not in the `ovhcloud-test` environment: the daily check doesn't deploy). It
can only post messages; a Slack admin can look it up in the Slack app.
