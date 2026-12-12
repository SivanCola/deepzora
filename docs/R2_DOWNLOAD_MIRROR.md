# R2 release download mirror

For the complete operator procedure, see the
[release handbook](RELEASE_HANDBOOK.md) ([简体中文](RELEASE_HANDBOOK.zh-CN.md)).

Public downloads use <https://downloads.deepzora.app/>. GitHub remains the
canonical release source and the fallback shown beside every installer. Desktop
updates in clients containing the R2 transport prefer the verified mirror and
fall back to GitHub. Older clients retain their existing GitHub URLs.

## Configuration

The `deepzora-releases` R2 bucket uses Standard storage, a custom domain with
minimum TLS 1.2, and Smart Tiered Cache. Versioned paths under
`/desktop/desktop-vVERSION/` and historical `/cli/vVERSION/` have a one-month edge TTL.
Responses with status 400 or higher are not stored. `latest.json` bypasses cache.
The download index uses a 60-second browser/cache TTL and never moves backwards
when an older release is recovered.
An exact-path redirect sends `https://downloads.deepzora.app/` to
`https://downloads.deepzora.app/index.html`; R2 does not automatically serve an
index document for the bucket root.

GitHub Actions repository secrets:

- `R2_ACCESS_KEY_ID` and `R2_SECRET_ACCESS_KEY`: an R2 account token restricted to
  **Object Read & Write** on `deepzora-releases` only.
- `R2_ACCOUNT_ID`: the Cloudflare account containing that bucket.
- `R2_BUCKET`: `deepzora-releases`.
- `CLOUDFLARE_PAGES_DEPLOY_HOOK`: the URL of the `deepzora-website` Pages
  project's deploy hook targeting `main`. This credential can trigger builds of
  that branch only; it grants no DNS, bucket, or repository administration.

Repository variables:

- `R2_PUBLIC_BASE`: `https://downloads.deepzora.app`.
- `ENABLE_R2_DOWNLOADS`: `true` to enable the new download mirror. This is separate
  from the historical `ENABLE_R2_MIRROR` metadata integration.

The workflow needs only GitHub `contents: read`; the R2 token has no bucket
administration, DNS, or other Cloudflare permissions. Keep credentials in Actions
Secrets, never in source or workflow artifacts.

## Automatic publication and recovery

`Publish release candidate` calls `Sync release downloads to R2` after the public
release postflight succeeds. Mirror failure is visible as a failed job and can be
retried independently without republishing Desktop on GitHub:

```sh
gh workflow run release-mirror.yml --repo SivanCola/deepzora --ref main -f version=0.0.11
```

The manual workflow accepts an already-published stable version and runs only
from protected `main`. The Desktop tag identifies the source commit. Before any
writes the script verifies the full Desktop matrix against `latest.json` and
each file against its GitHub size and SHA-256. It copies signatures unchanged.
Only backfills through `0.0.10` also verify the matching historical CLI tag and
its archives against `SHA256SUMS`. This preserves immutable inventories and
download pages without creating or publishing CLI assets for newer versions.

Every object is downloaded through the public CDN and hashed again. Existing
versioned objects must match size and SHA-256 metadata; conditional S3 writes
prevent concurrent runs from overwriting them. Failed uploads leave the download
index unchanged. Retry fills missing objects and verifies existing ones.

From `0.0.11` each version has 26 immutable objects. Eleven signed files,
their eleven detached signatures and `latest.json` come from GitHub. The mirror
adds checksums, an inventory and a download page. The two Windows migration ZIPs
remain available to older clients. The site lists the installers only.
`release-event.json` stays on GitHub. Three shared paths advance separately
after verification.

The mirror contains the following paths.

- `desktop/desktop-vVERSION/`: installers, updater archives, their `.minisig`
  signatures, the unchanged `latest.json`, generated `SHA256SUMS`, `mirror.json`,
  and a versioned `index.html`.
- Releases through `0.0.10` also retain six native CLI archives and the official `SHA256SUMS` under `cli/vVERSION/`.
- `index.html`: a download page advanced only after all versioned files pass
  public readback. Its links identify immutable versions.
- `desktop/latest.json`: the official GitHub Desktop manifest copied unchanged,
  advanced only after all versioned files and the download index pass public
  readback. Conditional writes and version checks prevent an older recovery from
  downgrading this pointer or a same-version retry from changing its identity.
- `website/latest.json`: a small, noncached pointer to the immutable inventory,
  with its version, source commit, size and SHA-256. Written last, after the
  entire mirror and download index are verified. Conditional writes prevent
  races; same-version retries must match the existing pointer; older recoveries
  preserve the newer pointer and skip website deployment.

The workflow saves `r2-mirror-report.json` as a 90-day Actions artifact. The report
records the source SHA and public URL, size, and SHA-256 of every verified object.
It also records whether the website should deploy and the verified pointer hash.

## In-app update transport

Clients with the R2 transport first check `/desktop/latest.json`, then fall back
to GitHub's `releases/latest/download/latest.json` if the mirror is unavailable or
invalid. Both documents retain canonical GitHub asset identities. The client
derives exact immutable `/desktop/desktop-vVERSION/NAME` mirror paths locally;
no arbitrary mirror URL is admitted by a manifest. Packages and detached
signatures prefer R2, with a five-minute source deadline, then retry GitHub as a
complete pair. Every successful attempt must independently pass size, the
embedded Minisign public key, and SHA-256 verification. Failed integrity checks
never yield installable bytes; recovery from GitHub still applies all checks.

After this change reaches protected `main`, rerun the mirror workflow for the
current official version to create the App pointer. Until then, its 404 causes
normal GitHub fallback. No existing immutable manifests, package bytes, or
signatures need rewriting. Existing installations adopt R2 only after installing
a client version containing this code; the old updater still uses GitHub to
download that first upgrade. A valid but older R2 pointer remains the last fully
mirrored release; later checks see the next version after mirror publication.

## Official website handoff

Create a deploy hook in Cloudflare Pages project `deepzora-website` → Settings →
Builds & deployments → Deploy hooks, targeting `main`. Store its URL only as
the `CLOUDFLARE_PAGES_DEPLOY_HOOK` Actions secret in `SivanCola/deepzora`.
The reusable workflow explicitly receives this secret from `release-promote.yml`;
it is available only to the website step, after the successful mirror and report
upload. The mirror's S3 credentials are not passed to the deploy step.

The website step binds the public pointer and inventory to the successful mirror
report, requests a Pages rebuild, and waits for a fresh `/release.json` plus
matching Chinese and English versions and installer URLs. Acceptance has a
15-minute deadline. Failed hooks/builds/verification fail the job; the previous
successful website remains available. Rerun `release-mirror.yml` for the same
version to retry, without republishing GitHub Releases or changing immutable R2
objects. A hook success alone is not deployment success.

Pages production builds fetch the verified pointer and immutable inventory;
metadata corruption or fetch failure stops deployment instead of publishing stale
or partial downloads. PR previews and local builds use the checked-in snapshot.
Website source changes on `main` still deploy through native Git integration.
The main branch remains protected: no bot commits, broad PAT, or automatic
per-release PR is required. See [website configuration](../website/README.md).

## Local backfill

Install Node from `.node-version`, GitHub CLI, curl, and AWS CLI `1.46.2`.
Authenticate GitHub CLI and provide R2 S3 credentials using the process environment:
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_DEFAULT_REGION=auto`,
`AWS_REQUEST_CHECKSUM_CALCULATION=when_required`, and
`AWS_RESPONSE_CHECKSUM_VALIDATION=when_required`, along with the R2 settings above.

```sh
R2_MIRROR_WORKDIR=/tmp/deepzora-release-mirror \
R2_MIRROR_REPORT=/tmp/deepzora-mirror-report.json \
  node scripts/release-r2-mirror.mjs 0.0.11
```

An explicit work directory retains source files for resumable backfill. Remove it
after acceptance. Without one, the script creates and cleans its own temporary
directory. S3 uploads use `If-None-Match: *` and `Content-MD5`; the current 307 MB
largest package fits comfortably below the S3 single-PUT 5 GiB limit. Cloudflare
Free/Pro/Business caches files up to 512 MB; larger packages remain downloadable
from R2 but need a different caching arrangement.

## Acceptance

Check the mirror inventory, compare public SHA-256 values with the official
release, request a package twice to observe `CF-Cache-Status: HIT`, and confirm a
byte-range request returns `206 Partial Content`. A cache hit confirms CDN
delivery; download speed for a particular country or ISP still requires a test
from that network.
