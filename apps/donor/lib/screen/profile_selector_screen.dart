import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../service/presence_service.dart';

/// ProfileSelectorScreen lets the donor pick an existing presence profile
/// or create a new one. Returns the selected/created [PresenceProfile] via
/// Navigator.pop().
///
/// Push this screen before starting a session:
/// ```dart
/// final profile = await Navigator.push<PresenceProfile>(
///   context,
///   MaterialPageRoute(builder: (_) => ProfileSelectorScreen(service: svc)),
/// );
/// if (profile != null) { ... }
/// ```
class ProfileSelectorScreen extends StatefulWidget {
  final PresenceService service;

  const ProfileSelectorScreen({super.key, required this.service});

  @override
  State<ProfileSelectorScreen> createState() => _ProfileSelectorScreenState();
}

class _ProfileSelectorScreenState extends State<ProfileSelectorScreen> {
  List<PresenceProfile> _profiles = [];
  bool _loading = true;
  String? _error;

  // New profile form
  final _slugController = TextEditingController();
  final _nameController = TextEditingController();
  bool _creating = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _slugController.dispose();
    _nameController.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final profiles = await widget.service.list();
      setState(() {
        _profiles = profiles;
        _loading = false;
      });
    } catch (e) {
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  Future<void> _createProfile() async {
    final slug = _slugController.text.trim();
    final name = _nameController.text.trim();
    if (slug.isEmpty || name.isEmpty) return;

    setState(() => _creating = true);
    try {
      final profile =
          await widget.service.create(slug: slug, displayName: name);
      if (mounted) Navigator.of(context).pop(profile);
    } catch (e) {
      setState(() => _creating = false);
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Create failed: $e')),
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Scaffold(
      appBar: AppBar(
        title: const Text('Select Profile'),
        actions: [
          IconButton(
            icon: const Icon(Icons.refresh),
            onPressed: _load,
            tooltip: 'Refresh',
          ),
        ],
      ),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : _error != null
              ? _buildError(colors)
              : _buildContent(colors),
    );
  }

  Widget _buildError(AenimaColors colors) => Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.error_outline, color: colors.error, size: 48),
            const SizedBox(height: 12),
            Text(_error!, style: TextStyle(color: colors.error)),
            const SizedBox(height: 16),
            ElevatedButton.icon(
              onPressed: _load,
              icon: const Icon(Icons.refresh),
              label: const Text('Retry'),
            ),
          ],
        ),
      );

  Widget _buildContent(AenimaColors colors) => Column(
        children: [
          // Existing profiles list.
          if (_profiles.isNotEmpty)
            Expanded(
              child: ListView.separated(
                padding: const EdgeInsets.symmetric(vertical: 8),
                itemCount: _profiles.length,
                separatorBuilder: (_, __) => const Divider(height: 1),
                itemBuilder: (ctx, i) {
                  final p = _profiles[i];
                  return ListTile(
                    leading: CircleAvatar(
                      backgroundColor: colors.accent.withValues(alpha: 0.15),
                      child: Text(
                        p.displayName.isNotEmpty
                            ? p.displayName[0].toUpperCase()
                            : '?',
                        style: TextStyle(color: colors.accent),
                      ),
                    ),
                    title: Text(p.displayName),
                    subtitle: Text(
                      p.slug,
                      style: TextStyle(
                          color: colors.textTertiary, fontSize: 12),
                    ),
                    trailing: const Icon(Icons.chevron_right),
                    onTap: () => Navigator.of(context).pop(p),
                  );
                },
              ),
            )
          else
            Expanded(
              child: Center(
                child: Text(
                  'No profiles yet — create one below.',
                  style: TextStyle(color: colors.textTertiary),
                ),
              ),
            ),

          // Create new profile form.
          const Divider(height: 1),
          Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(
                  'Create new profile',
                  style: context.aText.titleSmall
                      ?.copyWith(color: colors.textSecondary),
                ),
                const SizedBox(height: 12),
                Row(
                  children: [
                    Expanded(
                      child: TextField(
                        controller: _nameController,
                        decoration: const InputDecoration(
                          labelText: 'Display name',
                          hintText: 'e.g. Elias Karvonen',
                          isDense: true,
                          border: OutlineInputBorder(),
                        ),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: _slugController,
                        decoration: const InputDecoration(
                          labelText: 'Slug',
                          hintText: 'e.g. donor-elias',
                          isDense: true,
                          border: OutlineInputBorder(),
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 12),
                ElevatedButton.icon(
                  onPressed: _creating ? null : _createProfile,
                  icon: _creating
                      ? const SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2))
                      : const Icon(Icons.person_add),
                  label:
                      Text(_creating ? 'Creating…' : 'Create profile'),
                ),
              ],
            ),
          ),
        ],
      );
}
