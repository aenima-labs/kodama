# Kodama donor app

The Flutter app for the person who tells their story. Kodama interviews them by voice, and they can read the memory it builds, add photos and answer the onboarding questions. It runs on iOS and the web.

| Folder | What is there |
|---|---|
| `lib/screen/` | The interview, transcript and model settings |
| `lib/screen/memorome/` | Browse and read memory pages, and add photos and video |
| `lib/screen/onboarding/` | Questionnaires and progress |
| `lib/service/` | Calls to the backend, and how memory pages and links are read |

Sessions, sign-in and shared widgets are in [`packages/kodama_core`](../../packages/README.md).

## Test

You need Flutter 3.44.9 and `uv`. From the repository root, generate the app's configuration first; the file is not in git:

```bash
uv run inv donor.config-gen
cd apps/donor && flutter pub get && flutter analyze && flutter test
```

## Run

With the [laptop stack](../../docs/23-operations.md#laptop-stack) running:

```bash
uv run inv donor.run    # finds the stack from a phone on the same Wi-Fi
```
