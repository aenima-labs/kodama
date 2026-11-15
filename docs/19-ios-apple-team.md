# Kodama — iOS apps on the Chernov Consulting Apple team

> **Status:** Done: both apps on TestFlight under `QSV234QAPF`, match seeded. Open: Apple's CDN to pick up the dev invite-link files
> **Owner:** Anton Chernov
> **Last updated:** 2026-11-15
> **Version:** 0.4

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 0.4     | 2026-11-15 | Anton  | First releases (builds 26, 27) lost their certificates: the CI certs token is read-only. Match seeded locally, one orphan certificate revoked, read-only releases; the workflow checks push access before `force_match`. |
| 0.3     | 2026-11-15 | Anton  | Steps 2–5 done in the portals: Free Apps agreement active, App IDs and App Store Connect records for both apps, company name "Chernov Consulting OÜ", API access and the Admin key "Kodama CI". |
| 0.2     | 2026-11-15 | Anton  | Apple approved the team the same day: Chernov Consulting OU, `QSV234QAPF`, set with `inv ios.team`. |
| 0.1     | 2026-11-15 | Anton  | Why the apps move, what changed in the repo (new bundle IDs, one team file, `ios.team` / `ios.check`), the switch-over steps, and the Safari workaround until then. |

---

## 1. Why

Anton's individual Apple Developer membership (team `H5GUXF2ES5`) was not renewed. Since then every TestFlight release fails on App Store Connect's first call ("A required agreement is missing or has expired"). The last build that shipped is from 5 Oct, before native passkey sign-in. The apps move to the **Chernov Consulting OU** organization team, team ID **`QSV234QAPF`** (approved 15 Nov 2026).

The apps cannot be *transferred*: Apple only transfers an app that has had at least one App Store release, and both accounts must have accepted the current agreements. Kodama's apps were TestFlight-only. So they get new App IDs under the new team, and the old records stay behind with the lapsed account.

| | Before | After |
|---|---|---|
| Team | `H5GUXF2ES5` (individual, lapsed) | `QSV234QAPF`, Chernov Consulting OU |
| Listener bundle ID | `app.kodama.listener` | `house.kodama.listener` |
| Donor bundle ID | `app.kodama.donor` | `house.kodama.donor` |
| Match branch (`kodama-ios-certs`) | `master` | `chernov-consulting` |

`house.kodama.*` is the reverse of `kodama.house`, which we own, and does not name the company that signs it. Android keeps `app.kodama.*`, and the macOS listener (not distributed) keeps `app.kodama.listener`.

## 2. What changed in the repo

- **One team file**: `apps/apple-team.xcconfig`. Both Xcode projects include it from `ios/Flutter/{Debug,Release}.xcconfig`, and `project.pbxproj` no longer sets `DEVELOPMENT_TEAM`. Both Fastfiles read it and pass the team to match, to `update_code_signing_settings`, and into a copy of `ExportOptions.plist`. Until it is set (`XXXXXXXXXX`), simulator builds work, and device builds and releases stop with a message pointing at the file.
- **The lanes register their App ID** under the API key's team if it is missing, and enable Associated Domains (both apps) and NFC Tag Reading (listener). The listener lane did not do this before.
- **`uv run inv ios.team --id=<ID>`** writes the team file and rewrites the App IDs in the two web apps' `apple-app-site-association` (applinks: invite links `/l/*`) and in the `kodama-website` checkout's file (webcredentials: passkeys on `kodama.house`).
- **`uv run inv ios.check`** verifies the bundle IDs, the team file, the xcconfig includes, the fastlane files, the entitlements and the three association files agree. `--live` also fetches what `kodama.house`, `dev.listener.kodama.house` and `dev.donor.kodama.house` serve and what Apple's CDN has cached (`--prod` adds the prod hosts, not deployed yet).

## 3. Until the first build under the new team is installed: Safari

No native build signed by the new team exists yet, so the iPhone path is the listener **web** app in Safari:

1. Delete any Kodama TestFlight app from the phone. Its entitlements still claim `/l/*` on the dev host, so it opens invite links and ignores them.
2. Mint an invite (`kdctl --env dev invites mint --presence <slug> --listener <id>`) and open the link on the phone in Safari. **Create passkey** with Face ID, then sign in by holding the tree.
3. The passkey is saved in iCloud Keychain for `kodama.house`, the relying party for web and app alike. Once the native app ships with `webcredentials:kodama.house` under the new team, it uses the same passkey, so nobody enrols twice.

A free Personal Team is no shortcut: it cannot sign the Associated Domains entitlement, and without it the native passkey call fails.

## 4. Switch-over

1. **Team ID**: `QSV234QAPF` (developer.apple.com → Account → Membership details). Done.
2. **Agreements**: in App Store Connect → Business, accept the Free Apps agreement. A missing agreement was the error that stopped the last runs. Done: Free Apps is active. Paid Apps is not signed; TestFlight does not need it.
3. **App IDs**: Certificates, Identifiers & Profiles → Identifiers → +, App IDs `house.kodama.listener` (Associated Domains, NFC Tag Reading) and `house.kodama.donor` (Associated Domains). The lanes would also create them, but App Store Connect needs them before step 4. Done.
4. **App records**: App Store Connect → Apps → + → New App, one per bundle ID (platform iOS, English (U.S.), SKU = bundle ID, full access). Done: "Kodama Listener" and "Kodama Donor". The first record also set the team's public company name, **Chernov Consulting OÜ**, which only Apple support can change. The home-screen name stays "Kodama" (`CFBundleDisplayName`).
5. **API key**: App Store Connect → Users and Access → Integrations → App Store Connect API. The organization first has to request API access (accepts Apple's API terms; approved at once). Done: Admin team key **Kodama CI**, key ID `8K289867VW` (Admin, because match creates the distribution certificate). Apple lets the `.p8` be downloaded once, and the Issuer ID is on the same page. The three secrets on `chernov-consulting/kodama` were replaced with this key on 15 Nov. To rotate it later:
   ```bash
   gh secret set APP_STORE_CONNECT_KEY_ID --repo chernov-consulting/kodama
   gh secret set APP_STORE_CONNECT_ISSUER_ID --repo chernov-consulting/kodama
   base64 -i AuthKey_<KEYID>.p8 | gh secret set APP_STORE_CONNECT_API_KEY_P8 --repo chernov-consulting/kodama
   ```
   `MATCH_PASSWORD`, `MATCH_GIT_URL` and `MATCH_GIT_BASIC_AUTHORIZATION` stay as they are. Then move the `.p8` somewhere safe (a password manager) and delete it from Downloads.
6. **Team in the repo**: done on this branch (`uv run inv ios.team --id=QSV234QAPF`). Merge to `main`: the deploy publishes the web apps' association files, so invite links on `dev.listener.kodama.house` and `dev.donor.kodama.house` open the new apps. Until then those hosts still name the old team. The `kodama-website` change is pushed, and `kodama.house` and Apple's CDN already list both new apps for passkeys.
7. **Wait for Apple's CDN**: `uv run inv ios.check --live` until every line passes. Devices read the association files from Apple's CDN, not from our hosts, and the CDN can lag by hours.
8. **Certificates, then the first release**: CI cannot create certificates. `MATCH_GIT_BASIC_AUTHORIZATION` is read-only by design (CI reads certificates; a person makes them), and with `force_match` the workflow now stops if the token cannot push. So run match once on a Mac with push access to `kodama-ios-certs`, from `apps/listener/ios`:
   ```bash
   MATCH_GIT_URL=git@github.com:chernov-consulting/kodama-ios-certs.git fastlane match appstore --app_identifier house.kodama.listener,house.kodama.donor --api_key_path <key.json>
   ```
   `<key.json>` holds `key_id`, `issuer_id` and `key` (the `.p8` contents, inline; a path is not accepted). The passphrase is the `MATCH_PASSWORD` secret. Then Actions → Release iOS (TestFlight) → `app=both`, `force_match=false`.
   What happened on 15 Nov: the first two CI runs, with `force_match=true`, uploaded builds 26 and 27, but match could not push, so each made a certificate whose private key was lost with the runner (`L7NBJU4KLK`, `368TW8M6B7`). Those two filled the team's limit of two Apple Distribution certificates. `368TW8M6B7` was revoked, match was run locally (certificate and both profiles now on branch `chernov-consulting`), and CI released both apps read-only. CI then released both apps read-only as build 31, signed by `8YUFA2UTGH`, and `L7NBJU4KLK` was revoked too. `8YUFA2UTGH` is now the team's only distribution certificate.
9. **TestFlight**: add internal testers to both new apps. Install from TestFlight.
10. **On the phone**: an invite link `https://dev.listener.kodama.house/l/enroll/<code>` opens the app (not Safari), **Create passkey** works with Face ID, and a passkey made earlier in Safari signs in.
