import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:kodama_core/client.dart';

/// "Tap to hear Kodama" while a reply waits for a tap (Safari and every iOS
/// browser). Any tap on the page unlocks the sound, this one included; the
/// button is there so the listener knows to tap. On 16 Nov 2026 an iPhone
/// in Safari, unlocked by a hold and listening hands-free, never got a tap
/// and stayed silent through the greeting and two replies.
class TapToHearCue extends StatelessWidget {
  const TapToHearCue({super.key});

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<bool>(
      valueListenable: speechWaitingForTap,
      builder: (context, waiting, _) => AnimatedSwitcher(
        duration: const Duration(milliseconds: 200),
        child: waiting
            ? Padding(
                key: const ValueKey('tap-to-hear'),
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: AButton(
                  label: 'Tap to hear Kodama',
                  icon: Icons.volume_up_rounded,
                  size: AButtonSize.large,
                  // The page-wide tap listener does the unlocking.
                  onPressed: () {},
                ),
              )
            : const SizedBox.shrink(),
      ),
    );
  }
}
