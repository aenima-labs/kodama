import 'package:flutter/foundation.dart';

import '../../config/kodama_config.dart';
import '../backend/web_runtime.dart';

/// Pairing code from a scanned or incoming URI.
///
/// Accepts either app's link, since the phone that scans may not be the
/// app that showed the code:
///   https://donor.kodama.house/l/handoff/CODE
///   https://listener.kodama.house/l/handoff/CODE
///   kodama-donor://handoff/CODE
///   kodama-listener://handoff?code=CODE
String? parseHandoffCode(Uri uri) {
  final segs = uri.pathSegments.where((s) => s.isNotEmpty).toList();
  if (_isHandoffScheme(uri.scheme)) {
    final q = uri.queryParameters['code'];
    if (q != null && q.isNotEmpty) return q.toUpperCase();
    if (segs.isEmpty) {
      // kodama-donor://handoff/CODE — host is "handoff", first segment is code.
      if (uri.host.isNotEmpty && uri.host.toLowerCase() != 'handoff') {
        return uri.host.toUpperCase();
      }
      if (uri.host.toLowerCase() == 'handoff' && segs.isNotEmpty) {
        return segs.first.toUpperCase();
      }
      return null;
    }
    if (segs.first.toLowerCase() == 'handoff' && segs.length >= 2) {
      return segs[1].toUpperCase();
    }
    return segs.last.toUpperCase();
  }
  if (segs.length >= 3 && segs[0] == 'l' && segs[1] == 'handoff') {
    return segs[2].toUpperCase();
  }
  final q = uri.queryParameters['code'];
  if (q != null && q.isNotEmpty) return q.toUpperCase();
  return null;
}

bool _isHandoffScheme(String scheme) =>
    scheme == KodamaRole.donor.linkScheme ||
    scheme == KodamaRole.listener.linkScheme;

/// What a login QR encodes. A hosted page points at itself; a loopback page
/// uses the app's custom scheme, which the phone opens directly.
String handoffQrPayload(String code) {
  final role = KodamaConfig.current.role;
  final upper = code.toUpperCase();
  if (kIsWeb && isWebHosted) {
    return '${Uri.base.scheme}://${Uri.base.host}/l/handoff/$upper';
  }
  if (kIsWeb) {
    return '${role.linkScheme}://handoff/$upper';
  }
  return 'https://${role.webHost}/l/handoff/$upper';
}
