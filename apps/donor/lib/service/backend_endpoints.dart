import 'dart:typed_data';

import 'package:flutter/foundation.dart' show debugPrint;

import '../generated/config.dart';

/// Sink for human-readable discovery progress. Callers (e.g. the donor screen)
/// can pass their own to surface discovery steps in the in-app activity log;
/// everything is also mirrored to debugPrint for `flutter run` consoles.
typedef LogSink = void Function(String message);

void defaultDiscoveryLog(String message) => debugPrint('[discovery] $message');

/// The resolved API and LiveKit endpoints for a Kodama backend.
class BackendEndpoints {
  final String apiUrl;
  final String livekitUrl;

  const BackendEndpoints({required this.apiUrl, required this.livekitUrl});

  @override
  String toString() => 'BackendEndpoints(api=$apiUrl, livekit=$livekitUrl)';
}

/// Build API/LiveKit URLs for a host. KodamaConfig.useTls is baked in at
/// build time by config_gen: false for LAN IPs and localhost (plain http/ws),
/// true for domain names like api.kodama.house (https/wss).
BackendEndpoints buildEndpoints({
  required String host,
  required int apiPort,
  required int livekitPort,
}) {
  if (KodamaConfig.useTls) {
    return BackendEndpoints(
      apiUrl: 'https://$host',
      livekitUrl: 'wss://$host',
    );
  }
  return BackendEndpoints(
    apiUrl: 'http://$host:$apiPort',
    livekitUrl: 'ws://$host:$livekitPort',
  );
}

int? parseTxtInt(Map<String, Uint8List?>? txt, String key) {
  final v = parseTxtString(txt, key);
  if (v == null) return null;
  return int.tryParse(v);
}

String? parseTxtString(Map<String, Uint8List?>? txt, String key) {
  if (txt == null) return null;
  final bytes = txt[key];
  if (bytes == null || bytes.isEmpty) return null;
  return String.fromCharCodes(bytes);
}
