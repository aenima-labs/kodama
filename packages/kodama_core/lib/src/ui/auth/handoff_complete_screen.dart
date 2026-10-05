import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../client/auth/handoff_service.dart';
import '../../client/auth/session_token_store.dart';
import '../../client/backend/backend_profile.dart';
import '../../client/session/session_notifier.dart';
import '../mark/kodama_loading_view.dart';

/// Approves a browser that showed a pairing code, after the person holding
/// the phone confirms it. Completing runs against this device's own token,
/// so the browser is signed in as the same role.
class HandoffCompleteScreen extends ConsumerStatefulWidget {
  const HandoffCompleteScreen({
    super.key,
    required this.code,
    required this.onFinished,
  });

  final String code;
  final VoidCallback onFinished;

  @override
  ConsumerState<HandoffCompleteScreen> createState() =>
      _HandoffCompleteScreenState();
}

class _HandoffCompleteScreenState extends ConsumerState<HandoffCompleteScreen> {
  String? _error;
  bool _busy = false;
  bool _done = false;
  bool _asked = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_asked) return;
    _asked = true;
    WidgetsBinding.instance.addPostFrameCallback((_) => _ask());
  }

  Future<void> _ask() async {
    final colors = context.aColors;
    final agreed = await showDialog<bool>(
      context: context,
      barrierDismissible: false,
      builder: (context) => AlertDialog(
        title: const Text('Sign in this browser?'),
        content: Text(
          'A browser is asking to sign in as you. Only continue if you just opened that page yourself.',
          style: TextStyle(color: colors.textSecondary),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: const Text('Cancel'),
          ),
          TextButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: const Text('Sign in'),
          ),
        ],
      ),
    );
    if (!mounted) return;
    if (agreed != true) {
      widget.onFinished();
      return;
    }
    await _complete();
  }

  Future<({String api, String token})> _credentials() async {
    final sess = ref.read(sessionProvider);
    final backend =
        sess.selectedBackend ?? await const BackendProfileStore().selected();
    final token = resolvedBearerToken(backend, ref.read(sessionTokenProvider));
    final api = backend.kind == BackendKind.fixed && backend.baseUrl.isNotEmpty
        ? backend.baseUrl
        : (sess.apiUrl ?? hostedApiBaseUrl);
    return (api: api, token: token);
  }

  Future<void> _complete() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final creds = await _credentials();
      if (creds.token.isEmpty) {
        throw Exception('This device has no token to authorize a browser.');
      }
      await HandoffService(
        baseUrl: creds.api,
      ).complete(code: widget.code, bearerToken: creds.token);
      if (!mounted) return;
      setState(() {
        _busy = false;
        _done = true;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = e.toString();
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return Scaffold(
      backgroundColor: Colors.transparent,
      appBar: AppBar(title: const Text('Pair browser')),
      body: Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: _busy
              ? const KodamaLoadingView()
              : Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(
                      _error == null
                          ? Icons.check_circle_outline
                          : Icons.error_outline,
                      size: 48,
                      color: _error == null ? colors.accent : colors.error,
                    ),
                    const SizedBox(height: 16),
                    Text(
                      _done
                          ? 'This browser is signed in. You can return to it.'
                          : (_error ?? 'Waiting to confirm.'),
                      textAlign: TextAlign.center,
                    ),
                    const SizedBox(height: 16),
                    AButton(label: 'Back', onPressed: widget.onFinished),
                    if (_error != null) ...[
                      const SizedBox(height: 8),
                      AButton(label: 'Retry', onPressed: _complete),
                    ],
                  ],
                ),
        ),
      ),
    );
  }
}
