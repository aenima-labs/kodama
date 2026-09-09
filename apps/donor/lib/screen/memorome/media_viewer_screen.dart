import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/memorome_service.dart';

/// Fullscreen preview for a single media item — pinch-to-zoom for images,
/// a plain icon + metadata fallback for non-image files.
class MediaViewerScreen extends StatelessWidget {
  final MemoromeService memoromeService;
  final MediaItem item;

  const MediaViewerScreen({super.key, required this.memoromeService, required this.item});

  @override
  Widget build(BuildContext context) {
    final isImage = item.mimeType.startsWith('image/');

    return Scaffold(
      backgroundColor: Colors.black,
      appBar: AppBar(
        backgroundColor: Colors.black,
        foregroundColor: Colors.white,
        title: Text(item.filename, overflow: TextOverflow.ellipsis),
      ),
      body: Center(
        child: isImage
            ? InteractiveViewer(
                child: Image.network(
                  memoromeService.mediaFileUri(item).toString(),
                  headers: memoromeService.authHeaders,
                  fit: BoxFit.contain,
                  loadingBuilder: (context, child, progress) {
                    if (progress == null) return child;
                    return const ALoadingView();
                  },
                  errorBuilder: (context, error, stackTrace) => AEmptyState(
                    icon: Icons.broken_image_outlined,
                    message: 'Could not load image.',
                  ),
                ),
              )
            : AEmptyState(
                icon: Icons.insert_drive_file_outlined,
                message: '${item.filename}\n${_formatSize(item.sizeBytes)}',
              ),
      ),
    );
  }

  String _formatSize(int bytes) {
    if (bytes < 1024) return '$bytes B';
    if (bytes < 1024 * 1024) return '${(bytes / 1024).toStringAsFixed(1)} KB';
    return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
  }
}
