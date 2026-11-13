import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../service/listener_live.dart';

/// A family photo as a print: a paper border, the donor's caption and the
/// year underneath. It stays until the next photo or the end of the session.
class PhotoPrint extends StatelessWidget {
  const PhotoPrint({super.key, required this.photo});

  final RevealPhoto photo;

  @override
  Widget build(BuildContext context) {
    final caption = [
      if (photo.caption.isNotEmpty) photo.caption,
      if (photo.year.isNotEmpty) photo.year,
    ].join(' · ');
    return Semantics(
      image: true,
      label: caption.isEmpty ? 'Family photo' : 'Family photo: $caption',
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 440, maxHeight: 400),
        child: DecoratedBox(
          decoration: BoxDecoration(
            color: const Color(0xFFFBF8F2),
            borderRadius: BorderRadius.circular(3),
            boxShadow: const [
              BoxShadow(
                color: Color(0x33000000),
                blurRadius: 18,
                offset: Offset(0, 6),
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
                      // Ink on the print's own paper, in either theme.
                      style: context.aText.bodySmall?.copyWith(
                        color: const Color(0xFF4A453E),
                        fontStyle: FontStyle.italic,
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
