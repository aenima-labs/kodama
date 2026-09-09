import 'dart:typed_data';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import '../../service/memorome_service.dart';
import 'media_viewer_screen.dart';

/// Fullscreen media gallery + upload surface, mirroring the memorome browser's
/// full-page treatment instead of being a cramped tab.
class MediaBrowserScreen extends StatefulWidget {
  final MemoromeService memoromeService;

  const MediaBrowserScreen({super.key, required this.memoromeService});

  @override
  State<MediaBrowserScreen> createState() => _MediaBrowserScreenState();
}

class _MediaBrowserScreenState extends State<MediaBrowserScreen> {
  List<MediaItem> _media = [];
  bool _loading = true;
  bool _uploading = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _refresh();
  }

  Future<void> _refresh() async {
    setState(() => _loading = true);
    try {
      final media = await widget.memoromeService.fetchMedia();
      if (!mounted) return;
      setState(() {
        _media = media;
        _loading = false;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e.toString();
      });
    }
  }

  Future<void> _uploadImage() async {
    final picker = ImagePicker();
    final image = await picker.pickImage(source: ImageSource.gallery);
    if (image == null) return;
    final bytes = await image.readAsBytes();
    final filename = image.name.isEmpty ? 'photo.jpg' : image.name;
    await _doUpload(bytes: bytes, filename: filename, mimeType: 'image/jpeg');
  }

  Future<void> _uploadFile() async {
    final result = await FilePicker.pickFiles(
      type: FileType.any,
      allowMultiple: false,
      withData: true,
    );
    if (result == null || result.files.isEmpty) return;
    final picked = result.files.first;
    final bytes = picked.bytes;
    if (bytes == null) return;
    await _doUpload(
      bytes: bytes,
      filename: picked.name,
      mimeType: 'application/octet-stream',
    );
  }

  Future<void> _doUpload({
    required Uint8List bytes,
    required String filename,
    required String mimeType,
  }) async {
    setState(() => _uploading = true);
    try {
      await widget.memoromeService.uploadMedia(
        filename: filename,
        mimeType: mimeType,
        bytes: bytes,
      );
      await _refresh();
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('Uploaded $filename')));
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('Upload failed: $e')));
      }
    } finally {
      if (mounted) setState(() => _uploading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(
        title: const Text('Media'),
        actions: [
          IconButton(
            icon: const Icon(Icons.refresh),
            tooltip: 'Refresh',
            onPressed: _refresh,
          ),
        ],
      ),
      body: Column(
        children: [
          Padding(
            padding: const EdgeInsets.all(ASpacing.md),
            child: Row(
              children: [
                Expanded(
                  child: AButton.icon(
                    icon: Icons.add_photo_alternate,
                    label: 'Photo',
                    size: AButtonSize.medium,
                    loading: _uploading,
                    onPressed: _uploadImage,
                  ),
                ),
                const SizedBox(width: ASpacing.sm),
                Expanded(
                  child: AButton.icon(
                    icon: Icons.upload_file,
                    label: 'File',
                    size: AButtonSize.medium,
                    variant: AButtonVariant.outlined,
                    loading: _uploading,
                    onPressed: _uploadFile,
                  ),
                ),
              ],
            ),
          ),
          Divider(height: 1, color: colors.separator),
          Expanded(child: _buildGrid(colors)),
        ],
      ),
    );
  }

  Widget _buildGrid(AenimaColors colors) {
    if (_loading) {
      return GridView.builder(
        padding: const EdgeInsets.all(ASpacing.md),
        gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
          maxCrossAxisExtent: 160,
          mainAxisSpacing: ASpacing.sm,
          crossAxisSpacing: ASpacing.sm,
        ),
        itemCount: 6,
        itemBuilder: (_, __) => ASkeleton(width: double.infinity, height: double.infinity),
      );
    }
    if (_error != null) {
      return AEmptyState(
        icon: Icons.error_outline,
        message: _error!,
        isError: true,
        actionLabel: 'Retry',
        onAction: _refresh,
      );
    }
    if (_media.isEmpty) {
      return const AEmptyState(
        icon: Icons.photo_library_outlined,
        message: 'No media uploaded yet.',
      );
    }
    return RefreshIndicator(
      onRefresh: _refresh,
      child: GridView.builder(
        padding: const EdgeInsets.all(ASpacing.md),
        gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
          maxCrossAxisExtent: 160,
          mainAxisSpacing: ASpacing.sm,
          crossAxisSpacing: ASpacing.sm,
        ),
        itemCount: _media.length,
        itemBuilder: (ctx, i) => _MediaTile(
          item: _media[i],
          memoromeService: widget.memoromeService,
          onTap: () => Navigator.of(context).push(MaterialPageRoute(
            builder: (_) => MediaViewerScreen(
              memoromeService: widget.memoromeService,
              item: _media[i],
            ),
          )),
        ),
      ),
    );
  }
}

class _MediaTile extends StatelessWidget {
  final MediaItem item;
  final MemoromeService memoromeService;
  final VoidCallback onTap;

  const _MediaTile({required this.item, required this.memoromeService, required this.onTap});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final isImage = item.mimeType.startsWith('image/');

    return APressable(
      onTap: onTap,
      pressedScale: 0.96,
      semanticLabel: item.filename,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(12),
        child: Column(
          children: [
            Expanded(
              child: Container(
                width: double.infinity,
                color: colors.surface,
                child: isImage
                    ? Image.network(
                        memoromeService.mediaFileUri(item).toString(),
                        headers: memoromeService.authHeaders,
                        fit: BoxFit.cover,
                        loadingBuilder: (context, child, progress) =>
                            progress == null ? child : const ASkeleton.circle(size: 32),
                        errorBuilder: (context, error, stackTrace) => Center(
                          child: Icon(Icons.broken_image_outlined,
                              size: 32, color: colors.textTertiary),
                        ),
                      )
                    : Center(
                        child: Icon(Icons.insert_drive_file, size: 36, color: colors.accent),
                      ),
              ),
            ),
            Container(
              width: double.infinity,
              color: colors.surfaceVariant,
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6),
              child: Text(
                item.filename.isEmpty ? item.id.substring(0, 8) : item.filename,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: context.aText.labelSmall?.copyWith(color: colors.textSecondary),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
