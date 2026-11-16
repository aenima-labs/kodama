import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';

import '../../client/auth/known_passkeys.dart';
import '../../client/auth/unlock.dart';

/// Lets the person pick which passkey to sign in with from the ones this
/// device knows: a [PasskeyChooser] for [pickPasskey]. Returns the
/// pick, [PasskeyChoice.any] for the system's own list, or null when the
/// sheet is closed.
Future<PasskeyChoice?> showPasskeyChooser(
  BuildContext context,
  List<KnownPasskey> known,
  PasskeyForget forget,
) {
  return showModalBottomSheet<PasskeyChoice>(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    constraints: const BoxConstraints(maxWidth: 480),
    builder: (_) => PasskeyChooserSheet(known: known, forget: forget),
  );
}

/// The sheet behind [showPasskeyChooser]: this device's passkeys, most
/// recently used first, each with a way to take it off the list, and
/// "Another passkey" for one this device has not used yet.
class PasskeyChooserSheet extends StatefulWidget {
  const PasskeyChooserSheet({
    super.key,
    required this.known,
    required this.forget,
    this.today,
  });

  final List<KnownPasskey> known;
  final PasskeyForget forget;

  /// For tests: the day "used today" is counted from.
  final DateTime? today;

  @override
  State<PasskeyChooserSheet> createState() => _PasskeyChooserSheetState();
}

class _PasskeyChooserSheetState extends State<PasskeyChooserSheet> {
  late final List<KnownPasskey> _known = [...widget.known];

  Future<void> _forget(KnownPasskey passkey) async {
    setState(() => _known.remove(passkey));
    await widget.forget(passkey);
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final maxHeight = MediaQuery.sizeOf(context).height * 0.7;
    return SafeArea(
      child: ConstrainedBox(
        constraints: BoxConstraints(maxHeight: maxHeight),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(24, 0, 24, 4),
              child: Text(
                'Choose a passkey',
                style: context.aText.titleMedium,
                textAlign: TextAlign.center,
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(24, 0, 24, 8),
              child: Text(
                _known.length == 1
                    ? 'The one this device has signed in with, or another.'
                    : 'This device has signed in with more than one.',
                style: context.aText.bodySmall?.copyWith(
                  color: colors.textTertiary,
                ),
                textAlign: TextAlign.center,
              ),
            ),
            Flexible(
              child: ListView(
                shrinkWrap: true,
                padding: const EdgeInsets.symmetric(horizontal: 12),
                children: [
                  for (final passkey in _known)
                    _PasskeyRow(
                      key: ValueKey(passkey.credentialId),
                      passkey: passkey,
                      today: widget.today ?? DateTime.now(),
                      onTap: () =>
                          Navigator.of(context).pop(PasskeyChoice(passkey)),
                      onForget: () => _forget(passkey),
                    ),
                ],
              ),
            ),
            Divider(height: 1, color: colors.separator),
            Padding(
              padding: const EdgeInsets.fromLTRB(12, 4, 12, 12),
              child: InkWell(
                onTap: () =>
                    Navigator.of(context).pop(const PasskeyChoice.any()),
                child: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 16,
                    vertical: 14,
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'Another passkey',
                        style: GoogleFonts.sourceSans3(
                          color: colors.textPrimary,
                          fontSize: 16,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        'Every passkey saved for Kodama, including ones '
                        'this device has not used yet.',
                        style: GoogleFonts.sourceSans3(
                          color: colors.textTertiary,
                          fontSize: 12,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _PasskeyRow extends StatelessWidget {
  const _PasskeyRow({
    super.key,
    required this.passkey,
    required this.today,
    required this.onTap,
    required this.onForget,
  });

  final KnownPasskey passkey;
  final DateTime today;
  final VoidCallback onTap;
  final VoidCallback onForget;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final detail = [
      if (passkey.detail.isNotEmpty) passkey.detail,
      if (passkey.admin) 'admin',
      if (passkey.lastUsed != null) usedOn(passkey.lastUsed!, today),
    ].join(' · ');
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 10, 4, 10),
        child: Row(
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text.rich(
                    titleSpan(
                      passkey.title,
                      GoogleFonts.cinzel(
                        color: colors.textPrimary,
                        fontSize: 18,
                        fontWeight: FontWeight.w500,
                      ),
                    ),
                  ),
                  if (detail.isNotEmpty) ...[
                    const SizedBox(height: 2),
                    Text(
                      detail,
                      style: GoogleFonts.sourceSans3(
                        color: colors.textTertiary,
                        fontSize: 12,
                        letterSpacing: 0.4,
                      ),
                    ),
                  ],
                ],
              ),
            ),
            IconButton(
              tooltip: 'Remove from this list',
              icon: Icon(Icons.close, size: 18, color: colors.textTertiary),
              onPressed: onForget,
            ),
          ],
        ),
      ),
    );
  }
}

/// [title] in [style], with each "→" in Source Sans 3. Cinzel has no
/// arrow, and on web a glyph missing from the font waits for a fallback font
/// to download: "Aina Kaarnisto → Kaisa" showed an empty box in its place.
@visibleForTesting
TextSpan titleSpan(String title, TextStyle style) {
  final parts = title.split('→');
  final arrow = GoogleFonts.sourceSans3(
    color: style.color,
    fontSize: style.fontSize,
  );
  return TextSpan(
    style: style,
    children: [
      for (var i = 0; i < parts.length; i++) ...[
        if (i > 0) TextSpan(text: '→', style: arrow),
        if (parts[i].isNotEmpty) TextSpan(text: parts[i]),
      ],
    ],
  );
}

const _months = [
  'Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', //
  'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec',
];

/// "used today", "used yesterday", or "used 14 Nov", in local time.
String usedOn(DateTime when, DateTime today) {
  final day = DateUtils.dateOnly(when.toLocal());
  final now = DateUtils.dateOnly(today.toLocal());
  // Rounded: a day across a clock change is 23 or 25 hours.
  final ago = (now.difference(day).inHours / 24).round();
  if (ago <= 0) return 'used today';
  if (ago == 1) return 'used yesterday';
  return 'used ${day.day} ${_months[day.month - 1]}';
}
