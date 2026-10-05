import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import '../../client/auth/handoff_links.dart';
import '../kodama_page_scaffold.dart';

/// In-app QR scanner so a phone can approve a browser without the system
/// Camera app. [onCode] receives the pairing code.
class PairBrowserScanScreen extends StatefulWidget {
  const PairBrowserScanScreen({
    super.key,
    required this.onCode,
    this.showCloseButton = true,
  });

  final ValueChanged<String> onCode;

  /// False when hosted in a pane — leaving is a rail switch, not a pop.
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
      widget.onCode(code);
      return;
    }
  }

  @override
  Widget build(BuildContext context) {
    if (kIsWeb) {
      return KodamaPageScaffold(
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
    return KodamaPageScaffold(
      title: 'Pair a browser',
      showCloseButton: widget.showCloseButton,
      body: Column(
        children: [
          Expanded(child: MobileScanner(onDetect: _onDetect)),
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
