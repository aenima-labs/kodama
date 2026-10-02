import 'dart:async';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:kodama_core/ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../service/backend_profile_service.dart';
import '../service/handoff_service.dart';
import '../service/session_token_store.dart';
import '../service/web_runtime.dart';

/// Hosted-web login: mint a handoff, show a QR for the donor app to scan,
/// poll until the phone completes pairing.
class WebLoginScreen extends ConsumerStatefulWidget {
  const WebLoginScreen({super.key});

  @override
  ConsumerState<WebLoginScreen> createState() => _WebLoginScreenState();
}

class _WebLoginScreenState extends ConsumerState<WebLoginScreen> {
  HandoffStart? _handoff;
  String? _error;
  Timer? _poll;

  @override
  void initState() {
    super.initState();
    _begin();
  }

  @override
  void dispose() {
    _poll?.cancel();
    super.dispose();
  }

  Future<String> _apiBase() async {
    final backend = await const BackendProfileStore().selected();
    if (backend.kind == BackendKind.fixed && backend.baseUrl.isNotEmpty) {
      return backend.baseUrl;
    }
    return hostedApiBaseUrl;
  }

  Future<void> _begin() async {
    setState(() {
      _error = null;
      _handoff = null;
    });
    try {
      final api = await _apiBase();
      final start = await HandoffService(baseUrl: api).start();
      if (!mounted) return;
      setState(() => _handoff = start);
      _poll?.cancel();
      _poll = Timer.periodic(
        const Duration(seconds: 2),
        (_) => _tick(api, start.id),
      );
    } catch (e) {
      if (!mounted) return;
      setState(() => _error = e.toString());
    }
  }

  Future<void> _tick(String api, String id) async {
    try {
      final poll = await HandoffService(baseUrl: api).poll(id);
      if (poll.status == 'expired' || poll.status == 'missing') {
        _poll?.cancel();
        if (mounted) setState(() => _error = 'Code expired. Start again.');
        return;
      }
      if (poll.status == 'completed' &&
          poll.token != null &&
          poll.token!.isNotEmpty) {
        _poll?.cancel();
        await ref.read(sessionTokenProvider.notifier).setToken(poll.token!);
        if (mounted) context.go('/');
      }
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final payload = _handoff == null ? null : handoffQrPayload(_handoff!.code);

    return Scaffold(
      backgroundColor: Colors.transparent,
      body: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  'Sign in with the Kodama app',
                  style: context.aText.titleMedium,
                  textAlign: TextAlign.center,
                ),
                const SizedBox(height: 12),
                Text(
                  'Open Kodama on your phone and scan this code to authorize this browser.',
                  style: context.aText.bodySmall?.copyWith(
                    color: colors.textTertiary,
                  ),
                  textAlign: TextAlign.center,
                ),
                const SizedBox(height: 24),
                if (_error != null) ...[
                  Text(
                    _error!,
                    style: TextStyle(color: colors.error),
                    textAlign: TextAlign.center,
                  ),
                  const SizedBox(height: 12),
                  AButton(label: 'Try again', onPressed: _begin),
                ] else if (payload == null)
                  const KodamaLoadingView()
                else ...[
                  ColoredBox(
                    color: Colors.white,
                    child: QrImageView(data: payload, size: 240),
                  ),
                  const SizedBox(height: 16),
                  Text(
                    _handoff!.code,
                    style: context.aText.titleSmall?.copyWith(letterSpacing: 4),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
