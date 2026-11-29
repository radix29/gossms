# Publishing goSSMS in the Microsoft Store

Step-by-step: one-time setup, the first submission, and the per-release update
flow (manual first, then automated in `release.yml`). Written 2026-11-29 from
Microsoft's documented process; Partner Center and the `msstore` CLI change
often, so **verify each console screen and CLI flag against the live docs**
(<https://learn.microsoft.com/windows/apps/publish/>) the first time through,
and correct this file where it has drifted.

The manifest template is in the repo (`packaging/windows/AppxManifest.xml.in`,
real Partner Center identity filled in). The logo assets, build script and
workflow job are not yet; see [§ 9](#9-what-to-add-to-the-repo).

## 0. Decide the packaging route

| Route | What you submit | Signing | Verdict |
|---|---|---|---|
| **MSIX** | `.msix` / `.msixbundle` / `.msixupload` | None needed: the Store re-signs it with a Microsoft certificate | **Use this.** No certificate to buy or renew; the Store handles updates, uninstall and cleanup |
| EXE/MSI | A URL to a hosted installer | Installer must be signed by a CA the Store trusts | Needs an installer (goSSMS has none) and a paid code-signing certificate. Skip |

goSSMS is a single static `gossms.exe` console binary, so an MSIX is just that
exe, a manifest and a few logos. The rest of this document assumes MSIX.

## 1. One-time account setup

1. **Create a Partner Center developer account** at
   <https://partner.microsoft.com/dashboard/registration> and choose the
   *Windows & Xbox / App developer* program.
   - *Individual* account: Microsoft made individual registration free in 2025
     (it used to be a one-time ~USD 19 fee); verify the current price.
   - *Company* account: a one-time fee (~USD 99) plus business verification
     (D-U-N-S number or equivalent), which takes days to weeks.
   - Pick the type deliberately. The publisher display name shown in the Store
     is the account name, and changing the account type later is painful.
     An individual account is enough for a solo project; use a company account
     only if the listing should read as an organisation.
2. Complete identity verification (government ID for individuals) and tax and
   payout profile (needed even for free apps in some markets).
3. Turn on two-factor sign-in for the account. A compromised Partner Center
   account can push a malicious update to every Store user.

## 2. Reserve the product name and get the package identity

1. Partner Center → **Apps and games** → **New product** → **MSIX or PWA app**.
2. Reserve the name. **Name risk:** "goSSMS" echoes Microsoft's SSMS trademark.
   Store policy 10.1 rejects apps that imply affiliation or impersonate another
   product. Reserve `goSSMS` first; if certification objects, fall back to a
   descriptive name such as `goSSMS - terminal client for SQL Server`. In every
   case the description must state that it is an independent project, not
   affiliated with or endorsed by Microsoft. A reservation lasts 3 months
   unless a submission is made.
3. Open **Product management → Product identity** and copy three values. They
   go into `AppxManifest.xml` and must match exactly:
   - `Package/Identity/Name`, like `radix29.goSSMS`
   - `Package/Identity/Publisher`, like `CN=XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX`
   - `Package/Properties/PublisherDisplayName`
   - Also note the **Store ID** (12 characters, like `9NXXXXXXXXXX`); the
     automation in [§ 8](#8-automate-submissions-from-releaseyml) needs it, and
     it forms the listing URL `https://apps.microsoft.com/detail/<StoreID>`.

## 3. Build the MSIX package

An MSIX is a zip with a manifest. `makeappx.exe` (Windows SDK) builds it, so
this step runs on Windows (a `windows-latest` CI job, or the `win10cli` box).

### 3.1 Version mapping

MSIX versions are four-part `Major.Minor.Build.Revision`, and the Store
**reserves the last part: it must be `0`**. Versions must also increase with
every submission and cannot be reused. goSSMS reaches `v1.0.0` with the next
release, so the mapping is direct and the leading-`0` major problem never
arises: append `.0` to the tag (`v1.0.0` → `1.0.0.0`, `v1.2.3` → `1.2.3.0`).
No version below `1.0.0` was ever submitted, so nothing needs to be offset.

The mapping belongs in one place (the CI step in [§ 8](#8-automate-submissions-from-releaseyml)).

### 3.2 Package layout

```
msix_root/
  AppxManifest.xml
  gossms.exe                      # windows/amd64 build, or arm64 for that package
  LICENSE
  Assets/
    StoreLogo.png                 # 50x50
    Square44x44Logo.png           # 44x44
    Square150x150Logo.png         # 150x150
    Wide310x150Logo.png           # 310x150 (optional)
```

Generate the logos from `docs/ico/win/gossms-256.png` (or `gossms_logo.png`).
Plain file names (no `.scale-200` qualifiers) work without a `resources.pri`.
Use a transparent background and keep the glyph inside the safe area.

### 3.3 `AppxManifest.xml`

```xml
<?xml version="1.0" encoding="utf-8"?>
<Package
  xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"
  xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10"
  xmlns:uap5="http://schemas.microsoft.com/appx/manifest/uap/windows10/5"
  xmlns:rescap="http://schemas.microsoft.com/appx/manifest/foundation/windows10/restrictedcapabilities"
  IgnorableNamespaces="uap uap5 rescap">

  <Identity
    Name="PASTE_IDENTITY_NAME"
    Publisher="PASTE_IDENTITY_PUBLISHER"
    Version="1.0.0.0"
    ProcessorArchitecture="x64" />   <!-- "arm64" for the arm64 package -->

  <Properties>
    <DisplayName>goSSMS</DisplayName>
    <PublisherDisplayName>PASTE_PUBLISHER_DISPLAY_NAME</PublisherDisplayName>
    <Logo>Assets\StoreLogo.png</Logo>
  </Properties>

  <Dependencies>
    <!-- Windows 10 1809 minimum; MSIX itself needs 1709+, console apps and
         execution aliases are fine from here. -->
    <TargetDeviceFamily Name="Windows.Desktop" MinVersion="10.0.17763.0" MaxVersionTested="10.0.26100.0" />
  </Dependencies>

  <Resources>
    <Resource Language="en-us" />
  </Resources>

  <Applications>
    <Application Id="gossms" Executable="gossms.exe" EntryPoint="Windows.FullTrustApplication">
      <uap:VisualElements
        DisplayName="goSSMS"
        Description="Terminal reimplementation of SQL Server Management Studio"
        BackgroundColor="transparent"
        Square150x150Logo="Assets\Square150x150Logo.png"
        Square44x44Logo="Assets\Square44x44Logo.png">
        <uap:DefaultTile Wide310x150Logo="Assets\Wide310x150Logo.png" />
      </uap:VisualElements>
      <Extensions>
        <!-- Puts `gossms` on PATH, so a Store install behaves like the zip. -->
        <uap5:Extension Category="windows.appExecutionAlias" Executable="gossms.exe" EntryPoint="Windows.FullTrustApplication">
          <uap5:AppExecutionAlias>
            <uap5:ExecutionAlias Alias="gossms.exe" />
          </uap5:AppExecutionAlias>
        </uap5:Extension>
      </Extensions>
    </Application>
  </Applications>

  <Capabilities>
    <rescap:Capability Name="runFullTrust" />
  </Capabilities>
</Package>
```

Notes:

- `runFullTrust` is a restricted capability: Partner Center asks you to justify
  it at submission. Answer: "a native Win32 console application; it needs
  unrestricted access to the network and local files (query files, certificate
  files, exports)".
- The Start menu tile and `gossms` from any shell both work. A tile launch opens
  the default terminal host, so tell users to prefer Windows Terminal (the
  README already says so).
- Do **not** add `internetClient` etc.: full-trust apps are not sandboxed by
  capabilities.

### 3.4 Pack, bundle, and wrap

Run on Windows with the SDK on `PATH` (`C:\Program Files (x86)\Windows Kits\10\bin\<ver>\x64`):

```bat
:: one package per architecture (manifest ProcessorArchitecture differs)
makeappx pack /d msix_amd64 /p dist\gossms_x64.msix
makeappx pack /d msix_arm64 /p dist\gossms_arm64.msix

:: bundle both into a single submission artifact
makeappx bundle /d dist\bundle_in /p dist\gossms.msixbundle /bv 1.0.0.0
```

`dist\bundle_in` contains the two `.msix` files. The bundle version `/bv`
equals the package version. Partner Center accepts a `.msixbundle` directly;
a `.msixupload` (a zip of the bundle, optionally with symbols) is the form
Visual Studio produces, and is also accepted.

### 3.5 Test locally before submitting

The Store signs the package, but a local install needs a signature:

1. Create a throwaway self-signed certificate whose subject equals the manifest
   `Publisher`, `New-SelfSignedCertificate -Type Custom -Subject "CN=..." -KeyUsage DigitalSignature -CertStoreLocation Cert:\CurrentUser\My -TextExtension @("2.5.29.37={text}1.3.6.1.5.5.7.3.3","2.5.29.19={text}")`.
2. Sign a **test copy**: `signtool sign /fd SHA256 /a /f test.pfx /p <pw> gossms_x64.msix`
   (and trust the certificate in *Local Machine → Trusted People*).
3. `Add-AppxPackage .\gossms_x64.msix`, then check:
   - `gossms --version` from a fresh terminal (alias works).
   - The Start menu tile launches the TUI.
   - Connect, run a query, save/load a connection profile and restart
     (see the AppData gotcha in [§ 7](#7-known-gotchas)).
     Confirm the profile landed in
     `%LocalAppData%\Packages\radix29.goSSMS_<id>\LocalCache\Roaming\gossms`,
     and that `gossms profile show` for a profile whose password cannot be
     opened names that folder, not `%AppData%\gossms`.
   - Help > Check for Updates says the Store delivers updates and shows no
     GitHub link.
   - `Remove-AppxPackage` leaves no residue you care about.
4. Run the **Windows App Certification Kit** (`appcert.exe`, ships with the
   SDK) against the package. It is the same test the Store runs; failures there
   are failures in certification.

Never upload the self-signed copy: upload the unsigned package.

## 4. Prepare the listing

Prepare all of this once; per-release submissions reuse it.

| Item | Requirement / content |
|---|---|
| Category | Developer tools |
| Pricing | Free, no trial |
| Markets | All, or restrict; export-control self-classification is required |
| **Privacy policy URL** | **Required**: the app uses the network and stores connection profiles. Publish a short page (for example in the repo, rendered on GitHub) stating: no telemetry, connection profiles and settings stay on the machine, the only outbound traffic is the user's own SQL Server connections and the optional update check |
| Age rating | IARC questionnaire in Partner Center; answers are all "no", expected rating 3+/E |
| Description | What it is, supported SQL Server versions (2016 SP1 and later, per the README), key features, plus "Independent project, not affiliated with or endorsed by Microsoft. SQL Server is a trademark of Microsoft" |
| Screenshots | At least 1, PNG, 1366x768 or larger (up to 10). Take them in Windows Terminal with demo data; no real server names or credentials |
| Store logos | 300x300 (1:1) at minimum; 720x1080 / 1080x1080 optional boxart for better placement |
| Search terms | `sql server`, `ssms`, `tui`, `terminal`, `database`, `t-sql` (up to 7) |
| Website / support | `https://github.com/radix29/gossms`, issues URL, or the Discord invite from `RELEASE.md` |
| Release notes ("What's new") | Per submission; paste from `RELEASE.md` |
| System requirements | Optional; mention a network path to SQL Server |
| **Notes for certification** | **Fill this in carefully, see § 5** |

### Licence and contributions

goSSMS is GPL-3.0-or-later. As the sole copyright holder you can distribute it
under the Store's Standard Application License Terms as well. The repo has
external contributors, so before the first submission confirm each contributor
is fine with Store distribution, or keep their code under GPL terms only and
link to the source in the listing (do this regardless). The FSF considers GPL
and the Store's end-user terms incompatible for third-party recipients, so also
state in the listing that source is available at the GitHub URL.

## 5. First submission

1. Product → **Start your submission**, and fill the sections in order:
   **Pricing and availability**, **Properties**, **Age ratings**,
   **Packages**, **Store listings**, **Submission options**.
2. **Packages:** upload `gossms.msixbundle` (or the `.msixupload`). Validation
   runs immediately; fix any manifest/identity mismatch it reports (the common
   ones are wrong `Publisher`, version with non-zero last part, missing logo).
3. **Submission options:**
   - *Publishing:* "Publish as soon as certification completes" for the first one.
   - *Notes for certification*, example text: "goSSMS is a terminal (console) UI
     for Microsoft SQL Server. It starts in a console window. It needs a SQL
     Server to connect to for anything beyond the Connect dialog; to test:
     press F1 for help, F5 or the menu for Connect, and use the free SQL
     Server 2022 Developer edition or the container image
     `mcr.microsoft.com/mssql/server`. Command-line mode: run `gossms help`
     from any shell." Giving testers a reachable, throwaway SQL Server (a
     disposable Azure SQL database with a read-only login, say) makes passing
     much more likely than assuming they will install one.
   - Declare the `runFullTrust` justification when prompted.
4. **Submit to the Store.** Certification normally takes up to 3 business days
   (often hours). Status shows under the submission; failures come with a
   report listing the policy numbers violated. Fix, bump the package version
   (a rejected version number is not burned for a package that never published,
   but bump anyway to be safe) and resubmit.
5. After publication, check the listing URL, install it on a clean Windows
   machine from the Store (not a sideload), and run the same checks as § 3.5.

## 6. Releasing an update (every tag)

Per-release flow, manual version first:

1. Tag the release as usual; `release.yml` publishes the GitHub assets.
2. Build the MSIX bundle with the new version (§ 3, version mapping § 3.1).
   The `.exe` inside must be the same release build, built with the same
   `-ldflags` as the zip (`Version`/`Commit`/`Date`, the Windows resources).
3. Partner Center → the product → **Update** (under *Submission*) → creates a
   new submission pre-filled from the last one.
4. **Packages:** remove the old bundle, upload the new. The version must be
   strictly greater than the last published one.
5. **Store listings → What's new in this version:** paste the release notes.
   Update screenshots only if the UI changed.
6. **Submit**. Certification re-runs (usually faster than the first time).
7. Users receive the update through the Store's normal app update mechanism
   (automatic by default, on a delay of hours up to a day or so after
   publication). Optional: *Submission options → Release schedule*, or
   *Gradual rollout* to a percentage of users for risky releases.
8. Verify: Store listing shows the new version; `winget upgrade --source msstore`
   or the Store's *Library → Get updates* offers it on a test machine.

An accepted submission cannot be edited or recalled. A bad release is fixed by
submitting a new, higher version, so keep the pre-submission tests (§ 3.5) as
a gate.

## 7. Known gotchas

- **AppData virtualization — accepted.** A packaged full-trust app that writes
  under `%AppData%` (goSSMS config comes from `os.UserConfigDir()`, in
  `internal/config/config.go`) has those writes redirected into
  `%LocalAppData%\Packages\<PackageFamilyName>\LocalCache\Roaming`
  (copy-on-write: reads fall through to the real `%AppData%`). goSSMS keeps
  this default rather than declaring the `unvirtualizedResources` restricted
  capability, which needs Partner Center justification and risks
  certification. Consequences, documented in README § Configuration:
  - A user's existing zip-install config is visible to the Store build, but
    edits made by the Store build stay in its private copy; the two diverge.
  - Uninstalling the Store app **deletes** its copy (profiles, saved-password
    key, log, recovered queries).
  - Explorer and editors look at the real `%AppData%\gossms` and do not see
    what the Store build wrote. Paths goSSMS *shows* (crash log, recovered
    queries, the CLI's key-file warning) therefore go through
    `config.OnDiskPath`, which maps them to the `LocalCache\Roaming` folder;
    the family name comes from the install folder's name
    (`version.PackageFamilyName`). File I/O keeps the `%AppData%` path.
  - A zip `gossms.exe` earlier on `PATH` than the execution alias reads the
    real `%AppData%` only, so CLI and TUI may see different profiles.
- **"Check for Updates".** The Help menu action (`internal/tui/update_check.go`)
  points at the GitHub releases. In a Store install the Store owns updates, and
  an app that tells users to download a binary elsewhere can fail policy 10.2.
  Handled at runtime: `version.StoreInstall` reports a package install by the
  `AppxManifest.xml` beside `gossms.exe`, and the dialog then makes no GitHub
  request and says updates come from the Store. No build flag is involved, so
  the package keeps reusing the release zip's exe unchanged. Keep the manifest
  at the package root (§ 3.2), next to the exe.
- **Execution alias vs. an existing `gossms.exe`.** If a user also has the zip
  install earlier on `PATH`, that one wins. Note it in the README Windows
  section.
- **Console host.** A Start-menu launch opens whatever the default terminal is.
  The legacy conhost garbles the UI (README warning); recommend Windows
  Terminal in the listing description.
- **Sideloaded vs. Store signature.** Store-installed packages have a Microsoft
  publisher signature; do not publish the test-signed package anywhere.
- **Version never goes backwards** (§ 3.1). A failed first attempt with a
  higher mapped version locks you into it.

## 8. Automate submissions from `release.yml`

Automation only works after the **first submission was made by hand** (§ 5): the
Store API cannot create a product, only submit updates to an existing one.

### 8.1 One-time: API credentials

1. Partner Center → **Account settings → Tenant administration → Microsoft
   Entra ID** (associate the account with an Entra tenant; the free tenant
   created with a Microsoft account works).
2. **Account settings → User management → Microsoft Entra applications → Add
   Microsoft Entra application → New**. Create the app registration, give it the
   **Manager** role, and create a client secret (24 months max).
3. Record: **Tenant ID**, **Client ID**, **Client secret**, **Seller ID**
   (Account settings → Organisation profile → Legal info) and the product
   **Store ID** (§ 2).
4. Add four repository secrets in GitHub: `PARTNER_CENTER_TENANT_ID`,
   `PARTNER_CENTER_CLIENT_ID`, `PARTNER_CENTER_CLIENT_SECRET`,
   `PARTNER_CENTER_SELLER_ID`; and a repository variable `STORE_PRODUCT_ID`.
5. Put the **secret's expiry date** in your calendar. An expired secret makes
   the job fail on the next release; rotate it and update the GitHub secret.

### 8.2 Workflow job (sketch)

Add a job after `release`, Windows runner, gated on a real tag like the
`homebrew` and `apt` jobs. This is a sketch, not a tested file; check the
`msstore` options with `msstore publish --help` since the CLI is still
versioned as preview.

```yaml
  microsoft-store:
    name: Submit to the Microsoft Store
    runs-on: windows-latest
    needs: release
    if: github.ref_type == 'tag'

    steps:
      - uses: actions/checkout@v4

      - name: Download the release archives
        shell: pwsh
        env:
          TAG: ${{ github.ref_name }}
          GH_TOKEN: ${{ github.token }}
        run: |
          foreach ($a in 'amd64','arm64') {
            gh release download $env:TAG --pattern "gossms_${env:TAG}_windows_$a.zip" --dir dl
            Expand-Archive "dl/gossms_${env:TAG}_windows_$a.zip" -DestinationPath "dl/$a"
          }
          # (verify against checksums.txt here, as the apt job does)

      - name: Compute the MSIX version
        shell: pwsh
        env:
          TAG: ${{ github.ref_name }}
        run: |
          $v = $env:TAG.TrimStart('v')              # 1.0.0
          "MSIX_VERSION=$v.0" | Out-File -Append $env:GITHUB_ENV

      - name: Assemble and pack
        shell: pwsh
        run: |
          # for each arch: copy exe + LICENSE + Assets + manifest (version and
          # ProcessorArchitecture substituted) into msix_<arch>, then
          # makeappx pack, then makeappx bundle /bv $env:MSIX_VERSION

      - uses: microsoft/setup-msstore-cli@v1

      - name: Configure and publish
        shell: pwsh
        env:
          T: ${{ secrets.PARTNER_CENTER_TENANT_ID }}
          C: ${{ secrets.PARTNER_CENTER_CLIENT_ID }}
          S: ${{ secrets.PARTNER_CENTER_CLIENT_SECRET }}
          SELLER: ${{ secrets.PARTNER_CENTER_SELLER_ID }}
          PRODUCT: ${{ vars.STORE_PRODUCT_ID }}
        run: |
          msstore reconfigure --tenantId $env:T --clientId $env:C --clientSecret $env:S --sellerId $env:SELLER
          msstore publish dist/gossms.msixbundle --appId $env:PRODUCT
```

Design points that matter:

- It consumes the already-published, checksummed zips, as the Homebrew and apt
  jobs do, so the Store gets byte-identical binaries.
- The submission goes into certification automatically but **does not skip the
  review**. A failed certification is reported only in Partner Center (and by
  email); add a note to the release checklist to check it a day later. The job
  turning green means "submitted", not "published".
- For the first few releases consider `--noCommit` (leave the submission as a
  draft so you can review it in Partner Center and press Submit by hand) until
  you trust the pipeline.
- Do not let a Store failure block the GitHub release: keep the job after
  `release` and not a dependency of it.

### 8.3 Per-release checklist (once automated)

1. `git tag vX.Y.Z` and push (the user commits and tags; see `CLAUDE.md`).
2. Watch `release.yml`: `release`, `homebrew`, `apt`, `microsoft-store` all green.
3. Partner Center → submission status: *In certification* → *Published*.
4. Install/update from the Store on a test machine; run `gossms --version`.
5. If rejected: read the report, fix, push a new patch tag (never reuse a tag).

## 9. What to add to the repo

None of this exists yet:

| Path | Purpose |
|---|---|
| `packaging/windows/AppxManifest.xml.in` | **Exists.** Manifest template (§ 3.3) with `@VERSION@` and `@ARCH@` placeholders and the real Partner Center identity |
| `packaging/windows/Assets/*.png` | Store logos generated from `docs/ico/win/` (§ 3.2) |
| `packaging/windows/build-msix.ps1` | Assemble, pack and bundle (§ 3.4); used by CI and by hand |
| A privacy policy page | Required URL for the listing (§ 4) |
| `.github/workflows/release.yml` job | § 8.2 |
| Code change | **Done.** *Check for Updates* defers to the Store when running packaged (§ 7) |
| `README.md` § Install | Add the Store link once published |

Per the repo rules, a new document owner row belongs in `ARCHITECTURE.md`
§ Which document owns what only if this file becomes the authority others cite;
as a runbook it is referenced from `RELEASE.md`'s release steps once it is real.

## 10. Quick reference

- Partner Center: <https://partner.microsoft.com/dashboard>
- Publishing docs: <https://learn.microsoft.com/windows/apps/publish/>
- MSIX packaging: <https://learn.microsoft.com/windows/msix/>
- Store policies: <https://learn.microsoft.com/windows/apps/publish/store-policies>
- `msstore` CLI: <https://learn.microsoft.com/windows/apps/publish/msstore-dev-cli/overview>
- Submission API (REST alternative to the CLI): <https://learn.microsoft.com/windows/uwp/monetize/create-and-manage-submissions-using-windows-store-services>
