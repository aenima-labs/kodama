import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:kodama_core/ui.dart';
import 'package:video_player/video_player.dart';

import '../../service/memorome_service.dart';

/// Fullscreen preview for a committed image or video, with optional
/// description from the media index.
class MediaViewerScreen extends StatelessWidget {
  final MemoromeService memoromeService;
  final String path;
  final String title;
  final String mimeType;
  final String description;

  const MediaViewerScreen({
    super.key,
    required this.memoromeService,
    required this.path,
    required this.title,
    required this.mimeType,
    this.description = '',
  });

  bool get _isVideo => mimeType.startsWith('video/') || isVideoPath(path);

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return Scaffold(
      backgroundColor: colors.mediaBackdrop,
      appBar: AppBar(
        backgroundColor: colors.mediaBackdrop,
        foregroundColor: colors.onMedia,
        title: Text(title, overflow: TextOverflow.ellipsis),
      ),
      body: Column(
        children: [
          Expanded(
            child: Center(
              child: _isVideo
                  ? _NetworkVideo(
                      uri: memoromeService.fileUri(path),
                      headers: memoromeService.authHeaders,
                    )
                  : InteractiveViewer(
                      child: Image.network(
                        memoromeService.fileUri(path).toString(),
                        headers: memoromeService.authHeaders,
                        fit: BoxFit.contain,
                        loadingBuilder: (context, child, progress) {
                          if (progress == null) return child;
                          return const KodamaLoadingView();
                        },
                        errorBuilder: (context, error, stackTrace) =>
                            const AEmptyState(
                              icon: Icons.broken_image_outlined,
                              message: 'Could not load image.',
                            ),
                      ),
                    ),
            ),
          ),
          if (description.isNotEmpty)
            Container(
              width: double.infinity,
              color: colors.mediaScrim,
              padding: const EdgeInsets.all(ASpacing.md),
              child: Text(
                description,
                style: context.aText.bodySmall?.copyWith(
                  color: colors.onMediaMuted,
                ),
              ),
            ),
        ],
      ),
    );
  }
}

class _NetworkVideo extends StatefulWidget {
  final Uri uri;
  final Map<String, String> headers;

  const _NetworkVideo({required this.uri, required this.headers});

  @override
  State<_NetworkVideo> createState() => _NetworkVideoState();
}

class _NetworkVideoState extends State<_NetworkVideo> {
  late final VideoPlayerController _controller;
  bool _ready = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _controller = VideoPlayerController.networkUrl(
      widget.uri,
      httpHeaders: widget.headers,
    );
    _controller
        .initialize()
        .then((_) {
          if (!mounted) return;
          setState(() => _ready = true);
          _controller.play();
        })
        .catchError((e) {
          if (!mounted) return;
          setState(() => _error = e.toString());
        });
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (_error != null) {
      return AEmptyState(
        icon: Icons.videocam_off_outlined,
        message: 'Could not play video.',
      );
    }
    if (!_ready) return const KodamaLoadingView();
    return GestureDetector(
      onTap: () {
        if (_controller.value.isPlaying) {
          _controller.pause();
        } else {
          _controller.play();
        }
      },
      child: AspectRatio(
        aspectRatio: _controller.value.aspectRatio == 0
            ? 16 / 9
            : _controller.value.aspectRatio,
        child: VideoPlayer(_controller),
      ),
    );
  }
}
