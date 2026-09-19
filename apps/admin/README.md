# Kodama platform desk (`apps/admin`)

Operator app for the Kodama platform: presence catalog, status and notes, donor/listener invite codes (QR), NFC pad binding, and gears eval runs with a per-presence run log and two-run comparison.

This is **not** a family product. Donor and listener apps never ship this surface. Vocabulary: `docs/13-glossary.md` "Apps and services".

## Where it runs

| Build | Auth | Use |
|-------|------|-----|
| Flutter web served by `kodama-platform` (`platform.kodama.house`) | Google sign-in (`@kodama.house`, `@aenimalabs.com`) | The desk |
| `flutter run -d macos` / `-d chrome` against a local platform | `auth.admin_token` bearer | Local development |
| iOS | `auth.admin_token` bearer | Writing NTAG215 pads (`https://kodama.house/t/{public_id}`) |

```bash
uv run inv dev.up                        # postgres + kodama + platform (Compose)
uv run inv admin.run --device=chrome     # desk against http://localhost:8090
uv run inv admin.run --device=macos
uv run inv admin.build-web               # hosted build (same-origin, cookie auth)
uv run inv admin.config-gen              # regenerate lib/generated/config.dart
```

The generated `lib/generated/config.dart` is gitignored. Hosted images copy `apps/admin/build/web` after `admin.build-web`. Local compose copies a stub so the platform API starts without a Flutter web build.

## Backend

`cmd/platform` (`internal/app/platform`): `/v1/admin/*` catalog API, `/v1/admin/eval-runs/*`, `/auth/google*`, `/v1/me`, public `/v1/invites/{code}/consume` and `/v1/nfc/resolve`, and job callbacks `/v1/eval-runs/{id}/{started,results,error}`. Catalog: Postgres (`internal/data/catalog`).
