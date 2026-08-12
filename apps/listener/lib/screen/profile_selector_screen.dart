import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../service/presence_service.dart';

/// Lets the listener pick which donor presence profile to join. Returns the
/// selected [PresenceProfile] via `Navigator.pop()`, or `null` if the user
/// backs out.
///
/// Profiles are created on the donor side, so this screen is read-only — it
/// lists whatever the selected backend knows about.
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

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final profiles = await widget.service.list();
      if (!mounted) return;
      setState(() {
        _profiles = profiles;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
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
            tooltip: 'Refresh',
            onPressed: _loading ? null : _load,
          ),
        ],
      ),
      body: _loading
          ? const ALoadingView(label: 'Loading profiles…')
          : _error != null
              ? AEmptyState(
                  icon: Icons.error_outline,
                  message: _error!,
                  isError: true,
                  actionLabel: 'Retry',
                  onAction: _load,
                )
              : _profiles.isEmpty
                  ? AEmptyState(
                      icon: Icons.person_outline,
                      message: 'No profiles on this backend yet — '
                          'create one from the donor app.',
                    )
                  : ListView.separated(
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
                              color: colors.textTertiary,
                              fontSize: 12,
                            ),
                          ),
                          trailing: const Icon(Icons.chevron_right),
                          onTap: () => Navigator.of(context).pop(p),
                        );
                      },
                    ),
    );
  }
}
