import '../../config/kodama_config.dart';
import 'backend_endpoints.dart';

const _quickProbeTimeout = Duration(seconds: 2);

/// Web has no mDNS (`nsd`) and no `dart:io` subnet sweep. A [manualHost]
/// still resolves so tests and a rare custom-host override keep working;
/// otherwise discovery returns null and the caller should pick a fixed
/// backend (GCP or a custom URL, including localhost).
Future<BackendEndpoints?> discoverBackend({
  String? manualHost,
  LogSink? onLog,
}) async {
  final log = onLog ?? defaultDiscoveryLog;
  if (manualHost != null && manualHost.isNotEmpty) {
    log('Using manual host override: $manualHost');
    return buildEndpoints(
      host: manualHost,
      apiPort: KodamaConfig.current.apiPort,
      livekitPort: KodamaConfig.current.livekitPort,
    );
  }
  log('Local-network discovery is not available in the browser.');
  return null;
}

Future<BackendEndpoints?> ensureConnectableEndpoints(
  BackendEndpoints endpoints, {
  LogSink? onLog,
}) async => endpoints;

Future<bool> isLocalBackendAdvertising({
  Duration timeout = _quickProbeTimeout,
}) async {
  return false;
}
