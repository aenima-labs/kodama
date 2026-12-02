# Kodama — iOS apps: Apple team, signing and releases

> **Status:** Active
> **Owner:** Anton Chernov
> **Last updated:** 2026-12-01
> **Version:** 0.5

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 0.5     | 2026-12-01 | Anton  | Now a reference for how the iOS apps are signed and released. The switch-over history (Safari stopgap, portal steps, the 15 Nov certificate mishap) is cut; the repository is `aenima-labs/kodama`. |
| 0.4     | 2026-11-15 | Anton  | First releases (builds 26, 27) lost their certificates: the CI certs token is read-only. Match seeded locally, one orphan certificate revoked, read-only releases; the workflow checks push access before `force_match`. |
| 0.3     | 2026-11-15 | Anton  | Steps 2–5 done in the portals: Free Apps agreement active, App IDs and App Store Connect records for both apps, company name "Chernov Consulting OÜ", API access and the Admin key "Kodama CI". |
| 0.2     | 2026-11-15 | Anton  | Apple approved the team the same day: Chernov Consulting OU, `QSV234QAPF`, set with `inv ios.team`. |
| 0.1     | 2026-11-15 | Anton  | Why the apps move, what changed in the repo (new bundle IDs, one team file, `ios.team` / `ios.check`), the switch-over steps, and the Safari workaround until then. |

---

## 1. Team and bundle IDs

Both iOS apps are signed by the **Chernov Consulting OÜ** organization team, team ID **`QSV234QAPF`** (since 15 Nov 2026). Apple transfers only apps that have had an App Store release, and Kodama's were TestFlight-only, so the move from Anton's lapsed individual team (`H5GUXF2ES5`) gave them new App IDs; the old records stay with the old account.

| | Value |
|---|---|
| Team | `QSV234QAPF`, Chernov Consulting OÜ (the public company name, which only Apple support can change) |
| Listener bundle ID | `house.kodama.listener` (Associated Domains, NFC Tag Reading) |
| Donor bundle ID | `house.kodama.donor` (Associated Domains) |
| App Store Connect records | "Kodama Listener", "Kodama Donor"; the home-screen name is "Kodama" (`CFBundleDisplayName`) |
| Match branch (`chernov-consulting/kodama-ios-certs`) | `chernov-consulting` |

`house.kodama.*` is the reverse of `kodama.house`, which we own, and does not name the company that signs it. Android keeps `app.kodama.*`, and the macOS listener (not distributed) keeps `app.kodama.listener`. The Free Apps agreement is active; Paid Apps is not signed, and TestFlight does not need it.

## 2. In the repo

- **One team file**: `apps/apple-team.xcconfig`. Both Xcode projects include it from `ios/Flutter/{Debug,Release}.xcconfig`, and `project.pbxproj` does not set `DEVELOPMENT_TEAM`. Both Fastfiles read it and pass the team to match, to `update_code_signing_settings`, and into a copy of `ExportOptions.plist`. With the placeholder (`XXXXXXXXXX`) simulator builds work, and device builds and releases stop with a message pointing at the file.
- **The lanes register their App ID** under the API key's team if it is missing, and enable Associated Domains (both apps) and NFC Tag Reading (listener). The App Store Connect app record cannot be created through the API: for a new app, create it once by hand (App Store Connect → Apps → + → New App: platform iOS, English (U.S.), SKU = bundle ID, full access).
- **`uv run inv ios.team --id=<ID>`** writes the team file and rewrites the App IDs in the two web apps' `apple-app-site-association` (applinks: invite links `/l/*`) and in the `kodama-website` checkout's file (webcredentials: passkeys on `kodama.house`).
- **`uv run inv ios.check`** verifies that the bundle IDs, the team file, the xcconfig includes, the fastlane files, the entitlements and the three association files agree. `--live` also fetches what `kodama.house`, `dev.listener.kodama.house` and `dev.donor.kodama.house` serve and what Apple's CDN has cached (devices read the CDN, which can lag by hours). Run it after any Xcode project change: a missing entitlement still signs and uploads.

## 3. Certificates and releases

Releases go to TestFlight only through Actions → **Release iOS (TestFlight)** (`release-ios.yml`, `app=both`, `force_match=false`).

CI cannot create certificates: `MATCH_GIT_BASIC_AUTHORIZATION` is read-only by design (CI reads certificates; a person makes them), and with `force_match` the workflow stops if the token cannot push. To create or renew the certificate and profiles, run match once on a Mac with push access to `kodama-ios-certs`, from `apps/listener/ios`:

```bash
MATCH_GIT_URL=git@github.com:chernov-consulting/kodama-ios-certs.git fastlane match appstore --app_identifier house.kodama.listener,house.kodama.donor --api_key_path <key.json>
```

`<key.json>` holds `key_id`, `issuer_id` and `key` (the `.p8` contents, inline; a path is not accepted). The passphrase is the `MATCH_PASSWORD` secret. The team allows two Apple Distribution certificates; a certificate whose private key is lost (for example made by a CI runner that could not push) has to be revoked before match can make a new one.

The App Store Connect API key is the Admin team key **Kodama CI**, key ID `8K289867VW` (Admin, because match creates the distribution certificate). Apple lets the `.p8` be downloaded once; the Issuer ID is on the same page. To rotate it:

```bash
gh secret set APP_STORE_CONNECT_KEY_ID --repo aenima-labs/kodama
gh secret set APP_STORE_CONNECT_ISSUER_ID --repo aenima-labs/kodama
base64 -i AuthKey_<KEYID>.p8 | gh secret set APP_STORE_CONNECT_API_KEY_P8 --repo aenima-labs/kodama
```

`MATCH_PASSWORD`, `MATCH_GIT_URL` and `MATCH_GIT_BASIC_AUTHORIZATION` stay as they are. Keep the `.p8` in a password manager, not in Downloads.

## 4. Testers and phones

- Internal testers are in the TestFlight group "Team" of each app (auto-distribute).
- On a phone, an invite link `https://dev.listener.kodama.house/l/enroll/<code>` opens the installed app, which enrolls there; **Create passkey** works with Face ID. A passkey made earlier in Safari signs in too: it is saved for `kodama.house`, the relying party of web and app alike.
- A free Personal Team cannot sign the Associated Domains entitlement, so native passkeys and invite links do not work in its builds.
