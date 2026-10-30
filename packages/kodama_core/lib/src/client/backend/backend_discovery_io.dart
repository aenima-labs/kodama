import 'dart:async';
import 'dart:io' show InternetAddress, InternetAddressType, NetworkInterface;

import 'package:http/http.dart' as http;
import 'package:nsd/nsd.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../config/kodama_config.dart';
import 'backend_endpoints.dart';

const _cacheKey = 'kodama_discovered_host';
const _serviceType = '_kodama._tcp';
const _discoveryTimeout = Duration(seconds: 10);
const _healthTimeout = Duration(milliseconds: 800);
const _quickProbeTimeout = Duration(seconds: 2);

const _subnetSweepConcurrency = 32;
const _subnetSweepTimeout = Duration(milliseconds: 400);
const _mdnsLookupTimeout = Duration(seconds: 2);

/// Discover the Kodama backend on the local network.
///
/// Resolution order:
///   1. [manualHost] if provided — skips mDNS and cache.
///   2. Cached host from SharedPreferences if it still responds to /health.
///   3. Bonjour/mDNS browse for [_serviceType] (_kodama._tcp).
///   4. Loopback /health (same-machine `flutter run -d macos` without --host).
///   5. RFC1918 /24 subnet sweep (skips Tailscale CGNAT and link-local).
///
/// Returns null if all approaches fail; the caller should surface a manual
/// host entry field in that case.
Future<BackendEndpoints?> discoverBackend({
  String? manualHost,
  LogSink? onLog,
}) async {
  final log = onLog ?? defaultDiscoveryLog;

  if (manualHost != null && manualHost.isNotEmpty) {
    log('Using manual host override: $manualHost');
    final endpoints = await _endpointsForHost(manualHost, log, probe: false);
    if (endpoints != null) {
      await _saveHost(Uri.parse(endpoints.apiUrl).host);
      return endpoints;
    }
    log('Manual host $manualHost could not be used.');
    return null;
  }

  final cached = await _loadHost();
  if (cached != null) {
    log('Found cached host $cached — checking if still reachable…');
    final endpoints = await _endpointsForHost(cached, log);
    if (endpoints != null) {
      log('Cached host ${Uri.parse(endpoints.apiUrl).host} is reachable.');
      return endpoints;
    }
    log('Cached host $cached not reachable — falling back to mDNS.');
  } else {
    log('No cached host — starting mDNS discovery.');
  }

  final viaMdns = await _discoverViaMdns(log);
  if (viaMdns != null) return viaMdns;

  final viaLoopback = await _probeLoopback(log);
  if (viaLoopback != null) return viaLoopback;

  return _sweepSubnet(log);
}

/// Lightweight pre-flight check for whether a Kodama backend appears to be
/// advertising on the local network right now.
Future<bool> isLocalBackendAdvertising({
  Duration timeout = _quickProbeTimeout,
}) async {
  final completer = Completer<bool>();
  Discovery? discovery;

  final timer = Timer(timeout, () {
    if (!completer.isCompleted) completer.complete(false);
  });

  try {
    discovery = await startDiscovery(_serviceType, autoResolve: true);
    discovery.addServiceListener((service, status) {
      if (completer.isCompleted) return;
      if (status != ServiceStatus.found) return;

      final txtServiceName = parseTxtString(service.txt, 'service');
      if (txtServiceName != null && txtServiceName != 'kodama-api') return;

      completer.complete(true);
    });
    return await completer.future;
  } catch (_) {
    if (!completer.isCompleted) completer.complete(false);
    return false;
  } finally {
    timer.cancel();
    if (discovery != null) {
      await stopDiscovery(discovery);
    }
  }
}

Future<BackendEndpoints?> _discoverViaMdns(LogSink log) async {
  final completer = Completer<BackendEndpoints?>();
  Discovery? discovery;

  final timer = Timer(_discoveryTimeout, () {
    if (!completer.isCompleted) {
      log('mDNS discovery timed out after ${_discoveryTimeout.inSeconds}s.');
      completer.complete(null);
    }
  });

  try {
    log('Browsing for "$_serviceType" services on the local network…');
    discovery = await startDiscovery(_serviceType, autoResolve: true);

    discovery.addServiceListener((service, status) async {
      if (completer.isCompleted) return;
      if (status != ServiceStatus.found) return;

      final rawHost = _extractHost(service);
      if (rawHost == null) {
        log('Found a service but could not extract a host address.');
        return;
      }
      log('Discovered service at $rawHost — verifying…');

      final txtServiceName = parseTxtString(service.txt, 'service');
      if (txtServiceName != null && txtServiceName != 'kodama-api') {
        log('Ignoring $rawHost: unexpected service id "$txtServiceName".');
        return;
      }

      final apiPort =
          parseTxtInt(service.txt, 'api_port') ?? KodamaConfig.current.apiPort;
      final livekitPort =
          parseTxtInt(service.txt, 'livekit_port') ?? KodamaConfig.current.livekitPort;

      var host = rawHost;
      if (isBonjourHost(host)) {
        final ip = await _connectableHost(host, log);
        if (ip == null) {
          log(
            'Could not turn $host into an IPv4 address — will sweep the subnet.',
          );
          if (!completer.isCompleted) completer.complete(null);
          return;
        }
        host = ip;
      }

      final endpoints = await _endpointsForHost(
        host,
        log,
        apiPort: apiPort,
        livekitPort: livekitPort,
      );
      if (endpoints == null) return;

      final connectable = Uri.parse(endpoints.apiUrl).host;
      log('Backend confirmed reachable at $connectable.');
      await _saveHost(connectable);
      if (!completer.isCompleted) completer.complete(endpoints);
    });

    return await completer.future;
  } catch (e) {
    log('mDNS discovery error: $e');
    if (!completer.isCompleted) completer.complete(null);
    return null;
  } finally {
    timer.cancel();
    if (discovery != null) {
      await stopDiscovery(discovery);
    }
  }
}

String? _extractHost(Service service) {
  return pickConnectableHost(
    addresses: [
      for (final address in service.addresses ?? const []) address.address,
    ],
    host: service.host,
  );
}

/// Rewrite a `.local` hostname to IPv4 before it is placed in an HTTP URL.
/// Dart's [Uri] lowercases hosts; Apple mDNS then fails the lookup.
Future<String?> _connectableHost(String host, LogSink log) async {
  final normalized = normalizeDiscoveredHost(host);
  if (!isBonjourHost(normalized)) return normalized;

  try {
    final results = await InternetAddress.lookup(
      normalized,
      type: InternetAddressType.IPv4,
    ).timeout(_mdnsLookupTimeout);
    for (final addr in results) {
      if (addr.isLoopback) continue;
      log('Resolved $normalized → ${addr.address}');
      return addr.address;
    }
    if (results.isNotEmpty) {
      log('Resolved $normalized → ${results.first.address}');
      return results.first.address;
    }
  } catch (e) {
    log('Could not resolve $normalized to an IPv4 address: $e');
  }
  return null;
}

Future<BackendEndpoints?> _endpointsForHost(
  String host,
  LogSink log, {
  int? apiPort,
  int? livekitPort,
  bool probe = true,
}) async {
  final connectable = await _connectableHost(host, log);
  if (connectable == null) {
    log(
      'Skipping $host — no IPv4 address (Dart would lowercase the .local name).',
    );
    return null;
  }
  final endpoints = buildEndpoints(
    host: connectable,
    apiPort: apiPort ?? KodamaConfig.current.apiPort,
    livekitPort: livekitPort ?? KodamaConfig.current.livekitPort,
  );
  if (probe && !await _isReachable(endpoints.apiUrl)) {
    log('$connectable did not respond to /health — skipping.');
    return null;
  }
  return endpoints;
}

Future<BackendEndpoints?> ensureConnectableEndpoints(
  BackendEndpoints endpoints, {
  LogSink? onLog,
}) async {
  final log = onLog ?? defaultDiscoveryLog;
  final host = hostPreservingCase(endpoints.apiUrl);
  if (host == null || !isBonjourHost(host)) return endpoints;
  log('Re-resolving Bonjour host $host before connecting…');
  return _endpointsForHost(host, log, probe: false);
}

Future<bool> _isReachable(
  String apiUrl, {
  Duration timeout = _healthTimeout,
}) async {
  try {
    final uri = Uri.parse('$apiUrl/health');
    final response = await http.get(uri).timeout(timeout);
    return response.statusCode == 200;
  } catch (_) {
    return false;
  }
}

Future<BackendEndpoints?> _probeLoopback(LogSink log) async {
  log('Checking 127.0.0.1:${KodamaConfig.current.apiPort}…');
  final endpoints = await _endpointsForHost('127.0.0.1', log);
  if (endpoints == null) return null;
  log('Backend is on loopback.');
  return endpoints;
}

Future<BackendEndpoints?> _sweepSubnet(LogSink log) async {
  final prefixes = await _localSubnetPrefixes();
  if (prefixes.isEmpty) {
    log('No RFC1918 LAN interface to sweep (VPN/link-local do not count).');
    return null;
  }

  for (final prefix in prefixes) {
    log('mDNS found nothing — sweeping $prefix.0/24 for a Kodama backend…');
    final found = await _sweepPrefix(prefix, log);
    if (found != null) return found;
  }

  log('Subnet sweep found nothing.');
  return null;
}

Future<BackendEndpoints?> _sweepPrefix(String prefix, LogSink log) async {
  for (var start = 1; start <= 254; start += _subnetSweepConcurrency) {
    final end = (start + _subnetSweepConcurrency - 1).clamp(1, 254);
    final candidates = [for (var i = start; i <= end; i++) '$prefix.$i'];

    final results = await Future.wait(
      candidates.map((host) async {
        final endpoints = buildEndpoints(
          host: host,
          apiPort: KodamaConfig.current.apiPort,
          livekitPort: KodamaConfig.current.livekitPort,
        );
        final reachable = await _isReachable(
          endpoints.apiUrl,
          timeout: _subnetSweepTimeout,
        );
        return reachable ? endpoints : null;
      }),
    );

    for (final result in results) {
      if (result != null) {
        log('Found a backend at ${result.apiUrl} via subnet sweep.');
        await _saveHost(Uri.parse(result.apiUrl).host);
        return result;
      }
    }
  }
  return null;
}

Future<List<String>> _localSubnetPrefixes() async {
  try {
    final interfaces = await NetworkInterface.list(
      includeLoopback: false,
      type: InternetAddressType.IPv4,
    );
    return lanSubnetPrefixes([
      for (final iface in interfaces)
        for (final addr in iface.addresses)
          if (!addr.isLoopback) addr.address,
    ]);
  } catch (_) {
    return const [];
  }
}

Future<String?> _loadHost() async {
  final prefs = await SharedPreferences.getInstance();
  final raw = prefs.getString(_cacheKey);
  if (raw == null || raw.isEmpty) return null;
  return normalizeDiscoveredHost(raw);
}

Future<void> _saveHost(String host) async {
  final normalized = normalizeDiscoveredHost(host);
  // Never persist a Bonjour name — Dart will lowercase it on the next
  // request and Apple mDNS will fail the lookup.
  if (isBonjourHost(normalized)) return;
  final prefs = await SharedPreferences.getInstance();
  await prefs.setString(_cacheKey, normalized);
}
