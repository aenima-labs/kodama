import 'dart:typed_data';

import 'package:flutter/foundation.dart' show debugPrint;

import '../../config/kodama_config.dart';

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

/// Build API/LiveKit URLs for a host. KodamaConfig.current.useTls is baked in at
/// build time by config_gen: false for LAN IPs and localhost (plain http/ws),
/// true for domain names like api.kodama.house (https/wss).
BackendEndpoints buildEndpoints({
  required String host,
  required int apiPort,
  required int livekitPort,
}) {
  if (KodamaConfig.current.useTls) {
    return BackendEndpoints(apiUrl: 'https://$host', livekitUrl: 'wss://$host');
  }
  return BackendEndpoints(
    apiUrl: 'http://$host:$apiPort',
    livekitUrl: 'ws://$host:$livekitPort',
  );
}

/// Collapse a Bonjour hostname so macOS's `foo.local` is not used as
/// `foo.local.local` (grandcat/zeroconf appends `.local.` even when the
/// hostname already carries that suffix).
String normalizeDiscoveredHost(String host) {
  var h = host;
  if (h.endsWith('.')) {
    h = h.substring(0, h.length - 1);
  }
  const suffix = '.local';
  while (h.toLowerCase().endsWith('$suffix$suffix')) {
    h = h.substring(0, h.length - suffix.length);
  }
  return h;
}

/// True for a Bonjour/mDNS name. Dart's [Uri] lowercases hosts (RFC 3986),
/// and Apple's resolver then fails to find `Foo.local` as `foo.local`.
bool isBonjourHost(String host) {
  final h = host.toLowerCase();
  return h.endsWith('.local') || h.endsWith('.local.');
}

bool looksLikeIPv4(String host) {
  final parts = host.split('.');
  if (parts.length != 4) return false;
  for (final part in parts) {
    final n = int.tryParse(part);
    if (n == null || n < 0 || n > 255) return false;
  }
  return true;
}

List<int>? _ipv4Octets(String host) {
  if (!looksLikeIPv4(host)) return null;
  return [for (final part in host.split('.')) int.parse(part)];
}

/// RFC 1918 LAN addresses. Tailscale's CGNAT range (100.64/10) is not a
/// broadcast domain — a /24 sweep there never finds a Kodama backend on Wi-Fi.
bool isRfc1918IPv4(String host) {
  final p = _ipv4Octets(host);
  if (p == null) return false;
  final a = p[0], b = p[1];
  if (a == 10) return true;
  if (a == 192 && b == 168) return true;
  if (a == 172 && b >= 16 && b <= 31) return true;
  return false;
}

bool isLinkLocalIPv4(String host) {
  final p = _ipv4Octets(host);
  return p != null && p[0] == 169 && p[1] == 254;
}

/// Unique RFC 1918 /24 prefixes from [ipv4s], Wi-Fi (`192.168/16`) first.
/// VPN/CGNAT and link-local addresses are omitted.
List<String> lanSubnetPrefixes(Iterable<String> ipv4s) {
  final prefixes = <String>{};
  for (final ip in ipv4s) {
    if (!isRfc1918IPv4(ip)) continue;
    final p = _ipv4Octets(ip)!;
    prefixes.add('${p[0]}.${p[1]}.${p[2]}');
  }
  final list = prefixes.toList();
  int rank(String prefix) {
    if (prefix.startsWith('192.168.')) return 0;
    if (prefix.startsWith('10.')) return 1;
    return 2;
  }

  list.sort((a, b) => rank(a).compareTo(rank(b)));
  return list;
}

/// Prefer a numeric IPv4 from mDNS, then [host]. IPv6 is ignored because
/// `buildEndpoints` does not bracket IPv6 literals, and Kodama LAN is IPv4.
/// RFC 1918 wins over Tailscale/CGNAT and link-local so a phone with a VPN
/// still connects to the backend on Wi-Fi.
String? pickConnectableHost({
  Iterable<String> addresses = const [],
  String? host,
}) {
  final ipv4 = [
    for (final address in addresses)
      if (looksLikeIPv4(address)) address,
  ];
  for (final address in ipv4) {
    if (isRfc1918IPv4(address)) return address;
  }
  for (final address in ipv4) {
    if (!isLinkLocalIPv4(address)) return address;
  }
  if (host != null && host.isNotEmpty) return normalizeDiscoveredHost(host);
  return null;
}

/// Host of an `http(s)://…` URL, preserving the original case.
/// [Uri.host] lowercases, which is exactly what breaks Apple mDNS lookups.
String? hostPreservingCase(String url) {
  final match = RegExp(r'^https?://(\[[^\]]+\]|[^[/]+)').firstMatch(url);
  if (match == null) return null;
  var hostPort = match.group(1)!;
  if (hostPort.startsWith('[')) {
    final end = hostPort.indexOf(']');
    if (end > 1) return hostPort.substring(1, end);
    return null;
  }
  return hostPort.split(':').first;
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
