import 'dart:io' show Platform;

import 'package:kodama_passkeys/kodama_passkeys.dart';

/// iOS and macOS sign in through AuthenticationServices. The apps carry
/// `webcredentials:kodama.house`, and kodama.house lists them in its
/// apple-app-site-association. Android still uses the presence chooser.
bool get passkeysSupported => Platform.isIOS || Platform.isMacOS;

Future<Map<String, dynamic>> createPasskey(Map<String, dynamic> options) =>
    KodamaPasskeys.create(options);

Future<Map<String, dynamic>> getPasskey(Map<String, dynamic> options) =>
    KodamaPasskeys.get(options);
