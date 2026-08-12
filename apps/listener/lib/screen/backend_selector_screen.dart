import 'dart:async';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:http/http.dart' as http;

import '../service/backend_profile_service.dart';
import '../service/presence_service.dart';
import 'profile_selector_screen.dart';

const _healthCheckTimeout = Duration(seconds: 3);

/// Result of the combined backend + profile pre-flight flow.
class BackendSelection {
  final BackendProfile backend;
  final PresenceProfile profile;

  const BackendSelection({required this.backend, required this.profile});
}

/// Pre-flight screen: pick which backend to talk to (the build default, a
/// hosted GCP URL, or a custom one), then pick a presence profile on it. Pops
/// with a [BackendSelection] once both steps are done, or `null` if the user
/// backs out (in which case the backend choice is still persisted).
///
/// Reachable from the debug drawer in every build mode, including
/// release/TestFlight — a shipped build otherwise has no way to move off the
/// backend that was baked in at build time.
class BackendSelectorScreen extends StatefulWidget {
  const BackendSelectorScreen({super.key});

  @override
  State<BackendSelectorScreen> createState() => _BackendSelectorScreenState();
}

class _BackendSelectorScreenState extends State<BackendSelectorScreen> {
  final _store = const BackendProfileStore();
  List<BackendProfile> _profiles = [];
  // Keyed by BackendProfile.id. Populated by _load()'s pre-flight probe pass;
  // a profile absent from this map is treated as unavailable (disabled)
  // rather than optimistically available.
  Map<String, bool> _availability = {};
  String? _selectedId;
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
    final selectedId = await _store.selectedId();
    final availability = await _probeAvailability(profiles);
    if (!mounted) return;
    setState(() {
      _profiles = profiles;
      _selectedId = selectedId;
      _availability = availability;
      _loading = false;
    });
  }

  /// Pre-flight-checks every profile against its `/health` endpoint so
  /// unreachable backends show up disabled in the list, rather than only
  /// failing at connect time. Runs concurrently across all profiles so total
  /// latency is bounded by the slowest single probe.
  Future<Map<String, bool>> _probeAvailability(List<BackendProfile> profiles) async {
    final entries = await Future.wait(profiles.map((profile) async {
      return MapEntry(profile.id, await _isReachable(profile.baseUrl));
    }));
    return Map.fromEntries(entries);
  }

  /// Quick reachability probe, using `/health` rather than `/healthz` — Cloud
  /// Run's front end reserves paths ending in "z".
  Future<bool> _isReachable(String baseUrl) async {
    if (baseUrl.isEmpty) return false;
    try {
      final resp =
          await http.get(Uri.parse('$baseUrl/health')).timeout(_healthCheckTimeout);
      return resp.statusCode == 200;
    } catch (_) {
      return false;
    }
  }

  Future<void> _addCustom() async {
    final name = _nameController.text.trim();
    var url = _urlController.text.trim();
    if (name.isEmpty || url.isEmpty) return;
    if (url.endsWith('/')) url = url.substring(0, url.length - 1);

    // Bearer tokens are never entered in the app — they come baked in from
    // build config (see KodamaConfig / BackendProfile.effectiveBearerToken).
    await _store.upsert(BackendProfile(
      id: 'custom-${DateTime.now().microsecondsSinceEpoch}',
      name: name,
      baseUrl: url,
    ));
    _nameController.clear();
    _urlController.clear();
    setState(() => _showAddForm = false);
    await _load();
  }

  Future<void> _removeCustom(BackendProfile profile) async {
    await _store.remove(profile.id);
    await _load();
  }

  Future<void> _select(BackendProfile profile) async {
    setState(() => _busyId = profile.id);
    try {
      await _store.setSelectedId(profile.id);
      if (!mounted) return;

      final selectedProfile = await Navigator.of(context).push<PresenceProfile>(
        MaterialPageRoute(
          builder: (_) => ProfileSelectorScreen(
            service: PresenceService(
              baseUrl: profile.baseUrl,
              bearerToken: profile.effectiveBearerToken,
            ),
          ),
        ),
      );
      if (!mounted) return;
      if (selectedProfile != null) {
        Navigator.of(context).pop(
          BackendSelection(backend: profile, profile: selectedProfile),
        );
      } else {
        // Backing out of the profile list keeps the backend switch — re-read
        // so the checkmark moves to the newly-selected entry.
        await _load();
        if (mounted) setState(() => _busyId = null);
      }
    } catch (_) {
      if (mounted) setState(() => _busyId = null);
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
    final isSelected = _selectedId == profile.id;
    final subtitle =
        available ? profile.baseUrl : '${profile.baseUrl} · unreachable';

    return ListTile(
      enabled: available,
      leading: Icon(
        Icons.cloud,
        color: available ? colors.accent : colors.textTertiary,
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
                if (isSelected) Icon(Icons.check, color: colors.accent),
                if (!profile.builtin)
                  IconButton(
                    icon: Icon(Icons.delete_outline, color: colors.error),
                    tooltip: 'Remove',
                    onPressed: () => _removeCustom(profile),
                  ),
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
