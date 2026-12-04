# Publishing goSSMS in the Microsoft Store

Step-by-step: one-time setup, the first submission, and the per-release update
flow (manual first, then automated in `release.yml`). Written 2026-11-29 from
Microsoft's documented process; Partner Center and the `msstore` CLI change
often, so **verify each console screen and CLI flag against the live docs**
(<https://learn.microsoft.com/windows/apps/publish/>) the first time through,
and correct this file where it has drifted.

### Status (2026-12-03)

| Done | Not yet |
|---|---|
| Partner Center account; name `goSSMS` reserved; identity and Store ID `9N8KB271SVXK` known (§ 2) | |
| Manifest template with the real identity (`packaging/windows/AppxManifest.xml.in`) | |
| Logo assets (`packaging/windows/Assets/`, § 3.2) | Entra app + secrets, `microsoft-store` environment (§ 8.1); auto-submit steps are commented out in `msstore.yml` until then (§ 8.2) |
| Store-aware *Check for Updates* and on-disk path mapping (§ 7) | First automated submission, run as `draft` (§ 8.2); PR 79's package tests (§ 11) |
| README § Configuration documents the Store data folder | |
| Pack script `scripts/package-msix.ps1` (§ 3.4), verified on win10cli and win11cli | |
| Local sideload test and WACK run on win11cli, 2026-12-02 (§ 3.5 results) | |
| First submission by hand; live in the Store (§ 5) | |
| Submission workflow `msstore.yml`, called from `release.yml`, untested (§ 8.2) | |

## 0. Decide the packaging route

| Route | What you submit | Signing | Verdict |
|---|---|---|---|
| **MSIX** | `.msix` / `.msixbundle` / `.msixupload` | None needed: the Store re-signs it with a Microsoft certificate | **Use this.** No certificate to buy or renew; the Store handles updates, uninstall and cleanup |
| EXE/MSI | A URL to a hosted installer | Installer must be signed by a CA the Store trusts | Needs an installer (goSSMS has none) and a paid code-signing certificate. Skip |

goSSMS is a single static `gossms.exe` console binary, so an MSIX is just that
exe, a manifest and a few logos. The rest of this document assumes MSIX.

## 1. One-time account setup

**Done:** the account exists and publishes as `radix29` (the
`PublisherDisplayName`, § 2). The steps stay for reference.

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
   go into `AppxManifest.xml` and must match exactly. **Done**; the reserved
   name is `goSSMS` and the values, already in
   `packaging/windows/AppxManifest.xml.in`, are:

   | Manifest field | Value |
   |---|---|
   | `Package/Identity/Name` | `radix29.goSSMS` |
   | `Package/Identity/Publisher` | `CN=E4FB932C-2294-4BD4-9A1A-8BFA1EACA1BE` |
   | `Package/Properties/PublisherDisplayName` | `radix29` |

   The package family name (`Name_PublisherId`) is therefore
   `radix29.goSSMS_<publisher hash>`; README § Configuration writes it as
   `radix29.goSSMS_<id>`. Check the exact family name on the Product identity
   page and in the sideload test (§ 3.5).
   - The **Store ID** is `9N8KB271SVXK` (recorded 2026-12-02). The automation
     in [§ 8](#8-automate-submissions-from-releaseyml) needs it (it is
     `MSSTORE_PRODUCT_ID`), and it forms the listing URL
     `https://apps.microsoft.com/detail/9N8KB271SVXK`.

## 3. Build the MSIX package

An MSIX is a zip with a manifest. `makeappx.exe` (Windows SDK) builds it, so
this step runs on Windows (a `windows-latest` CI job, or the `win11cli` box).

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

The four logos are generated and committed in `packaging/windows/Assets/`
(RGBA PNGs at exactly the sizes above), from `docs/ico/win/`. Plain file names
(no `.scale-200` qualifiers) work without a `resources.pri`. Regenerate them
only if the icon changes: transparent background, glyph inside the safe area.

### 3.3 `AppxManifest.xml`

The source of truth is `packaging/windows/AppxManifest.xml.in`; the build step
substitutes `@VERSION@` (§ 3.1) and `@ARCH@` (`x64` or `arm64`) and writes it
as `AppxManifest.xml` next to `gossms.exe`. Its current content:

```xml
<?xml version="1.0" encoding="utf-8"?>
<Package
  xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"
  xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10"
  xmlns:uap5="http://schemas.microsoft.com/appx/manifest/uap/windows10/5"
  xmlns:rescap="http://schemas.microsoft.com/appx/manifest/foundation/windows10/restrictedcapabilities"
  IgnorableNamespaces="uap uap5 rescap">

  <Identity
    Name="radix29.goSSMS"
    Publisher="CN=E4FB932C-2294-4BD4-9A1A-8BFA1EACA1BE"
    Version="@VERSION@"
    ProcessorArchitecture="@ARCH@" />

  <Properties>
    <DisplayName>goSSMS</DisplayName>
    <PublisherDisplayName>radix29</PublisherDisplayName>
    <Logo>Assets\StoreLogo.png</Logo>
  </Properties>

  <Dependencies>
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
        <!-- Double-clicking a .sql runs `gossms.exe <path>`, which opens the UI
             with the file in a query panel (cmd/gossms selectMode, docs/cli.md § Modes). -->
        <uap:Extension Category="windows.fileTypeAssociation">
          <uap:FileTypeAssociation Name="sqlfiles">
            <uap:DisplayName>SQL Script</uap:DisplayName>
            <uap:SupportedFileTypes>
              <uap:FileType>.sql</uap:FileType>
            </uap:SupportedFileTypes>
          </uap:FileTypeAssociation>
        </uap:Extension>
      </Extensions>
    </Application>
  </Applications>

  <Capabilities>
    <rescap:Capability Name="runFullTrust" />
  </Capabilities>
</Package>
```

Notes:

- `MinVersion` 10.0.17763.0 is Windows 10 1809. MSIX needs 1709+; console apps
  and execution aliases work from 1809.
- PR 79 adds `desktop4:Subsystem="console"` (on the application and the alias)
  and `AppListEntry="none"` (no Start tile). Open decision, see § 11.
- `runFullTrust` is a restricted capability: Partner Center asks you to justify
  it at submission. Answer: "a native Win32 console application; it needs
  unrestricted access to the network and local files (query files, certificate
  files, exports)".
- The Start menu tile and `gossms` from any shell both work. A tile launch opens
  the default terminal host, so tell users to prefer Windows Terminal (the
  README already says so).
- The `.sql` file type association makes goSSMS a choice in *Open with* and
  *Default apps*; Windows never takes the default from SSMS or an editor on
  its own. A double-clicked script starts `gossms.exe "<path>"`, the UI with
  the file open and the Connect dialog over it; the first connect connects
  the script's panel too.
- Do **not** add `internetClient` etc.: full-trust apps are not sandboxed by
  capabilities.

### 3.4 Pack, bundle, and wrap

`scripts\package-msix.ps1` does this (finds `makeappx` on `PATH` or under Windows Kits; checks each exe's architecture):

```powershell
scripts\package-msix.ps1 -Version v1.0.0 -X64Exe dist\x64\gossms.exe -Arm64Exe dist\arm64\gossms.exe -OutDir dist
```

The manual equivalent, with the SDK on `PATH` (`C:\Program Files (x86)\Windows Kits\10\bin\<ver>\x64`):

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
   - Double-click a `.sql` (choose goSSMS under *Open with* first): the UI
     opens with the file in a query panel, and connecting connects it.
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

**Results, 2026-12-02 (win11cli, Windows 11, `v1.0.0` package, x64 only).**
Everything in the list above passed. The Start-menu tile was tried in a second
run the same day (below).

- Needs the Windows SDK (`winget install Microsoft.WindowsSDK.10.0.26100`);
  `package-msix.ps1` then finds `makeappx` by itself.
- **`Add-AppxPackage` and `Remove-AppxPackage` fail over ssh** with
  `0x80070005` ("Failed to initialize PLM"): the ssh session is not
  interactive. Run them (and the app, and WACK) through
  `schtasks /create /sc once /st 23:59 /it /ru radu_ /tr <cmd>` then
  `schtasks /run`; the user's session may be disconnected. Starting the app
  that way with `cmd.exe /k gossms` opens a Windows Terminal window in the
  session for an RDP-driven test.
- Install gave `radix29.goSSMS_1.0.0.0_x64__87avdprvvwptr`, so the package
  family name is `radix29.goSSMS_87avdprvvwptr` (the hash comes from the
  Publisher in the manifest, so the signing certificate subject does not
  change it).
- `gossms` resolves to `%LOCALAPPDATA%\Microsoft\WindowsApps\gossms.exe`
  (the alias); `--version` and `profile list/show/test` work.
- Help > Check for Updates shows the Store text ("installed from the Microsoft
  Store, which keeps it up to date") and no GitHub link.
- Connect dialog with Remember Password, then a query: works. The profile was
  written to `...\Packages\radix29.goSSMS_87avdprvvwptr\LocalCache\Roaming\gossms\`
  (`config.json`, `gossms.key`, `gossms.log`) and nothing to `%AppData%\gossms`.
  After a restart `profile list --all` shows the password as saved and
  `profile test` connects with it.
- `Remove-AppxPackage` removed the package, its data folder and the alias, and
  left no `%AppData%\gossms`.
- **Start-menu tile**, second run (rebuilt `v1.0.0` x64 package, self-signed):
  `Get-StartApps` lists `goSSMS` (`radix29.goSSMS_87avdprvvwptr!gossms`), and
  `shell:AppsFolder\<PFN>!gossms` started in the user's session opened a
  Windows Terminal window running `gossms.exe` that was still alive 12 s later.
  No `desktop4:Subsystem="console"` was needed. The package was removed again.
- **WACK** (`appcert.exe test -appxpackagepath ... -reportoutputpath ...`, run
  elevated in the user's session, ~2 minutes): overall WARNING, every test
  PASS except `DPIAwarenessValidation` ("gossms.exe is not DPI Aware"). That is
  expected for a console binary and does not block certification.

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

Checked 2026-12-03 against Microsoft's Partner Center docs (*Create a new
Microsoft Entra tenant*, *Manage Microsoft Entra applications in your Partner
Center account*, the Store submission API page). Menu labels are quoted from
them; correct this section where the console has drifted.

**1. Give the Partner Center account an Entra tenant.** The account signs in
with a personal Microsoft account, so it has none; creating one is free.

1. Partner Center → gear icon (upper right) → **Account settings**.
2. **Settings** menu → **Tenants** → **Create Microsoft Entra ID**.
3. Follow the wizard. It creates `<name>.onmicrosoft.com` with a new admin
   user who is that tenant's global administrator; record its sign-in name and
   password. (An existing tenant is linked instead with **Associate Microsoft
   Entra ID with your Partner Center account**.)

**2. Create the application.**

1. **Account settings → User management** → **Microsoft Entra applications**
   tab → **Add Microsoft Entra application** → **Create Microsoft Entra
   application**.
2. Display name, e.g. `gossms release workflow`. **Reply URL** is required but
   unused by the CLI: any unique URL, e.g. `https://github.com/radix29/gossms`.
   **Next**.
3. Under **Roles applicable to developer programs** tick **Manager** (the
   submission API requires it). **Create**.

This step needs a Manager who is also global administrator of the tenant. If
Partner Center refuses the personal account, add the tenant's admin user under
**User management → Users** with the Manager role, and sign in as it.

**3. Create the client secret.**

1. **User management → Microsoft Entra applications** → the app's name → **Add
   new key**.
2. The screen shows the **Client ID** and the **Key**. Copy the key now:
   Partner Center never shows it again.
3. The app's page lists each key with its expiry date. Put that date in your
   calendar: an expired key fails the job on the next release. Rotate with
   **Add another key**, update the GitHub secret, then remove the old key.

**4. Record the values.**

| Value | Where |
|---|---|
| Tenant ID, Client ID | User management → the app's name |
| Client secret | The **Add new key** screen (step 3) only |
| Seller ID | Account settings → Legal info → **Developer** tab (not in the docs read; may sit under Organization profile) |
| Store ID | § 2; already in `msstore.yml` as `MSSTORE_PRODUCT_ID` |

**5. Create the GitHub environment** `microsoft-store` (repository Settings →
Environments), with yourself as required reviewer so every release waits for
approval before it submits. Put the values there, not in repository-wide
secrets:

- secrets `AZURE_AD_TENANT_ID`, `AZURE_AD_APPLICATION_CLIENT_ID`,
  `AZURE_AD_APPLICATION_SECRET`, `SELLER_ID`;
- variable `MSSTORE_AUTO_PUBLISH`: `true` submits for certification, `draft`
  uploads a draft submission (`--noCommit`) to review and Submit by hand in
  Partner Center, anything else (or unset) packages only. Start with `draft`.

`MSSTORE_PRODUCT_ID` is not a variable: the Store ID is public, set as a
workflow-level `env` in `msstore.yml`. The package identity is hard-coded in
the manifest template (§ 2), not read from variables as in PR 79.

The CLI docs' "don't use your MSA" warning is about interactive `msstore`
sign-in; the workflow authenticates with the client secret.

### 8.2 Workflow job

> **Currently disabled (2026-12-04): packaging only.** The Entra tenant needs
> a credit card, so the `environment: microsoft-store` line and the two
> submit steps (install CLI, submit) in `msstore.yml` are commented out. The
> workflow downloads, verifies and packs the bundle and keeps
> `gossms.msixbundle` as a 14-day artifact; upload it by hand in Partner
> Center (§ 6). To enable: finish § 8.1, then uncomment those three places
> (marked `DISABLED` in the file). Steps 4 below and `MSSTORE_AUTO_PUBLISH`
> apply only once enabled.

The submission is its own workflow, `.github/workflows/msstore.yml`, taking
the tag as input. Two ways in:

- **Automatic:** `release.yml`'s `microsoft-store` job calls it after
  `release` on a tag push (not after `homebrew`/`apt`, so their failures
  don't hold it back). That job grants it `contents: read` only.
- **By hand:** Actions → *Microsoft Store* → *Run workflow* from `main`, with
  an existing tag, to re-submit without re-running the release (a failed
  certification, an expired upload artifact, a `draft` run to redo). A run
  from any other branch is skipped.

Its one job runs on `windows-latest`, only for a stable tag
(`vMAJOR.MINOR.PATCH`) on `radix29/gossms`, in the `microsoft-store`
environment (whose secrets a called workflow reads directly; nothing is
passed by the caller), serialised by `concurrency`. It checks out the tag,
then:

1. downloads `checksums.txt` and both Windows zips from the tag's release,
   verifies them, and checks `gossms.exe --version` reports the tag;
2. runs `scripts/package-msix.ps1` and wraps the bundle as
   `gossms.msixupload` (the CLI documents `.msix`/`.msixupload` input only);
3. keeps the `.msixbundle` as a 14-day workflow artifact on every run (upload it by hand in Partner Center while `MSSTORE_AUTO_PUBLISH` is unset);
4. if `MSSTORE_AUTO_PUBLISH` is `true` or `draft`, installs the CLI
   (`microsoft/microsoft-store-apppublisher`, the renamed
   `setup-msstore-cli`, v1.4 pinned by SHA; CLI v0.4.4), then runs
   `msstore reconfigure` (output suppressed) and `msstore publish <dist>
   --inputFile … --appId $MSSTORE_PRODUCT_ID` (`--noCommit` for `draft`),
   resetting credentials afterwards.

Not yet run. Per Microsoft's docs, `msstore publish` on an app with a
published submission **deletes any pending draft** and starts a new one from
the last published submission; don't leave hand edits in a draft across a tag.
Whether the new submission keeps the previous package alongside the new one is
not documented: check the first draft's Packages page.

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
   If the fix is in Partner Center or the workflow rather than the binary,
   re-submit the same tag by hand instead (§ 8.2).

## 9. What to add to the repo

| Path | State | Purpose |
|---|---|---|
| `packaging/windows/AppxManifest.xml.in` | **Done** | Manifest template (§ 3.3), `@VERSION@`/`@ARCH@` placeholders, real identity |
| `packaging/windows/Assets/*.png` | **Done** | The four logos (§ 3.2) |
| Code: `version.StoreInstall`, `version.PackageFamilyName`, `config.OnDiskPath` | **Done** | *Check for Updates* defers to the Store; shown paths name the redirected folder (§ 7) |
| `README.md` § Configuration | **Done** | The Store install's data folder |
| `scripts/package-msix.ps1` | **Done** | Assemble, pack and bundle (§ 3.4) from prebuilt exes; unsigned output |
| Package test script, PR check | To do | PR 79's `scripts/test-msix.ps1` and `msix-checks.yml` |
| A privacy policy page | **Done** | Required URL for the listing (§ 4) |
| Workflow | **Done**, not yet run | `.github/workflows/msstore.yml`, called from `release.yml` (§ 8.2) |
| `README.md` § Install, Windows section | To do | Store link once published; the zip-on-`PATH` vs. alias note (§ 7) |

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

## 11. PR 79: an external MSIX implementation to mine

<https://github.com/radix29/gossms/pull/79> (open, titled *[DO NOT MERGE TO
MAIN]*) adds Store packaging and a 560-line owner runbook in its own branch.
Read but not run, and not checked against the live
Microsoft docs. Take parts of it; don't merge it whole.

### Worth taking

- **Workflow.** `msix-store.yml` is a reusable workflow (`workflow_call`),
  called from `release.yml` by a `microsoft-store` job after `release`,
  `homebrew` and `apt`, only for `radix29/gossms` and tags without `-`/`+`.
  - Build and publish are separate jobs. The build always uploads the bundle as
    a 14-day workflow artifact, never a GitHub Release asset.
  - It publishes only when the commit is the tag commit, the tag is reachable
    from `main`, and `MSSTORE_AUTO_PUBLISH` is exactly `true`; otherwise it is
    build-only.
  - Secrets live in the `microsoft-store` environment (§ 8.1); the submission
    is serialised with `concurrency`; the CLI's output is suppressed and its
    credentials reset afterwards.
  - It aborts if `go.mod` still has local `replace` directives.
  - It builds both architectures with `release.yml`'s `-ldflags` and checks
    that `--version` reports the tag.
  - Actions are pinned by SHA; the `msstore` CLI to v0.4.4.
- **Scripts.** `package-msix.ps1` checks the PE architecture and console
  subsystem, fills the manifest template, then runs `makeappx` pack and bundle.
  `test-msix.ps1` asserts the result; `msix-checks.yml` runs those checks,
  secret-free, on PRs.
- **Manifest.** `desktop4:Subsystem="console"` on the application and on the
  alias. Also `AppListEntry="none"`, which drops the Start tile, so a Store
  install starts from a shell as `gossms`. **Open decision: keep the tile or
  not.** Leaning no: a tile launch lands in whatever the default console host
  is (§ 7), and goSSMS is a terminal program.

### Not as is

- **Version mapping.** `scripts/msix-version.ps1` maps `vM.m.p` to
  `(M+1).m.p.0`, so `v1.0.0` would ship as `2.0.0.0`. It answers the
  leading-`0` problem, which no longer applies (§ 3.1). Drop the `+1`; the
  first Store version is `1.0.0.0`. A version once used can never go back
  down, so shipping `2.0.0.0` would waste a major version permanently.
- **Duplicate files.** Its template and assets live under
  `packaging/windows/msix/` (`Package.appxmanifest.template.xml`, three
  binary PNGs, no `Wide310x150Logo.png`), duplicating
  `packaging/windows/AppxManifest.xml.in` and `packaging/windows/Assets/`.
  Point its scripts at the existing files.
- **Identity in variables.** It reads the identity from repository variables
  (`MSIX_IDENTITY_NAME`, …); ours is hard-coded in the template (§ 2). Either
  is fine; pick one.
- **Double build.** Its Windows job runs `go test -p 1 ./...` and `go-winres`
  and builds the exes itself, while `release.yml` already builds the Windows
  zips (with `go-winres`). Prefer packaging the published, checksummed zips
  (§ 8.2) so the Store gets byte-identical binaries, keeping its `--version`
  check.
