import 'dart:async';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:http/http.dart' as http;

import '../service/backend_discovery.dart';
import '../service/backend_profile_service.dart';
import '../service/presence_service.dart';
import '../service/session_token_store.dart';
import 'profile_selector_screen.dart';

const _healthCheckTimeout = Duration(seconds: 3);
const _localProbeTimeout = Duration(seconds: 2);

/// Result of the combined backend + profile pre-flight flow.
class BackendSelection {
  final BackendProfile backend;
  final PresenceProfile profile;

  const BackendSelection({required this.backend, required this.profile});
}

/// Pre-flight screen: pick which backend to talk to (local network, a hosted
/// GCP URL, or a custom one), then select or create a presence profile on it.
/// Pops with a [BackendSelection] once both steps are done, or `null` if the
/// user backs out.
///
/// Pushed from the debug drawer in `donor_screen.dart`, which is available in
/// release builds too — a TestFlight build starts on GCP-dev (see
/// `KodamaConfig.defaultBackendId`) and this screen is how testers switch.
class BackendSelectorScreen extends ConsumerStatefulWidget {
  const BackendSelectorScreen({super.key});

  @override
  ConsumerState<BackendSelectorScreen> createState() => _BackendSelectorScreenState();
}

class _BackendSelectorScreenState extends ConsumerState<BackendSelectorScreen> {
  final _store = const BackendProfileStore();
  List<BackendProfile> _profiles = [];
  // Keyed by BackendProfile.id. Populated by _load()'s pre-flight probe pass;
  // a profile absent from this map is treated as unavailable (disabled)
  // rather than optimistically available.
  Map<String, bool> _availability = {};
  bool _loading = true;
  String? _busyId;

  final _nameController = TextEditingController();
  final _urlController = TextEditingController();
  bool _showAddForm = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _nameController.dispose();
    _urlController.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    final profiles = await _store.list();
    final visible = kIsWeb
        ? profiles.where((p) => p.kind != BackendKind.local).toList()
        : profiles;
    final availability = await _probeAvailability(visible);
    if (!mounted) return;
    setState(() {
      _profiles = visible;
      _availability = availability;
      _loading = false;
    });
  }

  /// Pre-flight-checks every profile so unreachable backends can be shown
  /// disabled in the list, rather than only discovering that at select time.
  /// "Local network" is checked with a quick mDNS advertise-only probe
  /// (see [isLocalBackendAdvertising]); fixed (hosted/custom) backends are
  /// checked against their `/health` endpoint. Runs concurrently across all
  /// profiles so total latency is bounded by the slowest single probe.
  Future<Map<String, bool>> _probeAvailability(List<BackendProfile> profiles) async {
    final entries = await Future.wait(profiles.map((profile) async {
      final available = profile.kind == BackendKind.local
          ? await isLocalBackendAdvertising(timeout: _localProbeTimeout)
          : await _isReachable(profile.baseUrl);
      return MapEntry(profile.id, available);
    }));
    return Map.fromEntries(entries);
  }

  Future<void> _addCustom() async {
    final name = _nameController.text.trim();
    var url = _urlController.text.trim();
    if (name.isEmpty || url.isEmpty) return;
    if (url.endsWith('/')) url = url.substring(0, url.length - 1);

    // Bearer tokens are never entered in the app — they come baked in from
    // build config (see KodamaConfig / BackendProfile.effectiveBearerToken).
    final profile = BackendProfile(
      id: 'custom-${DateTime.now().microsecondsSinceEpoch}',
      name: name,
      kind: BackendKind.fixed,
      baseUrl: url,
    );
    await _store.upsert(profile);
    _nameController.clear();
    _urlController.clear();
    setState(() => _showAddForm = false);
    await _load();
  }

  Future<void> _removeCustom(BackendProfile profile) async {
    await _store.remove(profile.id);
    await _load();
  }

  /// Quick reachability probe for a fixed backend, mirroring the convention
  /// in `backend_discovery.dart` (`/health`, not `/healthz` — Cloud Run's
  /// front end reserves paths ending in "z"). Used by [_probeAvailability]
  /// to decide whether the tile is selectable at all, so by the time
  /// [_select] runs for a fixed backend it is already known reachable.
  Future<bool> _isReachable(String baseUrl) async {
    try {
      final uri = Uri.parse('$baseUrl/health');
      final resp = await http.get(uri).timeout(_healthCheckTimeout);
      return resp.statusCode == 200;
    } catch (_) {
      return false;
    }
  }

  Future<void> _select(BackendProfile profile) async {
    setState(() => _busyId = profile.id);
    try {
      await _store.setSelectedId(profile.id);

      if (!mounted) return;

      if (profile.kind == BackendKind.local) {
        // No fixed base URL yet to list/create profiles against — the app
        // will resolve one via mDNS on connect. Just record the selection.
        Navigator.of(context).pop();
        return;
      }

      final svc = PresenceService(
        baseUrl: profile.baseUrl,
        bearerToken: resolvedBearerToken(profile, ref.read(sessionTokenProvider)),
      );
      final selectedProfile = await Navigator.of(context).push<PresenceProfile>(
        MaterialPageRoute(builder: (_) => ProfileSelectorScreen(service: svc)),
      );
      if (!mounted) return;
      if (selectedProfile != null) {
        Navigator.of(context).pop(
          BackendSelection(backend: profile, profile: selectedProfile),
        );
      } else {
        setState(() => _busyId = null);
      }
    } catch (_) {
      setState(() => _busyId = null);
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Scaffold(
      appBar: AppBar(
        title: const Text('Select Backend'),
        actions: [
          IconButton(
            icon: const Icon(Icons.refresh),
            tooltip: 'Re-check backend availability',
            onPressed: _loading ? null : _load,
          ),
          IconButton(
            icon: Icon(_showAddForm ? Icons.close : Icons.add),
            tooltip: _showAddForm ? 'Cancel' : 'Add custom backend',
            onPressed: () => setState(() => _showAddForm = !_showAddForm),
          ),
        ],
      ),
      body: _loading
          ? const ALoadingView(label: 'Loading backends…')
          : Column(
              children: [
                if (_showAddForm) _buildAddForm(colors),
                Expanded(
                  child: ListView.separated(
                    padding: const EdgeInsets.symmetric(vertical: 8),
                    itemCount: _profiles.length,
                    separatorBuilder: (_, __) => const Divider(height: 1),
                    itemBuilder: (ctx, i) => _buildTile(_profiles[i], colors),
                  ),
                ),
              ],
            ),
    );
  }

  Widget _buildTile(BackendProfile profile, AenimaColors colors) {
    final busy = _busyId == profile.id;
    // Absent from the map (shouldn't normally happen post-_load) is treated
    // as unavailable rather than optimistically selectable.
    final available = _availability[profile.id] ?? false;
    final baseSubtitle = profile.kind == BackendKind.local
        ? 'Auto-discover via Bonjour/mDNS'
        : profile.baseUrl;
    final subtitle = available
        ? baseSubtitle
        : '$baseSubtitle · unreachable';

    final iconColor = available ? colors.accent : colors.textTertiary;

    return ListTile(
      enabled: available,
      leading: Icon(
        profile.kind == BackendKind.local ? Icons.wifi : Icons.cloud,
        color: iconColor,
      ),
      title: Text(profile.name),
      subtitle: Text(
        subtitle,
        style: TextStyle(
          color: available ? colors.textTertiary : colors.error,
          fontSize: 12,
        ),
      ),
      trailing: busy
          ? const SizedBox(
              width: 20,
              height: 20,
              child: CircularProgressIndicator(strokeWidth: 2),
            )
          : Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (!profile.builtin)
                  IconButton(
                    icon: Icon(Icons.delete_outline, color: colors.error),
                    tooltip: 'Remove',
                    onPressed: () => _removeCustom(profile),
                  ),
                if (profile.builtin && profile.kind == BackendKind.local && available)
                  const Icon(Icons.chevron_right),
              ],
            ),
      onTap: (_busyId != null || !available) ? null : () => _select(profile),
    );
  }

  Widget _buildAddForm(AenimaColors colors) => Container(
        padding: const EdgeInsets.all(16),
        decoration: BoxDecoration(
          color: colors.surface,
          border: Border(bottom: BorderSide(color: colors.separator)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              'Add custom backend',
              style: context.aText.titleSmall?.copyWith(color: colors.textSecondary),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _nameController,
              decoration: const InputDecoration(
                labelText: 'Name',
                hintText: 'e.g. Staging',
                isDense: true,
                border: OutlineInputBorder(),
              ),
            ),
            const SizedBox(height: 8),
            TextField(
              controller: _urlController,
              decoration: const InputDecoration(
                labelText: 'Base URL',
                hintText: 'https://staging.api.kodama.house',
                isDense: true,
                border: OutlineInputBorder(),
              ),
              keyboardType: TextInputType.url,
            ),
            const SizedBox(height: 12),
            AButton.icon(
              icon: Icons.add,
              label: 'Add backend',
              size: AButtonSize.medium,
              expanded: true,
              onPressed: _addCustom,
            ),
          ],
        ),
      );
}
