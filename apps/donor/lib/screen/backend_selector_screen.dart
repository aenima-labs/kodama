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

/// Debug-only pre-flight screen: pick which backend to talk to (local
/// network, a hosted GCP URL, or a custom one), then select or create a
/// presence profile on it. Pops with a [BackendSelection] once both steps
/// are done, or `null` if the user backs out.
///
/// This is only ever pushed from behind a `kDebugMode` check in
/// `donor_screen.dart` — it is not part of the shipped donor experience.
class BackendSelectorScreen extends StatefulWidget {
  const BackendSelectorScreen({super.key});

  @override
  State<BackendSelectorScreen> createState() => _BackendSelectorScreenState();
}

class _BackendSelectorScreenState extends State<BackendSelectorScreen> {
  final _store = const BackendProfileStore();
  List<BackendProfile> _profiles = [];
  bool _loading = true;
  String? _busyId;

  final _nameController = TextEditingController();
  final _urlController = TextEditingController();
  final _tokenController = TextEditingController();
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
    _tokenController.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    final profiles = await _store.list();
    if (!mounted) return;
    setState(() {
      _profiles = profiles;
      _loading = false;
    });
  }

  Future<void> _addCustom() async {
    final name = _nameController.text.trim();
    var url = _urlController.text.trim();
    final token = _tokenController.text.trim();
    if (name.isEmpty || url.isEmpty) return;
    if (url.endsWith('/')) url = url.substring(0, url.length - 1);

    final profile = BackendProfile(
      id: 'custom-${DateTime.now().microsecondsSinceEpoch}',
      name: name,
      kind: BackendKind.fixed,
      baseUrl: url,
      bearerToken: token,
    );
    await _store.upsert(profile);
    _nameController.clear();
    _urlController.clear();
    _tokenController.clear();
    setState(() => _showAddForm = false);
    await _load();
  }

  Future<void> _removeCustom(BackendProfile profile) async {
    await _store.remove(profile.id);
    await _load();
  }

  /// Edit the bearer-token override for a fixed backend (built-in or
  /// custom) — e.g. pasting the real `kodama-donor-token` secret value for
  /// "GCP — dev" so `/v1/presences` calls stop 401'ing against the
  /// build-time default token.
  Future<void> _editToken(BackendProfile profile) async {
    final controller = TextEditingController(text: profile.bearerToken);
    final token = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Bearer token — ${profile.name}'),
        content: TextField(
          controller: controller,
          autofocus: true,
          decoration: const InputDecoration(
            labelText: 'Bearer token',
            hintText: 'e.g. the kodama-donor-token secret value',
            border: OutlineInputBorder(),
          ),
        ),
        actions: [
          AButton(
            label: 'Cancel',
            size: AButtonSize.small,
            variant: AButtonVariant.ghost,
            onPressed: () => Navigator.of(ctx).pop(),
          ),
          AButton(
            label: 'Save',
            size: AButtonSize.small,
            onPressed: () => Navigator.of(ctx).pop(controller.text.trim()),
          ),
        ],
      ),
    );
    controller.dispose();
    if (token == null) return;

    if (profile.builtin) {
      await _store.setToken(profile.id, token);
    } else {
      await _store.upsert(profile.copyWith(bearerToken: token));
    }
    await _load();
  }

  /// Quick reachability probe for a fixed backend, mirroring the convention
  /// in `backend_discovery.dart` (`/health`, not `/healthz` — Cloud Run's
  /// front end reserves paths ending in "z").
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
      if (profile.kind == BackendKind.fixed) {
        final reachable = await _isReachable(profile.baseUrl);
        if (!reachable && mounted) {
          final proceed = await _confirmUnreachable(profile);
          if (proceed != true) {
            setState(() => _busyId = null);
            return;
          }
        }
      }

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
        bearerToken: profile.effectiveBearerToken,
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

  Future<bool?> _confirmUnreachable(BackendProfile profile) => showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: const Text('Backend unreachable'),
          content: Text(
            '${profile.baseUrl} did not respond to /health within '
            '${_healthCheckTimeout.inSeconds}s. It may be cold-starting '
            '(Cloud Run) or misconfigured. Continue anyway?',
          ),
          actions: [
            AButton(
              label: 'Cancel',
              size: AButtonSize.small,
              variant: AButtonVariant.ghost,
              onPressed: () => Navigator.of(ctx).pop(false),
            ),
            AButton(
              label: 'Continue',
              size: AButtonSize.small,
              onPressed: () => Navigator.of(ctx).pop(true),
            ),
          ],
        ),
      );

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Scaffold(
      appBar: AppBar(
        title: const Text('Select Backend'),
        actions: [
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
    final hasToken = profile.bearerToken.isNotEmpty;
    final subtitle = profile.kind == BackendKind.local
        ? 'Auto-discover via Bonjour/mDNS'
        : hasToken
            ? '${profile.baseUrl} · token set'
            : '${profile.baseUrl} · no token override (uses build default)';

    return ListTile(
      leading: Icon(
        profile.kind == BackendKind.local ? Icons.wifi : Icons.cloud,
        color: colors.accent,
      ),
      title: Text(profile.name),
      subtitle: Text(
        subtitle,
        style: TextStyle(color: colors.textTertiary, fontSize: 12),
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
                if (profile.kind == BackendKind.fixed)
                  IconButton(
                    icon: Icon(
                      hasToken ? Icons.key : Icons.key_outlined,
                      color: hasToken ? colors.accent : colors.textTertiary,
                    ),
                    tooltip: 'Set bearer token',
                    onPressed: () => _editToken(profile),
                  ),
                if (!profile.builtin)
                  IconButton(
                    icon: Icon(Icons.delete_outline, color: colors.error),
                    tooltip: 'Remove',
                    onPressed: () => _removeCustom(profile),
                  ),
                if (profile.builtin && profile.kind == BackendKind.local)
                  const Icon(Icons.chevron_right),
              ],
            ),
      onTap: _busyId != null ? null : () => _select(profile),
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
            const SizedBox(height: 8),
            TextField(
              controller: _tokenController,
              decoration: const InputDecoration(
                labelText: 'Bearer token (optional)',
                hintText: 'defaults to the built-in dev token',
                isDense: true,
                border: OutlineInputBorder(),
              ),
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
