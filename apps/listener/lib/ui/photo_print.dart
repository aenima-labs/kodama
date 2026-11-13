import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../service/listener_live.dart';

/// A family photo as a print: a paper border, the donor's caption and the
/// year underneath. It stays until the next photo or the end of the session.
class PhotoPrint extends StatelessWidget {
  const PhotoPrint({super.key, required this.photo, this.onDismiss});

  final RevealPhoto photo;

  /// Tapping the print puts it away.
  final VoidCallback? onDismiss;

  @override
  Widget build(BuildContext context) {
    final caption = [
      if (photo.caption.isNotEmpty) photo.caption,
      if (photo.year.isNotEmpty) photo.year,
    ].join(' · ');
    final colors = context.aColors;
    return GestureDetector(
      onTap: onDismiss,
      child: Semantics(
        button: onDismiss != null,
        onTapHint: onDismiss == null ? null : 'Put the photo away',
        image: true,
        label: caption.isEmpty ? 'Family photo' : 'Family photo: $caption',
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 440, maxHeight: 400),
          child: DecoratedBox(
            decoration: BoxDecoration(
              color: colors.printPaper,
              borderRadius: BorderRadius.circular(3),
              boxShadow: [
                BoxShadow(
                  color: colors.shadow.withValues(alpha: 0.2),
                  blurRadius: 18,
                  offset: const Offset(0, 6),
                ),
              ],
            ),
            child: Padding(
              padding: const EdgeInsets.fromLTRB(12, 12, 12, 10),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Flexible(
                    child: Image.memory(
                      photo.bytes,
                      fit: BoxFit.contain,
                      gaplessPlayback: true,
                      excludeFromSemantics: true,
                    ),
                  ),
                  if (caption.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(top: 8),
                      child: Text(
                        caption,
                        textAlign: TextAlign.center,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: context.aText.bodySmall?.copyWith(
                          color: colors.printInk,
                          fontStyle: FontStyle.italic,
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
