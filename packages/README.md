# Shared Flutter packages

Used by the [listener](../apps/listener/README.md) and [donor](../apps/donor/README.md) apps.

| Package | What it does |
|---|---|
| [`kodama_core`](kodama_core/) | Sessions, sign-in, voice, NFC and the screens both apps share |
| [`kodama_passkeys`](kodama_passkeys/) | Passkeys on iOS and macOS |
| [`kodama_permissions`](kodama_permissions/) | Asking for the microphone |
| [`aenima_brand`](aenima_brand/) | Colours, type and components |

Test a package from its own folder:

```bash
flutter pub get && flutter analyze && flutter test
```
