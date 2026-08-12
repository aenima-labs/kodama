import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/activity_log.dart';
import '../../service/backend_profile_service.dart';
import '../../service/model_settings_service.dart';
import '../model_settings_screen.dart';
import 'activity_log_screen.dart';
import 'presence_gallery_screen.dart';

/// Opens the single consolidated debug surface: backend + profile selection,
/// per-session model settings, and the activity/transcript log.
///
/// Reachable in every build mode, including release/TestFlight — testers need
/// the backend selector to point a shipped build at GCP dev or prod, since the
/// build itself only bakes in bearer tokens and defaults to local discovery.
///
/// Replaces the five separate AppBar icons the debug build used to show.
Future<void> openDebugDrawer(
  BuildContext context, {
  required BackendProfile? backend,
  required String presenceSlug,
  required Future<void> Function() onOpenBackendSelector,
  required String? modelOptionsBaseUrl,
  required String modelOptionsBearerToken,
  required List<LogLine> activityLog,
  required List<TranscriptLine> transcript,
}) {
  return showModalBottomSheet(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    builder: (ctx) => _DebugDrawerContent(
      backend: backend,
      presenceSlug: presenceSlug,
      onOpenBackendSelector: onOpenBackendSelector,
      modelOptionsBaseUrl: modelOptionsBaseUrl,
      modelOptionsBearerToken: modelOptionsBearerToken,
      activityLog: activityLog,
      transcript: transcript,
    ),
  );
}

class _DebugDrawerContent extends StatelessWidget {
  const _DebugDrawerContent({
    required this.backend,
    required this.presenceSlug,
    required this.onOpenBackendSelector,
    required this.modelOptionsBaseUrl,
    required this.modelOptionsBearerToken,
    required this.activityLog,
    required this.transcript,
  });

  final BackendProfile? backend;
  final String presenceSlug;
  final Future<void> Function() onOpenBackendSelector;
  final String? modelOptionsBaseUrl;
  final String modelOptionsBearerToken;
  final List<LogLine> activityLog;
  final List<TranscriptLine> transcript;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final backendName = backend?.name ?? 'Local network';
    final modelSettingsAvailable = modelOptionsBaseUrl != null;

    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.only(bottom: 12),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
              child: Row(
                children: [
                  Icon(Icons.bug_report, size: 18, color: colors.textTertiary),
                  const SizedBox(width: 8),
                  Text(
                    'Debug',
                    style: context.aText.titleSmall?.copyWith(color: colors.textTertiary),
                  ),
                ],
              ),
            ),
            const Divider(height: 1),
            ListTile(
              leading: Icon(backend?.kind == BackendKind.local ? Icons.wifi : Icons.cloud,
                  color: colors.accent),
              title: const Text('Backend & profile'),
              subtitle: Text('$backendName · $presenceSlug'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                onOpenBackendSelector();
              },
            ),
            ListTile(
              enabled: modelSettingsAvailable,
              leading: Icon(
                Icons.tune,
                color: modelSettingsAvailable ? colors.accent : colors.textTertiary,
              ),
              title: const Text('Model settings'),
              subtitle: Text(
                modelSettingsAvailable
                    ? 'Profile-wide STT / reasoning / TTS / thinker settings'
                    : 'Connect once to see what the backend supports',
              ),
              trailing: modelSettingsAvailable ? const Icon(Icons.chevron_right) : null,
              onTap: !modelSettingsAvailable
                  ? null
                  : () {
                      Navigator.of(context).pop();
                      Navigator.of(context).push(
                        MaterialPageRoute(
                          builder: (_) => ModelSettingsScreen(
                            optionsService: ModelOptionsService(
                              baseUrl: modelOptionsBaseUrl!,
                              bearerToken: modelOptionsBearerToken,
                            ),
                            settingsService: ProfileSettingsService(
                              baseUrl: modelOptionsBaseUrl!,
                              bearerToken: modelOptionsBearerToken,
                              presenceSlug: presenceSlug,
                            ),
                          ),
                        ),
                      );
                    },
            ),
            ListTile(
              leading: Icon(Icons.auto_awesome, color: colors.accent),
              title: const Text('Presence visual'),
              subtitle: const Text('Compare the session animations side by side'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                Navigator.of(context).push(
                  MaterialPageRoute(
                    builder: (_) => const PresenceGalleryScreen(),
                  ),
                );
              },
            ),
            ListTile(
              leading: Icon(Icons.terminal, color: colors.accent),
              title: const Text('Activity & transcript'),
              subtitle: Text('${activityLog.length} log lines · ${transcript.length} turns'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                Navigator.of(context).push(
                  MaterialPageRoute(
                    builder: (_) => const ActivityLogScreen(),
                  ),
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}
