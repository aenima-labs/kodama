import 'package:flutter/foundation.dart';

/// True for a *hosted* web build (`donor.kodama.house`,
/// `listener.kodama.house`), not `flutter run -d chrome` on loopback. Hosted
/// web must not use baked GCP tokens; QR pairing is the login.
bool get isWebHosted {
  if (!kIsWeb) return false;
  final host = Uri.base.host;
  return host != 'localhost' && host != '127.0.0.1' && host != '::1';
}

/// Forces the hosted-web login even on loopback, so `flutter run -d chrome`
/// can exercise QR pairing against a local API:
/// `--dart-define=KODAMA_WEB_LOGIN=true`.
const kForceWebLogin = bool.fromEnvironment('KODAMA_WEB_LOGIN');

/// Whether this process must sign in with a QR instead of a baked token.
bool get requiresWebLogin => isWebHosted || kForceWebLogin;
