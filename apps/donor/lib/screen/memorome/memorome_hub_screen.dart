import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/memorome_service.dart';
import 'media_browser_screen.dart';
import 'memorome_browser_screen.dart';

/// Entry point for the Knowledge Base: two large tappable tiles that each
/// open a dedicated fullscreen surface (file browser or media browser),
/// replacing the old cramped tabbed master-detail layout.
class MemoromeHubScreen extends StatelessWidget {
  final MemoromeService memoromeService;

  const MemoromeHubScreen({super.key, required this.memoromeService});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(title: const Text('Knowledge Base')),
      body: Padding(
        padding: const EdgeInsets.all(ASpacing.xl),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Expanded(
              child: _HubTile(
                icon: Icons.folder_open,
                title: 'Compiled',
                subtitle: 'Browse compiled pages and raw transcripts',
                onTap: () => Navigator.of(context).push(MaterialPageRoute(
                  builder: (_) => MemoromeBrowserScreen(memoromeService: memoromeService),
                )),
              ),
            ),
            const SizedBox(height: ASpacing.lg),
            Expanded(
              child: _HubTile(
                icon: Icons.photo_library,
                title: 'Media',
                subtitle: 'View and upload photos and files',
                onTap: () => Navigator.of(context).push(MaterialPageRoute(
                  builder: (_) => MediaBrowserScreen(memoromeService: memoromeService),
                )),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _HubTile extends StatelessWidget {
  final IconData icon;
  final String title;
  final String subtitle;
  final VoidCallback onTap;

  const _HubTile({
    required this.icon,
    required this.title,
    required this.subtitle,
    required this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return APressable(
      onTap: onTap,
      pressedScale: 0.97,
      semanticLabel: title,
      child: ACard.elevated(
        padding: const EdgeInsets.all(ASpacing.xl),
        child: SizedBox(
          width: double.infinity,
          child: Column(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(icon, size: 56, color: colors.accent),
              const SizedBox(height: ASpacing.lg),
              Text(title, style: context.aText.titleLarge?.copyWith(color: colors.textPrimary)),
              const SizedBox(height: ASpacing.xs),
              Text(
                subtitle,
                textAlign: TextAlign.center,
                style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
