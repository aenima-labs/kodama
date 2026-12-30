# Kodama listener app

The Flutter app for the person who asks. A daughter or a successor holds to speak, and hears an answer drawn from what the donor said, with its sources. It runs on iOS, macOS and the web.

| Folder | What is there |
|---|---|
| `lib/screen/` | The session screen and the debug drawer |
| `lib/service/` | The lock (`listener_gate.dart`), speech held while the app is busy, and the live session |
| `lib/ui/` | Photo prints, cues and the first-visit tour |

Sessions, sign-in and shared widgets are in [`packages/kodama_core`](../../packages/README.md).

## Test

You need Flutter 3.44.9 and `uv`. From the repository root, generate the app's configuration first; the file is not in git:

```bash
uv run inv listener.config-gen
cd apps/listener && flutter pub get && flutter analyze && flutter test
```

## Run

With the [laptop stack](../../docs/23-operations.md#laptop-stack) running:

```bash
uv run inv listener.run --device=macos
```
