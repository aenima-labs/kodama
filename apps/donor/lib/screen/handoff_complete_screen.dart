import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:kodama_core/ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../service/backend_profile_service.dart';
import '../service/handoff_service.dart';
import '../service/session_token_store.dart';
import 'donor_screen.dart';

/// Completes a QR / Universal-Link handoff using this device's donor token.
class HandoffCompleteScreen extends ConsumerStatefulWidget {
  final String code;

  const HandoffCompleteScreen({super.key, required this.code});

  @override
  ConsumerState<HandoffCompleteScreen> createState() =>
      _HandoffCompleteScreenState();
}

class _HandoffCompleteScreenState extends ConsumerState<HandoffCompleteScreen> {
  String? _error;
  bool _busy = true;

  @override
  void initState() {
    super.initState();
    Future.microtask(_complete);
  }

  Future<String> _apiBase(DonorSessionState sess) async {
    final backend =
        sess.selectedBackend ?? await const BackendProfileStore().selected();
    if (backend.kind == BackendKind.fixed && backend.baseUrl.isNotEmpty) {
      return backend.baseUrl;
    }
    return sess.apiUrl ?? hostedApiBaseUrl;
  }

  Future<void> _complete() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final sess = ref.read(donorProvider);
      final backend =
          sess.selectedBackend ?? await const BackendProfileStore().selected();
      final token = resolvedBearerToken(
        backend,
        ref.read(sessionTokenProvider),
      );
      if (token.isEmpty) {
        throw Exception(
          'This device has no donor token to authorize a browser.',
        );
      }
      final api = await _apiBase(sess);
      await HandoffService(
        baseUrl: api,
      ).complete(code: widget.code, bearerToken: token);
      if (!mounted) return;
      setState(() => _busy = false);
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
                      _error == null
                          ? 'This browser is signed in. You can return to it.'
                          : _error!,
                      textAlign: TextAlign.center,
                    ),
                    const SizedBox(height: 16),
                    AButton(label: 'Back', onPressed: () => context.go('/')),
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
