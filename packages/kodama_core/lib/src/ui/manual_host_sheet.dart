import 'package:flutter/material.dart';

/// Asks for a server address when mDNS discovery fails — e.g. a network that
/// blocks multicast. Calls [onConnect] with the typed host and pops itself.
Future<void> showManualHostSheet(
  BuildContext context, {
  required ValueChanged<String> onConnect,
}) {
  return showModalBottomSheet<void>(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    builder: (_) => ManualHostSheet(onConnect: onConnect),
  );
}

/// Owns its own [TextEditingController] and disposes it in [State.dispose],
/// which only ever runs after this sheet is fully unmounted — unlike
/// disposing manually right after the `showModalBottomSheet` future
/// resolves, which can race the sheet's exit animation.
class ManualHostSheet extends StatefulWidget {
  const ManualHostSheet({super.key, required this.onConnect});

  final ValueChanged<String> onConnect;

  @override
  State<ManualHostSheet> createState() => _ManualHostSheetState();
}

class _ManualHostSheetState extends State<ManualHostSheet> {
  final _controller = TextEditingController();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _submit() {
    final host = _controller.text.trim();
    if (host.isEmpty) return;
    Navigator.of(context).pop();
    widget.onConnect(host);
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.only(
          left: 16,
          right: 16,
          top: 8,
          bottom: 16 + MediaQuery.of(context).viewInsets.bottom,
        ),
        child: Row(
          children: [
            Expanded(
              child: TextField(
                controller: _controller,
                autofocus: true,
                decoration: const InputDecoration(hintText: '192.168.1.5'),
                keyboardType: TextInputType.url,
                onSubmitted: (_) => _submit(),
              ),
            ),
            const SizedBox(width: 8),
            IconButton.filled(
              icon: const Icon(Icons.arrow_forward),
              onPressed: _submit,
            ),
          ],
        ),
      ),
    );
  }
}
