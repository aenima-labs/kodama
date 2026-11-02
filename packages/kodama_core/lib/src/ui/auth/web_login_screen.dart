import 'dart:async';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../../client/auth/handoff_links.dart';
import '../../client/auth/handoff_service.dart';
import '../../client/auth/session_token_store.dart';
import '../../client/backend/backend_profile.dart';
import '../../config/kodama_config.dart';
import '../mark/kodama_loading_view.dart';
import 'passkey_sign_in.dart';

/// Hosted-web login: mint a handoff for this app's role, show a QR for the
/// phone app to scan, and poll until the phone approves it.
class WebLoginScreen extends ConsumerStatefulWidget {
  const WebLoginScreen({super.key, required this.onSignedIn});

  final VoidCallback onSignedIn;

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
    _poll?.cancel();
    setState(() {
      _error = null;
      _handoff = null;
    });
    try {
      final api = await _apiBase();
      final start = await HandoffService(
        baseUrl: api,
      ).start(role: KodamaConfig.current.role.wire);
      if (!mounted) return;
      setState(() => _handoff = start);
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
      final decision = decideHandoffPoll(
        await HandoffService(baseUrl: api).poll(id),
      );
      if (!mounted) return;
      switch (decision.action) {
        case HandoffPollAction.waiting:
          return;
        case HandoffPollAction.expired:
          _poll?.cancel();
          setState(() => _error = decision.error);
        case HandoffPollAction.signedIn:
          _poll?.cancel();
          await ref.read(sessionTokenProvider.notifier).setToken(decision.token!);
          if (mounted) widget.onSignedIn();
      }
    } catch (e) {
      // A dropped poll must not hide the code; the next tick retries.
      if (mounted) {
        setState(() => _error ??= null);
      }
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
                PasskeySignInButton(onSignedIn: widget.onSignedIn),
                const SizedBox(height: 32),
                Text(
                  'Or sign in with the Kodama app',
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
                    color: colors.qrSurface,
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
