import 'package:flutter/material.dart';

import '../context_ext.dart';
import '../tokens/aenima_spacing.dart';

/// A shimmering placeholder block used while content is loading.
///
/// ```dart
/// ASkeleton(width: 120, height: 16)
/// ASkeleton.circle(size: 40)
/// ```
class ASkeleton extends StatefulWidget {
  const ASkeleton({
    super.key,
    this.width,
    this.height = 14,
    this.borderRadius = 6,
  }) : shape = BoxShape.rectangle;

  const ASkeleton.circle({super.key, required double size})
      : width = size,
        height = size,
        borderRadius = 0,
        shape = BoxShape.circle;

  final double? width;
  final double height;
  final double borderRadius;
  final BoxShape shape;

  @override
  State<ASkeleton> createState() => _ASkeletonState();
}

class _ASkeletonState extends State<ASkeleton>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1200),
  )..repeat(reverse: true);

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final base = context.aColors.elevation4;
    final highlight = context.aColors.elevation8;

    return AnimatedBuilder(
      animation: _controller,
      builder: (context, _) {
        final color = Color.lerp(base, highlight, _controller.value)!;
        return Container(
          width: widget.width,
          height: widget.height,
          decoration: BoxDecoration(
            color: color,
            shape: widget.shape,
            borderRadius: widget.shape == BoxShape.rectangle
                ? BorderRadius.circular(widget.borderRadius)
                : null,
          ),
        );
      },
    );
  }
}

/// A ready-made skeleton row for list-style loading placeholders
/// (icon + one or two lines of text), e.g. a file tree or list being fetched.
class ASkeletonListTile extends StatelessWidget {
  const ASkeletonListTile({super.key, this.showLeading = true});

  final bool showLeading;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(
        horizontal: ASpacing.md,
        vertical: ASpacing.sm,
      ),
      child: Row(
        children: [
          if (showLeading) ...[
            const ASkeleton.circle(size: 18),
            const SizedBox(width: ASpacing.sm),
          ],
          Expanded(child: ASkeleton(height: 13, width: double.infinity)),
        ],
      ),
    );
  }
}

/// A standard full-panel loading state: centered spinner + optional label.
/// Prefer this over a bare [CircularProgressIndicator] for consistency.
class ALoadingView extends StatelessWidget {
  const ALoadingView({super.key, this.label});

  final String? label;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return Center(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          SizedBox(
            width: 28,
            height: 28,
            child: CircularProgressIndicator(
              strokeWidth: 2.5,
              valueColor: AlwaysStoppedAnimation<Color>(colors.accent),
            ),
          ),
          if (label != null) ...[
            const SizedBox(height: ASpacing.md),
            Text(label!, style: TextStyle(color: colors.textTertiary)),
          ],
        ],
      ),
    );
  }
}
