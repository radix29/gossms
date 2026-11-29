# Microsoft Store distribution (MSIX)

This is publishing infrastructure, not an announcement that goSSMS is already
in the Store. The Store signs certified packages and distributes updates.
GitHub ZIP downloads remain unsigned and keep their existing SmartScreen caveat.

## Owner handoff: start here

This document is the rollout runbook. The owner can complete setup using this file,
without the Copilot conversation or its temporary validation artifacts. Registration
and app-name reservation are assumed complete; Store submission is **not** complete.

### Already prepared, not deployed

The implementation is prepared in the local working tree and validated locally.
This work has **not** committed/pushed the Store infrastructure, configured GitHub
or Partner Center, or published a Store package. Account registration and name
reservation are prerequisites assumed to be completed by the owner, not verified here.

| Prepared component | What it does | Current readiness |
| --- | --- | --- |
| `msix-checks.yml` | YAML, PowerShell and version checks without Store settings | Ready as code; local checks passed, cloud execution still required |
| `msix-store.yml` | x64/arm64 builds, unsigned packages/bundle and guarded update submission | Packaging validated locally with development identity; real Store submission unverified |
| `release.yml` integration | Invokes the Store workflow after existing release jobs succeed | Ready as code; no Store deployment performed |
| Manifest, PNGs and packaging scripts | Console alias, stable version mapping and semantic SDK validation | Locally tested; no production certificate required for Store ingestion |

### What can be used now

| Use | Required before using it | Store credentials needed? |
| --- | --- | --- |
| Local version assertions | PowerShell; run `.\scripts\test-msix.ps1` from the repository root | No |
| Local package creation/inspection | Both Windows executables and the Windows SDK; use the local packaging commands below | No; development identity is only for testing |
| GitHub infrastructure checks | Workflow available through a PR or the default branch; Actions enabled and any fork approval granted | No; works on forks and with local module replacements |
| GitHub build-only packaging | Workflow available, release-ready source, and environment approval if required | No; all three identity variables may be absent for development builds |
| Store update submission | First publication already live, real identities/secrets configured, trusted release source and deployment approval | Yes; **not ready for use until these owner steps are complete** |

A build-only artifact using `goSSMS.Development` is **not** a production bundle.
Run build-only again with the real identity and exact release tag before the first
Store submission. Passing infrastructure checks alone does not produce a package.
Development identity plus `source_ref` is an optional infrastructure smoke test.
Real identity plus an existing tag containing this infrastructure, without a source
override, produces the upload candidate.

### What the owner must deploy or configure

| Layer | Owner action | Destination |
| --- | --- | --- |
| Repository code | Commit/push the prepared files to the fork, review the PR and merge into upstream main | `radix29/gossms`; a fork is for code transport/testing, not Store publishing |
| GitHub environment | Create `microsoft-store`, configure reviewers/deployment rules and fill the variables/secrets below | Upstream repository Settings > Environments |
| Automation identity | Associate the tenant, register/add the Entra application and assign the required Partner Center role | Microsoft Entra and the owner's Partner Center account |
| First Store package | Build the real-identity bundle, validate a development-signed copy, upload the original unsigned bundle and complete certification | The reserved goSSMS product in Partner Center |
| Automatic updates | Enable only after the first version is live; approve subsequent release deployments | `MSSTORE_AUTO_PUBLISH=true` in the GitHub environment |

There is no Azure compute service, database, or application server to deploy for
this publishing setup. GitHub-hosted runners execute the workflows; Partner Center
handles certification, and the Store signs/distributes certified packages.

### What must change, and what should stay unchanged

| File/setting | Required owner change |
| --- | --- |
| GitHub environment variables and secrets | Supply the real values from the configuration tables; do not put them into YAML, XML, commits or this document |
| `go.mod` release preparation | Use published dependency versions containing the required changes and comment out both local `replace` lines in the release-ready commit on main |
| Release tag / manual workflow inputs | Replace example versions with the actual stable tag; production source must match that tag and already be on main |
| `MSSTORE_AUTO_PUBLISH` | Keep `false` during setup/first publication; change to exactly `true` only once the product is live |
| README Store installation link | Add the real Store URL only after it exists; retain the unsigned direct-download warning |
| Workflow repository guards | Leave `radix29/gossms` unchanged for this upstream rollout; do not remove the fork-publishing restriction |
| Manifest placeholders, scripts, PNGs and version mapping | Keep them as prepared; the script renders identities/version/architecture at runtime |

**No per-release YAML edits or production PFX are needed.** The workflows obtain
identities from environment variables, credentials from environment secrets, and
versions/source from the selected Git tag and workflow inputs.

### Owner execution order

| Order | Owner action | Complete when |
| --- | --- | --- |
| 1 | Review, commit and merge the infrastructure into `radix29/gossms` main | Secret-free MSIX infrastructure checks pass; the workflow and scripts are available upstream |
| 2 | Confirm Partner Center prerequisites below | Reserved product, exact package identities and associated Entra tenant are available |
| 3 | Create the protected `microsoft-store` environment and populate the configuration tables below | All variables/secrets are set; auto-publish remains `false` |
| 4 | Prepare a release-ready commit on main, then create/push its stable tag; this starts the normal public release too | The tagged commit is already on `origin/main`; dependencies use published tags, not local replacements |
| 5 | Approve the release-triggered Store build, or dispatch build-only for that tag; download the selected run's artifact | Both packages and bundle pass; real identity is used; publish job is skipped; only one build path is needed |
| 6 | Test a development-signed copy and run Windows App Certification Kit | Alias, terminal, authentication and both architectures are validated |
| 7 | Submit the original unsigned bundle manually in Partner Center and record its tag/version | Listing, privacy policy, age ratings and certification are complete; app is live; later submissions must have a higher version |
| 8 | Set `MSSTORE_AUTO_PUBLISH=true` for subsequent stable releases | Later releases can submit updates after protected environment approval |

Only the owner configures Partner Center and GitHub credentials. Do not send secrets
in this handoff, commit them, or substitute fork identities for the reserved product.
Keep automatic publishing disabled until step 7 is complete. Publication from
`jovanpop-msft/gossms` or any other fork is deliberately blocked.

## Prerequisites

The author must have **registered as a Windows developer in Partner Center**
and **reserved the goSSMS app name**. These are assumed complete before rollout;
this repository does not register an account or reserve a name.

Also required:

- The reserved product's exact package identity and publisher values from
  Partner Center, not values inferred from the display name.
- A Microsoft Entra tenant associated with the author's Partner Center account.
  Register a dedicated Entra application for Store automation and create a
  client secret; record its **value**, not its secret ID, outside the repository.
- Add that application under Partner Center **Account settings > User
  management > Microsoft Entra applications**. Current Microsoft CLI guidance
  requires **Manager**. Limit its product access to goSSMS where Partner Center
  supports it; do not grant Owner or unrelated product access. Confirm current
  role guidance before rollout and rotate the expiring client secret.
- A free Store product for the documented CLI update path, and an approved
  **first manual submission that is live** before any CLI publishing.
- A protected `microsoft-store` GitHub environment in **radix29/gossms** with required
  reviewers and deployment rules allowing `main` and protected `v*` release tags.
  If the owner is the only reviewer, leave **Prevent self-review** off or add a
  second reviewer who can approve their runs; otherwise even build-only is blocked.
  With a second reviewer available, enable self-review prevention. Restrict who can
  create release tags. Publishing refuses forks and branch workflows other than main.
- A release-ready commit already on `origin/main` before tagging. The owner must
  manually comment out both active `gosmo`/`tuikit` local `replace` lines in `go.mod`
  in that commit, with the required dependency tags already published. This is a
  manual release convention, not an automated step in the release workflow.
  CI fails clearly rather than rewriting `go.mod` or fetching unpinned siblings.

For local packaging: Windows 10 1809+ (or Windows 11), PowerShell, the Go version
from `go.mod`, and the Windows 10/11 SDK including x64 `MakeAppx.exe`.
The script selects the newest installed SDK under
`C:\Program Files (x86)\Windows Kits\10\bin`; no SDK patch version is hardcoded.
Local development may use the existing sibling module replacements.

## GitHub configuration

In **radix29/gossms > Settings > Environments**, create/select `microsoft-store`.
Set required reviewers and allowed deployment branches/tags there. Add the values
below using **Environment variables** and **Environment secrets**, not repository
files. Use the values belonging to the owner's reserved Partner Center product.
For custom deployment rules, allow branch `main` and tag pattern `v*` separately.
Ensure an eligible reviewer can approve a run initiated by the owner.

Create these **environment variables** under `microsoft-store`:

| Variable | Value |
| --- | --- |
| `MSSTORE_PRODUCT_ID` | Product ID from Partner Center |
| `MSIX_IDENTITY_NAME` | Exact Package/Identity/Name from Partner Center |
| `MSIX_PUBLISHER` | Exact Package/Identity/Publisher, including `CN=` |
| `MSIX_PUBLISHER_DISPLAY_NAME` | Exact publisher display name |
| `MSSTORE_AUTO_PUBLISH` | `false` initially; exactly `true` enables release-triggered submissions |

Create these **environment secrets** in the same environment:

| Secret | Value |
| --- | --- |
| `AZURE_AD_TENANT_ID` | Associated Microsoft Entra tenant ID |
| `AZURE_AD_APPLICATION_CLIENT_ID` | Automation app's Application (client) ID |
| `AZURE_AD_APPLICATION_SECRET` | Automation app's client secret value |
| `SELLER_ID` | Partner Center Seller ID |

Do not put identity values, credentials, certificates, or PFX files into source.
The workflow never expands secrets into its logged script text, suppresses CLI
authentication/submission output, and resets CLI credentials in `finally`, including
when authentication configuration fails.
Only the separate publishing job receives these secrets.

Both build and publishing jobs use the protected environment: identity variables
are available to the build **after environment approval**, and checked again
before authentication. A build-only run does not authenticate or enter the
publishing job. Missing all three identity variables selects clearly labeled
development values; partial identity configuration is rejected. Publishing
rejects missing settings and development identities.
The run can pause for approval at both build and publishing; approve each requested
deployment. Do not enable self-review prevention with only the initiating owner
available to review.

## Implementation handoff status

| Check | Status at handoff |
| --- | --- |
| x64/arm64 release-style builds and original-tag `--version` | Verified locally |
| Real MSIX packages and bundle with MakeAppx semantic validation | Passed, using development identity; no production certificate |
| Package identity/version/architecture, console alias, PNGs and two-package bundle | Passed local assertions |
| Build-only gate, fork/source restrictions, missing-setting failures and changed-identity rejection | Passed session-only local checks; the harness is not included in the repository. Owner must confirm the real cloud run |
| actionlint and PowerShell parsing/analyzer | Passed; analyzer has no warnings/errors, only positional-parameter informational suggestions in tests |
| Secret-free MSIX infrastructure check workflow | Checks run locally; the owner must confirm its first GitHub-hosted run |
| `go vet`, `staticcheck`, `deadcode` and documentation-link test | Passed |
| Full Go test suite | Ran; Windows lock timeouts occurred. The failing cases passed isolated retries; this was not a completely green full-suite run |
| Race tests | Not run locally: no C compiler; the existing release workflow retains its race-test gate |
| GitHub-hosted workflow with the owner's configuration | Owner must run |
| Development sideload, ARM64 device validation and Windows App Certification Kit | Owner must run |
| Partner Center authentication, certification and live publication | Not performed; owner must complete |

No Store credentials or real Partner Center identity values were used in local
validation. Local validation proves packaging, not Store acceptance or installation
behavior. The owner should confirm the cloud run and device checks before submission.

## Architecture and files

| Path | Purpose |
| --- | --- |
| `.github/workflows/msix-checks.yml` | Secret-free PR/main/manual YAML, PowerShell and version checks |
| `packaging/windows/msix/Package.appxmanifest.template.xml` | Full-trust console app and execution alias |
| `packaging/windows/msix/Assets/` | Prepared 50/44/150-pixel RGBA PNGs; include them in the infrastructure commit |
| `scripts/msix-version.ps1` | Shared stable-tag version conversion |
| `scripts/package-msix.ps1` | Semantic SDK validation, x64/arm64 packages and bundle |
| `scripts/test-msix.ps1` | Conversion and generated-package assertions |
| `.github/workflows/msix-store.yml` | Reusable/manual build and isolated submission job |
| `.github/workflows/release.yml` | Calls Store workflow after release, Homebrew and APT succeed |

The original release jobs, checksums, cosign signing, archives, Homebrew and APT
are unchanged. Integration uses `workflow_call`, not a `release` event that a
`GITHUB_TOKEN`-created release might fail to trigger. Stable tag releases in
`radix29/gossms` build unsigned Store artifacts; submission is opt-in. Forks skip
the Store job in the Release workflow.

Windows builds reuse the existing `go-winres` v0.3.3 icon/version resources,
`CGO_ENABLED=0`, `-trimpath`, and Version/Commit/Date `-ldflags`.
The new Windows job runs the full Go suite and vet; the original release job
still supplies its existing full race-test gate before invoking this workflow.

Each architecture contains `gossms.exe`, the manifest, and three logos.
The application ID, publisher, identity, and version are identical across both.
The template is rendered as `AppxManifest.xml`, the filename MakeAppx requires.
Only `runFullTrust` is declared; the full-trust application retains its normal
network access. Minimum Windows is `10.0.17763.0`; there is no Start menu entry.
`windows.appExecutionAlias` uses the console subsystem and exposes `gossms.exe`.
The manifest allows multiple console instances as required by SDK validation.
Store users open **Windows Terminal** and run:

```powershell
gossms
gossms --version
```

Assets were generated once from `gossms_logo.png` with aspect-preserving bicubic
scaling, centered on transparent squares. CI validates their PNG format and
dimensions, not regenerates them.

### Checks before Partner Center is configured

**MSIX infrastructure checks** runs on relevant pull requests, pushes to main,
and manual dispatch. It validates all workflow YAML using pinned actionlint,
checks the packaging scripts using pinned PSScriptAnalyzer, and runs the version
conversion assertions. It uses read-only repository permissions, no protected
Store environment, no Store settings or secrets, and never submits an update.

These checks can run on a fork and with the development `go.mod` replacements
still active: they do not build goSSMS or resolve its sibling dependencies.
Once the workflow is available on the repository's default branch, it can also
be dispatched from a selected branch:

```powershell
gh workflow run msix-checks.yml --repo radix29/gossms --ref main
gh run list --repo radix29/gossms --workflow msix-checks.yml --limit 5
```

For a fork, use its repository in `--repo`. Pull-request checks run automatically
(GitHub may require maintainer approval for a first-time external contributor).
Passing these checks is not a package build, WACK result, or Store certification;
continue with the build-only and device-validation steps below.

## Version mapping

Only exact stable `vMAJOR.MINOR.PATCH` tags are accepted. Map them to
`(MAJOR+1).MINOR.PATCH.0`:

| Application version | MSIX version |
| --- | --- |
| `v0.2.2` | `1.2.2.0` |
| `v0.3.0` | `1.3.0.0` |
| `v1.0.0` | `2.0.0.0` |

Each component must fit 0..65535, the mapped major must be nonzero, and the
fourth component stays 0 as required for Store submission. Leading zeroes,
prereleases and build metadata are rejected. The executable's `--version`
retains the **original Git tag**, not the mapped package version.

## Build-only workflow and local packaging

Merge the infrastructure before creating its first release tag. A historical
tag predating these scripts cannot build them: for initial validation, use the
optional `source_ref` to select a release-ready commit containing this workflow
and choose a stable application version. This override is **build-only**.
Publishing requires the source commit to exactly match an existing stable tag
that is reachable from `main`.

In Actions, run **Microsoft Store MSIX** with `tag=v0.2.2` (or the chosen release),
optional `source_ref`, and **publish=false**. Approve the environment build.
No Partner Center credentials are needed. With identities absent, the resulting
`goSSMS.Development` package is for development only and cannot be submitted as
the reserved Store product.

After configuring the real identity, run build-only again to produce:

```text
gossms_v0.2.2_1.2.2.0_x64.msix
gossms_v0.2.2_1.2.2.0_arm64.msix
gossms_v0.2.2_1.2.2.0.msixbundle
```

The job summary lists the source commit, build date, versions, architectures,
development-identity status, publishing request and SHA-256 hashes.
Artifacts expire after 14 days. They are **workflow artifacts, not public
GitHub Release assets**; on a public repository, authenticated GitHub users
with repository access may download them. Do not treat artifacts as secret.

### Commands for the owner

Prefer the GitHub Actions UI for the first run: **Actions > Microsoft Store MSIX >
Run workflow**, select **main**, set the chosen stable `tag`, leave `publish` **false**,
and approve the environment deployment. For a tag containing the infrastructure,
leave `source_ref` empty. For bootstrap testing with an older tag, use an explicit
release-ready commit containing these files as `source_ref`; do not use that
override for a real Store submission.

Alternatively, install GitHub CLI and authenticate as an owner/authorized maintainer:

```powershell
gh auth login
$repo = 'radix29/gossms'
$tag = Read-Host 'Existing stable release tag containing MSIX infrastructure'
gh workflow run msix-store.yml --repo $repo --ref main `
  -f "tag=$tag" -f publish=false
gh run list --repo $repo --workflow msix-store.yml --limit 5
```

If no suitable tag exists yet, perform a **bootstrap build-only test** using an
explicit release-ready commit that already contains these files on upstream main:

```powershell
$repo = 'radix29/gossms'
$tag = 'v0.2.2' # Stable version label for this bootstrap test only.
$sourceCommit = Read-Host 'Release-ready upstream main commit SHA containing MSIX files'
gh workflow run msix-store.yml --repo $repo --ref main `
  -f "tag=$tag" -f "source_ref=$sourceCommit" -f publish=false
gh run list --repo $repo --workflow msix-store.yml --limit 5
```

With `source_ref` supplied, `tag` is the embedded version label; it does not prove
that the source is that release. Use bootstrap artifacts only for validation.
For the production bundle, create a new stable tag from the prepared commit already
on `origin/main`, then build that exact tag without an override. Configure
`MSSTORE_AUTO_PUBLISH=false` before pushing the tag. **Pushing the tag also publishes
the normal public GitHub release, Homebrew and APT updates**; it is not an isolated
Store test. After those jobs succeed, the Release workflow starts a Store build
that waits for environment approval when approval is required. With auto-publish
disabled, that run is build-only. Approve it and use its artifact, or dispatch
build-only for the same tag; you do not need both. If an earlier release job fails,
the Store job is skipped; use manual dispatch for build-only packaging instead.
Never tag an unmerged feature branch for Store publication.

Record the run ID printed/listed for **your run**, not an arbitrary latest artifact.
Open that run in Actions to approve the environment and inspect its job summary.
After success, download its named artifact into a fresh directory outside the repo:

```powershell
$repo = 'radix29/gossms'
$runId = Read-Host 'Successful build-only workflow run ID'
$tag = Read-Host 'Exact tag/version label used by that run'
$download = Join-Path $env:TEMP ("gossms-store-" + [guid]::NewGuid())
gh run download $runId --repo $repo --name "msix-store-$tag" --dir $download
Get-ChildItem -LiteralPath $download -File | Get-FileHash -Algorithm SHA256
```

Compare hashes with that run's summary. Confirm **Development identity: false**
before submitting to the reserved Store product. The artifact contains the two MSIX
packages and one bundle; upload only the original unsigned `.msixbundle` to Partner
Center. Use a copy for development signing and Windows App Certification Kit.

From the repository root, verify the downloaded packages against the real identity
values without adding those values to source. If using a new PowerShell session,
enter the same download directory and tag used above:

```powershell
$download = Read-Host 'Downloaded artifact directory'
$tag = Read-Host 'Exact tag/version label used by that run'
$identity = Read-Host 'Exact Partner Center Package/Identity/Name'
$publisher = Read-Host 'Exact Partner Center Package/Identity/Publisher'
$displayName = Read-Host 'Exact Partner Center publisher display name'
.\scripts\test-msix.ps1 -PackageDirectory $download -Tag $tag `
  -IdentityName $identity -Publisher $publisher -PublisherDisplayName $displayName
```

For a later **manual update**, only after the first publication is live, use the same
workflow on main with a new stable release tag, matching source, and `publish=true`:

```powershell
$repo = 'radix29/gossms'
$tag = Read-Host 'New stable release tag, higher than the last Store version'
gh workflow run msix-store.yml --repo $repo --ref main `
  -f "tag=$tag" -f publish=true
```

That command submits a real update; it is not a build-only test. For automatic
updates, change the environment variable in GitHub instead and let the existing
release process invoke the reusable workflow. Do not run both update paths for the
same release or concurrently edit a pending Partner Center draft.

### Re-running repository checks

Use a checkout with the required Go dependencies available; local development may
retain the sibling replacements. Run from the repository root:

```powershell
go test -count=1 -p 1 ./...
go vet ./...
staticcheck ./...
deadcode -test ./...
.\scripts\test-msix.ps1
go test -count=1 ./internal/tui -run '^TestNoDanglingDocReference$'
```

If installed, also run:

```powershell
actionlint .github\workflows\msix-store.yml .github\workflows\release.yml
foreach ($file in 'package-msix.ps1', 'msix-version.ps1', 'test-msix.ps1') {
  Invoke-ScriptAnalyzer -Path ".\scripts\$file" -Severity Warning,Error
}
```

These commands validate source and version conversion; checking actual packages
requires the `-PackageDirectory` invocation above. Windows lock-test timeouts should
be retried in isolation as described in [Verifying a change](testing.md), not fixed
by bypassing tests or weakening package validation.

For a failed cloud build, inspect the failing job before retrying. If the failure
is the documented Windows lock timeout, use **Re-run failed jobs** in that Actions
run, or dispatch MSIX build-only again with the same exact tag. Do not enable
publishing or submit an artifact from a failed run. Resolve deterministic failures
(identity, manifest, dependency or source mismatch) before retrying.

### Local packaging

Given appropriately built executables, package locally:

```powershell
.\scripts\package-msix.ps1 -Tag v0.2.2 `
  -X64Executable .\dist\msix-build\amd64\gossms.exe `
  -Arm64Executable .\dist\msix-build\arm64\gossms.exe `
  -IdentityName '<exact Partner Center identity>' `
  -Publisher '<exact Partner Center publisher>' `
  -PublisherDisplayName '<exact publisher display name>' `
  -OutputDirectory .\dist\msix
.\scripts\test-msix.ps1 -PackageDirectory .\dist\msix -Tag v0.2.2 `
  -IdentityName '<exact Partner Center identity>' `
  -Publisher '<exact Partner Center publisher>' `
  -PublisherDisplayName '<exact publisher display name>'
```

MakeAppx semantic validation is always enabled: no `/nv`. The script verifies
the input PE architectures and console subsystem, stages each architecture in
a fresh temporary directory, bundles only the two generated packages, and
cleans staging in `finally`. Existing output-directory files are not deleted
or added to the bundle.

## First manual Store publication

1. Leave `MSSTORE_AUTO_PUBLISH=false`, configure real identities, run build-only,
   and download the unsigned `.msixbundle` from that run's artifacts.
2. Test a **copy** locally with a development certificate and run the Windows
   App Certification Kit. Check both architectures on suitable devices, console
   alias activation, terminal rendering, saved profiles, Entra/browser sign-in,
   network access, and update/uninstall behavior. MSIX may redirect application
   data; check coexistence with an unpackaged installation's settings.
3. In the reserved goSSMS product in Partner Center, create the first submission,
   upload the **original unsigned bundle**, and finish pricing/availability,
   Store listing, screenshots, support contact, licence and privacy-policy URL.
   Complete the age-rating questionnaire and accurately describe local credential
   storage and authentication behavior. Explain the required `runFullTrust`
   capability for the Win32 terminal app in certification notes, including how
   reviewers launch it via `gossms` in Windows Terminal.
4. Submit for certification and resolve any findings. Wait until Partner Center
   reports it **published and live**. The Store, not this repository, signs the
   package distributed to Store customers. Add a real Store installation URL to
   README only after that URL exists.

No production signing certificate is needed for Store ingestion. **Never**
attach an unsigned MSIX/bundle to public releases or tell users to sideload it.
Store signing does not make unsigned GitHub downloads trusted.

### Development-only sideload test

Use a local test certificate whose subject exactly matches the package publisher.
Keep the certificate, exported PFX and a **copy** of the bundle outside this
repository. For example, in an isolated test machine:

```powershell
$cert = New-SelfSignedCertificate -Type Custom -Subject '<package publisher>' `
  -KeyUsage DigitalSignature -FriendlyName 'goSSMS MSIX local test' `
  -CertStoreLocation Cert:\CurrentUser\My `
  -TextExtension @('2.5.29.37={text}1.3.6.1.5.5.7.3.3', '2.5.29.19={text}')
$password = Read-Host 'Temporary PFX password' -AsSecureString
Export-PfxCertificate -Cert $cert -FilePath "$env:TEMP\gossms-dev.pfx" -Password $password
Export-Certificate -Cert $cert -FilePath "$env:TEMP\gossms-dev.cer"
```

Trust the public `.cer` in **LocalMachine\TrustedPeople** on that test machine
(requires administrator approval). Use the SDK's `SignTool.exe sign /fd SHA256
/f <dev.pfx> /p <temporary password> <copy.msixbundle>`, then
`Add-AppxPackage <copy.msixbundle>`. A dev certificate is not publicly trusted.
Remove the test app, test certificate and exported files afterward.
Never upload this dev-signed copy to the Store or commit these files.

## Subsequent updates and emergency disable

Once the first publication is live, set the protected environment variable
`MSSTORE_AUTO_PUBLISH` to exactly **`true`**. A later stable release tag invokes
the Store workflow after all existing release jobs succeed. Approve deployment;
the separate publishing job rechecks settings and the bundled identity,
installs pinned official Microsoft Store Developer CLI, and runs the verified
equivalents of:

```text
msstore reconfigure --tenantId ... --sellerId ... --clientId ... --clientSecret ...
msstore publish <bundle-path> -id <product-id>
```

It resets CLI credentials afterward. The summary means **submission accepted**,
not certification completed or app live. Check the submission in Partner Center
or use `msstore submission status <product-id>` / `msstore submission poll
<product-id>` from an appropriately configured trusted machine.

Manual submissions use the workflow on **main**, the exact release tag,
`source_ref` empty or its matching commit, and **publish=true**. This is a real
update, not a dry run. The same environment approval and source checks apply.
Submissions are serialized; in-flight submissions are not canceled automatically.
The CLI may replace a pending draft using the last published listing, so do not
stage concurrent listing edits in Partner Center during automated updates.

For emergency disable, set `MSSTORE_AUTO_PUBLISH=false` to stop **automatic**
submission while keeping packaging. Cancel/deny queued environment deployments
as well. To block explicit manual submissions too, disable the workflow or
revoke the automation credentials/environment approval. Changing the variable
does not retract a submission already accepted by Partner Center.

**Rollback is forward-only:** installed higher MSIX versions cannot be
automatically downgraded. Revert the application change in source and ship a
new, higher stable version. Do not retag an old release or reuse its package
version to roll back.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Identity/publisher mismatch | Copy all three exact Partner Center values; do not use development fallback or display name as identity |
| Version rejected | Stable tag format, numeric bounds, fourth component 0, and version higher than the last Store package |
| CI missing gosmo/tuikit | Use a release-ready source without active local module replacements |
| MakeAppx validation failure | Inspect manifest namespace/asset paths and PNG dimensions; never bypass semantic validation |
| No `gossms` command | Enable the alias under Windows Settings > Apps > App execution aliases, reopen Windows Terminal, check for another `gossms.exe` earlier on PATH |
| Store job skipped | Build-only defaults to no submission; automatic submission requires exactly `MSSTORE_AUTO_PUBLISH=true` |
| Authentication/submission failure | Check secret expiry, tenant association, Manager role, Seller/Product IDs, pending submission and first publication status |
| Certification rejection | Resolve Partner Center findings, capability justification, privacy/listing/age rating and WACK results |

## References

- [CLI MSIX packaging](https://learn.microsoft.com/en-us/windows/apps/dev-tools/winapp-cli/guides/packaging-cli)
- [Console execution alias schema](https://learn.microsoft.com/en-us/uwp/schemas/appxpackage/uapmanifestschema/element-uap5-appexecutionalias)
- [Store package requirements](https://learn.microsoft.com/en-us/windows/apps/publish/publish-your-app/msix/app-package-requirements)
- [Microsoft Store Developer CLI](https://learn.microsoft.com/en-us/windows/apps/publish/msstore-dev-cli/overview)
- [CLI commands](https://learn.microsoft.com/en-us/windows/apps/publish/msstore-dev-cli/commands)
- [GitHub Actions and required Partner Center role](https://learn.microsoft.com/en-us/windows/apps/publish/msstore-dev-cli/github-actions)
