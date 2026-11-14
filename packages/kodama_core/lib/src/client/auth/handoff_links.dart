import 'package:flutter/foundation.dart';

import '../../config/kodama_config.dart';
import '../backend/web_runtime.dart';

/// Invite code from a passkey enrollment link, or null.
///
/// The platform mints `https://<app host>/l/enroll/CODE`. The iOS apps claim
/// `/l/*` on their hosts (apple-app-site-association), so on an iPhone with
/// the app installed the invite opens in the app; elsewhere it opens in the
/// browser. Links minted before that carry the code in the query and open
/// in the browser:
///   https://listener.kodama.house/l/enroll/CODE
///   https://listener.kodama.house/?enroll=CODE
///   kodama-listener://enroll/CODE
///   kodama-donor://enroll?code=CODE
/// The code is returned as written: invite codes are lowercase hex.
String? parseEnrollCode(Uri uri) {
  String? code(String? raw) {
    final c = raw?.trim();
    return c == null || c.isEmpty ? null : c;
  }

  final segs = uri.pathSegments.where((s) => s.isNotEmpty).toList();
  if (_isHandoffScheme(uri.scheme)) {
    if (uri.host.toLowerCase() != 'enroll') return null;
    return code(segs.isNotEmpty ? segs.first : uri.queryParameters['code']);
  }
  if (segs.length == 3 && segs[0] == 'l' && segs[1] == 'enroll') {
    return code(segs[2]);
  }
  return code(uri.queryParameters['enroll']);
}

/// The app route that creates the passkey for invite [code].
String enrollLocation(String code) =>
    Uri(path: '/enroll', queryParameters: {'code': code}).toString();

/// Pairing code from a scanned or incoming URI.
///
/// Accepts either app's link, since the phone that scans may not be the
/// app that showed the code:
///   https://donor.kodama.house/l/handoff/CODE
///   https://listener.kodama.house/l/handoff/CODE
///   kodama-donor://handoff/CODE
///   kodama-listener://handoff?code=CODE
/// An enrollment link is never a pairing code.
String? parseHandoffCode(Uri uri) {
  if (parseEnrollCode(uri) != null) return null;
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
