import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import '../service/web_runtime.dart';
import '../ui/kodama_onboarding_scaffold.dart';

/// In-app QR scanner so a donor can pair a browser without using the
/// system Camera app.
class PairBrowserScanScreen extends StatefulWidget {
  const PairBrowserScanScreen({super.key, this.showCloseButton = true});

  /// False when hosted inside [DonorPaneShell] — leaving is a rail switch.
  final bool showCloseButton;

  @override
  State<PairBrowserScanScreen> createState() => _PairBrowserScanScreenState();
}

class _PairBrowserScanScreenState extends State<PairBrowserScanScreen> {
  bool _handled = false;

  void _onDetect(BarcodeCapture capture) {
    if (_handled) return;
    for (final barcode in capture.barcodes) {
      final raw = barcode.rawValue;
      if (raw == null || raw.isEmpty) continue;
      final uri = Uri.tryParse(raw);
      if (uri == null) continue;
      final code = parseHandoffCode(uri);
      if (code == null || code.isEmpty) continue;
      _handled = true;
      context.go('/l/handoff/$code');
      return;
    }
  }

  @override
  Widget build(BuildContext context) {
    if (kIsWeb) {
      return KodamaOnboardingScaffold(
        title: 'Pair a browser',
        showCloseButton: widget.showCloseButton,
        body: const Center(
          child: Padding(
            padding: EdgeInsets.all(24),
            child: Text(
              'Scan the code with the Kodama app on your phone, not in this browser.',
              textAlign: TextAlign.center,
            ),
          ),
        ),
      );
    }
    return KodamaOnboardingScaffold(
      title: 'Pair a browser',
      showCloseButton: widget.showCloseButton,
      body: Column(
        children: [
          Expanded(
            child: MobileScanner(onDetect: _onDetect),
          ),
          Padding(
            padding: const EdgeInsets.all(16),
            child: Text(
              'Point the camera at the code shown in the browser.',
              style: context.aText.bodySmall,
              textAlign: TextAlign.center,
            ),
          ),
        ],
      ),
    );
  }
}
