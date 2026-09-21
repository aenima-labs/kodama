import 'package:flutter/foundation.dart';

/// True when this is a *hosted* donor web build (donor.kodama.house), not
/// `flutter run -d chrome` on loopback. Hosted web must not use baked GCP
/// tokens; QR pairing is the login.
bool get isWebHosted {
  if (!kIsWeb) return false;
  final host = Uri.base.host;
  return host != 'localhost' && host != '127.0.0.1' && host != '::1';
}

const kHandoffCustomScheme = 'kodama-donor';
const kDonorWebHost = 'donor.kodama.house';
const kDonorWebDevHost = 'dev.donor.kodama.house';

/// Universal-link / custom-scheme origin used when encoding a QR.
String get handoffLinkOrigin {
  if (kIsWeb && isWebHosted) {
    return '${Uri.base.scheme}://${Uri.base.host}';
  }
  if (kIsWeb) {
    return '$kHandoffCustomScheme://handoff';
  }
  return 'https://$kDonorWebHost';
}

/// Parse a pairing code out of a scanned or incoming URI.
///
/// Accepts:
///   https://donor.kodama.house/l/handoff/CODE
///   kodama-donor://handoff/CODE
///   kodama-donor://handoff?code=CODE
String? parseHandoffCode(Uri uri) {
  final segs = uri.pathSegments.where((s) => s.isNotEmpty).toList();
  if (uri.scheme == kHandoffCustomScheme) {
    final q = uri.queryParameters['code'];
    if (q != null && q.isNotEmpty) return q.toUpperCase();
    if (segs.isEmpty) {
      // kodama-donor://handoff/CODE — host is "handoff", first segment is code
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
  if (segs.length >= 2 &&
      segs[0] == 'l' &&
      segs[1] == 'handoff' &&
      segs.length >= 3) {
    return segs[2].toUpperCase();
  }
  final q = uri.queryParameters['code'];
  if (q != null && q.isNotEmpty) return q.toUpperCase();
  return null;
}

String handoffQrPayload(String code) {
  final upper = code.toUpperCase();
  if (kIsWeb && !isWebHosted) {
    return '$kHandoffCustomScheme://handoff/$upper';
  }
  final origin = (kIsWeb && isWebHosted)
      ? '${Uri.base.scheme}://${Uri.base.host}'
      : 'https://$kDonorWebHost';
  return '$origin/l/handoff/$upper';
}
