import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:kodama_core/client.dart';

/// While mounted (lock / chooser), poll for an NTAG tap and resolve it.
class NfcWakeBinder extends StatefulWidget {
  const NfcWakeBinder({
    super.key,
    required this.enabled,
    required this.baseUrl,
    required this.bearerToken,
    required this.onResolved,
    required this.child,
  });

  final bool enabled;
  final String? baseUrl;
  final String bearerToken;
  final ValueChanged<NfcResolveResult> onResolved;
  final Widget child;

  @override
  State<NfcWakeBinder> createState() => _NfcWakeBinderState();
}

class _NfcWakeBinderState extends State<NfcWakeBinder> {
  var _armed = false;

  @override
  void initState() {
    super.initState();
    _sync();
  }

  @override
  void didUpdateWidget(NfcWakeBinder oldWidget) {
    super.didUpdateWidget(oldWidget);
    _sync();
  }

  @override
  void dispose() {
    _armed = false;
    super.dispose();
  }

  void _sync() {
    final ready =
        widget.enabled &&
        !kIsWeb &&
        (widget.baseUrl ?? '').isNotEmpty &&
        widget.bearerToken.isNotEmpty;
    if (ready && !_armed) {
      _armed = true;
      _loop();
    }
    if (!ready) _armed = false;
  }

  Future<void> _loop() async {
    while (_armed && mounted) {
      try {
        if (!await NfcPad.isAvailable()) {
          _armed = false;
          return;
        }
        final pad = await NfcPad.read();
        if (!_armed || !mounted) return;
        final result = await NfcApi.resolve(
          baseUrl: widget.baseUrl!,
          bearerToken: widget.bearerToken,
          uid: pad.uid,
          publicId: pad.publicId,
        );
        if (!mounted) return;
        widget.onResolved(result);
        _armed = false;
        return;
      } catch (_) {
        if (!_armed || !mounted) return;
        await Future<void>.delayed(const Duration(seconds: 1));
      }
    }
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
