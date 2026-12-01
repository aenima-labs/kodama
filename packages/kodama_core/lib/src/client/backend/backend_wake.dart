import 'dart:async';

import 'package:http/http.dart' as http;

import 'backend_profile.dart';

/// Starts a hosted backend without waiting for it.
///
/// Hosted kodama-api scales to zero when idle, and the first request after
/// that waits for an instance to start. Asking for /health as the app opens
/// lets that start overlap the lock screen, so the unlock that follows does
/// not wait for it. Local and unknown backends are left alone.
void wakeBackend(BackendProfile? profile) {
  if (profile == null ||
      profile.kind != BackendKind.fixed ||
      !profile.baseUrl.startsWith('https://')) {
    return;
  }
  unawaited(
    http
        .get(Uri.parse('${profile.baseUrl}/health'))
        .timeout(const Duration(minutes: 1))
        .then((_) {}, onError: (_) {}),
  );
}
