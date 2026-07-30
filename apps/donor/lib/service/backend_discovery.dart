import 'dart:async';
import 'dart:io' show InternetAddressType, NetworkInterface;
import 'dart:typed_data';

import 'package:flutter/foundation.dart' show debugPrint, visibleForTesting;
import 'package:http/http.dart' as http;
import 'package:nsd/nsd.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../generated/config.dart';

/// Sink for human-readable discovery progress. Callers (e.g. the donor screen)
/// can pass their own to surface discovery steps in the in-app activity log;
/// everything is also mirrored to debugPrint for `flutter run` consoles.
typedef LogSink = void Function(String message);

void _defaultLog(String message) => debugPrint('[discovery] $message');

const _cacheKey = 'kodama_discovered_host';
const _serviceType = '_kodama._tcp';
const _discoveryTimeout = Duration(seconds: 10);
const _healthTimeout = Duration(milliseconds: 800);
const _quickProbeTimeout = Duration(seconds: 2);

// Fallback subnet sweep — see [_sweepSubnet]. Runs only after mDNS finds
// nothing, so a slow local network cannot make the app hang for much longer
// than the sweep's own worst case (~8 batches x _subnetSweepTimeout).
const _subnetSweepConcurrency = 32;
const _subnetSweepTimeout = Duration(milliseconds: 400);

/// The resolved API and LiveKit endpoints for a Kodama backend.
class BackendEndpoints {
  final String apiUrl;
  final String livekitUrl;

  const BackendEndpoints({required this.apiUrl, required this.livekitUrl});

  @override
  String toString() => 'BackendEndpoints(api=$apiUrl, livekit=$livekitUrl)';
}

/// Discover the Kodama backend on the local network.
///
/// Resolution order:
///   1. [manualHost] if provided — skips mDNS and cache.
///   2. Cached host from SharedPreferences if it still responds to /health.
///   3. Bonjour/mDNS browse for [_serviceType] (_kodama._tcp).
///
/// Returns null if all approaches fail; the caller should surface a manual
/// host entry field in that case.
Future<BackendEndpoints?> discoverBackend({
  String? manualHost,
  LogSink? onLog,
}) async {
  final log = onLog ?? _defaultLog;

  if (manualHost != null && manualHost.isNotEmpty) {
    log('Using manual host override: $manualHost');
    final endpoints = _buildEndpoints(
      host: manualHost,
      apiPort: KodamaConfig.apiPort,
      livekitPort: KodamaConfig.livekitPort,
    );
    await _saveHost(manualHost);
    return endpoints;
  }

  final cached = await _loadHost();
  if (cached != null) {
    log('Found cached host $cached — checking if still reachable…');
    final endpoints = _buildEndpoints(
      host: cached,
      apiPort: KodamaConfig.apiPort,
      livekitPort: KodamaConfig.livekitPort,
    );
    if (await _isReachable(endpoints.apiUrl)) {
      log('Cached host $cached is reachable.');
      return endpoints;
    }
    log('Cached host $cached not reachable — falling back to mDNS.');
  } else {
    log('No cached host — starting mDNS discovery.');
  }

  final viaMdns = await _discoverViaMdns(log);
  if (viaMdns != null) return viaMdns;

  // mDNS/Bonjour requires the backend to be running a beacon on the host
  // (see `discoveryd` — Docker containers can't multicast onto the LAN) and
  // requires the OS's local-network permission to be granted. Both are easy
  // to get wrong, and the failure is otherwise silent to the donor. A direct
  // /health sweep of the phone's own /24 subnet catches a running backend
  // even when neither of those held up.
  return _sweepSubnet(log);
}

/// Lightweight pre-flight check for whether a Kodama backend appears to be
/// advertising on the local network right now.
///
/// Unlike [discoverBackend], this does not resolve a host, verify `/health`,
/// or touch the host cache — it just asks "is anything advertising
/// `_kodama._tcp` (with the expected `service` TXT record) within
/// [timeout]?". This is meant to be cheap enough to run every time a backend
/// picker is shown, e.g. to decide whether "Local network" should be
/// offered as selectable alongside fixed (hosted) backends.
Future<bool> isLocalBackendAdvertising({Duration timeout = _quickProbeTimeout}) async {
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

      // Reject services that have a mismatched service identifier in TXT,
      // mirroring the check in _discoverViaMdns.
      final txtServiceName = _txtString(service.txt, 'service');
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

BackendEndpoints _buildEndpoints({
  required String host,
  required int apiPort,
  required int livekitPort,
}) {
  // KodamaConfig.useTls is baked in at build time by config_gen:
  //   false for LAN IPs and localhost (plain http/ws)
  //   true  for domain names like api.kodama.house (https/wss)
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
    // autoResolve: true (the default) populates host/port/addresses in the
    // discovered Service without a separate resolve() call.
    discovery = await startDiscovery(_serviceType, autoResolve: true);

    discovery.addServiceListener((service, status) async {
      if (completer.isCompleted) return;
      if (status != ServiceStatus.found) return;

      final host = _extractHost(service);
      if (host == null) {
        log('Found a service but could not extract a host address.');
        return;
      }
      log('Discovered service at $host — verifying…');

      // Reject services that have a mismatched service identifier in TXT.
      final txtServiceName = _txtString(service.txt, 'service');
      if (txtServiceName != null && txtServiceName != 'kodama-api') {
        log('Ignoring $host: unexpected service id "$txtServiceName".');
        return;
      }

      final apiPort = _txtInt(service.txt, 'api_port') ?? KodamaConfig.apiPort;
      final livekitPort =
          _txtInt(service.txt, 'livekit_port') ?? KodamaConfig.livekitPort;

      final endpoints = _buildEndpoints(
        host: host,
        apiPort: apiPort,
        livekitPort: livekitPort,
      );

      if (await _isReachable(endpoints.apiUrl)) {
        log('Backend confirmed reachable at $host.');
        await _saveHost(host);
        if (!completer.isCompleted) completer.complete(endpoints);
      } else {
        log('$host did not respond to /health — skipping.');
      }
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

/// Extract a usable host string from a resolved [Service].
/// Prefers the raw IP address (from addresses list) over the .local hostname
/// to avoid mDNS hostname resolution issues on some Android versions.
String? _extractHost(Service service) {
  final addresses = service.addresses;
  if (addresses != null && addresses.isNotEmpty) {
    return addresses.first.address;
  }
  final host = service.host;
  if (host != null && host.isNotEmpty) {
    // Strip trailing dot from fully-qualified domain name.
    return host.endsWith('.') ? host.substring(0, host.length - 1) : host;
  }
  return null;
}

Future<bool> _isReachable(String apiUrl, {Duration timeout = _healthTimeout}) async {
  try {
    // NOTE: /health, not /healthz — Cloud Run's Google Front End reserves
    // and intercepts paths ending in "z" for cloud-hosted backends.
    final uri = Uri.parse('$apiUrl/health');
    final response = await http.get(uri).timeout(timeout);
    return response.statusCode == 200;
  } catch (_) {
    return false;
  }
}

/// Fallback for when mDNS finds nothing: sweeps the phone's own /24 subnet
/// for a Kodama backend by hitting `/health` directly, in small concurrent
/// batches so a whole 254-address subnet takes a few seconds rather than
/// minutes. This is what makes discovery work even when the backend has no
/// mDNS beacon running (e.g. it's only reachable inside Docker) or the
/// beacon can't reach this device (blocked multicast, missing local-network
/// permission, different VLAN).
Future<BackendEndpoints?> _sweepSubnet(LogSink log) async {
  final prefix = await _localSubnetPrefix();
  if (prefix == null) {
    log('Could not determine the local subnet — skipping the /health sweep.');
    return null;
  }
  log('mDNS found nothing — sweeping $prefix.0/24 for a Kodama backend…');

  for (var start = 1; start <= 254; start += _subnetSweepConcurrency) {
    final end = (start + _subnetSweepConcurrency - 1).clamp(1, 254);
    final candidates = [for (var i = start; i <= end; i++) '$prefix.$i'];

    final results = await Future.wait(candidates.map((host) async {
      final endpoints = _buildEndpoints(
        host: host,
        apiPort: KodamaConfig.apiPort,
        livekitPort: KodamaConfig.livekitPort,
      );
      final reachable =
          await _isReachable(endpoints.apiUrl, timeout: _subnetSweepTimeout);
      return reachable ? endpoints : null;
    }));

    BackendEndpoints? found;
    for (final result in results) {
      if (result != null) {
        found = result;
        break;
      }
    }
    if (found != null) {
      log('Found a backend at ${found.apiUrl} via subnet sweep.');
      await _saveHost(Uri.parse(found.apiUrl).host);
      return found;
    }
  }

  log('Subnet sweep found nothing.');
  return null;
}

/// The first three octets of this device's own IPv4 LAN address (e.g.
/// "192.168.1" from "192.168.1.42"), or null if none could be determined.
Future<String?> _localSubnetPrefix() async {
  try {
    final interfaces = await NetworkInterface.list(
      includeLoopback: false,
      type: InternetAddressType.IPv4,
    );
    for (final iface in interfaces) {
      for (final addr in iface.addresses) {
        if (addr.isLoopback) continue;
        final parts = addr.address.split('.');
        if (parts.length == 4) {
          return '${parts[0]}.${parts[1]}.${parts[2]}';
        }
      }
    }
  } catch (_) {
    // NetworkInterface.list can throw depending on platform/permissions —
    // treat it the same as "couldn't determine a subnet".
  }
  return null;
}

// ---------------------------------------------------------------------------
// SharedPreferences helpers
// ---------------------------------------------------------------------------

Future<String?> _loadHost() async {
  final prefs = await SharedPreferences.getInstance();
  return prefs.getString(_cacheKey);
}

Future<void> _saveHost(String host) async {
  final prefs = await SharedPreferences.getInstance();
  await prefs.setString(_cacheKey, host);
}

// ---------------------------------------------------------------------------
// TXT record helpers
// ---------------------------------------------------------------------------

@visibleForTesting
int? parseTxtInt(Map<String, Uint8List?>? txt, String key) {
  final v = parseTxtString(txt, key);
  if (v == null) return null;
  return int.tryParse(v);
}

@visibleForTesting
String? parseTxtString(Map<String, Uint8List?>? txt, String key) {
  if (txt == null) return null;
  final bytes = txt[key];
  if (bytes == null || bytes.isEmpty) return null;
  return String.fromCharCodes(bytes);
}

int? _txtInt(Map<String, Uint8List?>? txt, String key) => parseTxtInt(txt, key);
String? _txtString(Map<String, Uint8List?>? txt, String key) => parseTxtString(txt, key);
