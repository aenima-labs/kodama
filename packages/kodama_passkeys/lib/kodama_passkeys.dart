import 'dart:convert';

import 'package:flutter/services.dart';

/// Passkeys on iOS and macOS. Options go in and credentials come back as
/// WebAuthn JSON (base64url fields), the same shapes the web app hands to
/// `navigator.credentials` and go-webauthn reads.
///
/// The app must carry the `webcredentials:<rpId>` associated domain, and
/// `https://<rpId>/.well-known/apple-app-site-association` must list it.
class KodamaPasskeys {
  KodamaPasskeys._();

  static const channel = MethodChannel('app.kodama/passkeys');

  /// Creates a passkey from `PublicKeyCredentialCreationOptions` JSON.
  static Future<Map<String, dynamic>> create(Map<String, dynamic> options) =>
      _call('create', options);

  /// Signs in from `PublicKeyCredentialRequestOptions` JSON.
  static Future<Map<String, dynamic>> get(Map<String, dynamic> options) =>
      _call('get', options);

  static Future<Map<String, dynamic>> _call(
    String method,
    Map<String, dynamic> options,
  ) async {
    try {
      final reply = await channel.invokeMethod<String>(
        method,
        jsonEncode(options),
      );
      if (reply == null) throw PasskeyCancelled();
      return (jsonDecode(reply) as Map).cast<String, dynamic>();
    } on PlatformException catch (e) {
      if (e.code == 'cancelled') throw PasskeyCancelled();
      throw StateError(e.message ?? e.code);
    }
  }
}

/// The person closed the passkey sheet without choosing one.
class PasskeyCancelled implements Exception {
  @override
  String toString() => 'No passkey was chosen.';
}
