import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../client/auth/passkey_service.dart';
import '../../client/auth/session_token_store.dart';
import '../../client/auth/unlock.dart';
import '../../client/backend/backend_profile.dart';
import '../../config/kodama_config.dart';
import '../mark/kodama_loading_view.dart';
import 'passkey_chooser.dart';

/// The kodama-api that holds this app's passkeys: the selected fixed house,
/// or hosted dev.
Future<String> passkeyApiBase() async {
  final backend = await const BackendProfileStore().selected();
  if (backend.kind == BackendKind.fixed && backend.baseUrl.isNotEmpty) {
    return backend.baseUrl;
  }
  return hostedApiBaseUrl;
}

/// Stores a passkey sign-in: the device token, and the bound presence as the
/// last one opened, so the app goes straight to it without the chooser.
Future<void> applyPasskeySignIn(WidgetRef ref, PasskeySignIn signIn) =>
    storePasskeySignIn(ref.read(sessionTokenProvider.notifier), signIn);

/// [applyPasskeySignIn] for callers holding the token notifier rather than
/// a widget ref.
Future<void> storePasskeySignIn(
  SessionTokenNotifier tokens,
  PasskeySignIn signIn,
) async {
  final role = KodamaConfig.current.role.wire;
  if (signIn.role != role) {
    throw PasskeyException(
      'This passkey is for the ${signIn.role} app, not the $role app.',
    );
  }
  final store = const BackendProfileStore();
  final backend = await store.selected();
  await store.setLastPresence(
    backend.id,
    LastPresence(slug: signIn.presenceSlug, displayName: signIn.presenceName),
  );
  await tokens.setToken(signIn.token);
}

/// "Sign in with a passkey": the browser or password manager offers the
/// passkeys this person holds for kodama.house. When this device has signed
/// in with more than one, the app's own chooser comes first.
class PasskeySignInButton extends ConsumerStatefulWidget {
  const PasskeySignInButton({super.key, required this.onSignedIn});

  final VoidCallback onSignedIn;

  @override
  ConsumerState<PasskeySignInButton> createState() =>
      _PasskeySignInButtonState();
}

class _PasskeySignInButtonState extends ConsumerState<PasskeySignInButton> {
  bool _busy = false;
  String? _error;

  Future<void> _signIn() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final service = PasskeyService(baseUrl: await passkeyApiBase());
      // Opened while the chooser is up, so the passkey can be asked for as
      // soon as one is picked: browsers want that close to the tap.
      final opening = service.beginSignIn()..ignore();
      final credentialId = await pickPasskey(
        service,
        role: KodamaConfig.current.role.wire,
        choose: (known, forget) async {
          if (!mounted) return null;
          return showPasskeyChooser(context, known, forget);
        },
      );
      var login = await opening;
      if (DateTime.now().difference(login.openedAt) >
          PasskeyUnlocker.ceremonyFresh) {
        login = await service.beginSignIn();
      }
      final signIn = await service.finishSignIn(
        login,
        credentialId: credentialId,
      );
      await applyPasskeySignIn(ref, signIn);
      if (mounted) widget.onSignedIn();
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!PasskeyService.supported) return const SizedBox.shrink();
    final colors = context.aColors;
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        AButton(
          label: _busy ? 'Waiting for your passkey…' : 'Sign in with a passkey',
          onPressed: _busy ? null : _signIn,
        ),
        if (_error != null) ...[
          const SizedBox(height: 8),
          Text(
            _error!,
            style: TextStyle(color: colors.error),
            textAlign: TextAlign.center,
          ),
        ],
      ],
    );
  }
}

/// Opened from a platform enrollment link (`/l/enroll/<code>`, or the older
/// `?enroll=<code>`; see [parseEnrollCode]): creates the passkey for the
/// person the invite names, and signs this browser or app in.
class EnrollPasskeyScreen extends ConsumerStatefulWidget {
  const EnrollPasskeyScreen({
    super.key,
    required this.code,
    required this.onSignedIn,
  });

  final String code;
  final VoidCallback onSignedIn;

  @override
  ConsumerState<EnrollPasskeyScreen> createState() =>
      _EnrollPasskeyScreenState();
}

class _EnrollPasskeyScreenState extends ConsumerState<EnrollPasskeyScreen> {
  PasskeyService? _service;
  PasskeyEnrollment? _enrollment;
  String? _error;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _begin();
  }

  Future<void> _begin() async {
    setState(() {
      _error = null;
      _enrollment = null;
    });
    try {
      final service = PasskeyService(baseUrl: await passkeyApiBase());
      final enrollment = await service.beginEnrollment(widget.code);
      if (!mounted) return;
      setState(() {
        _service = service;
        _enrollment = enrollment;
      });
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    }
  }

  // Runs from the button press: browsers only create passkeys on a gesture.
  Future<void> _create() async {
    final service = _service;
    final enrollment = _enrollment;
    if (service == null || enrollment == null) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final signIn = await service.finishEnrollment(enrollment);
      await applyPasskeySignIn(ref, signIn);
      if (mounted) widget.onSignedIn();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _busy = false;
      });
      // A finished or failed ceremony cannot be reused; start a new one.
      await _begin();
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final enrollment = _enrollment;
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
                  'Create your Kodama passkey',
                  style: context.aText.titleMedium,
                  textAlign: TextAlign.center,
                ),
                const SizedBox(height: 12),
                if (enrollment != null)
                  Text(
                    kIsWeb
                        ? 'For ${enrollment.label}. Your browser or password manager keeps it; next time, sign in with it.'
                        : 'For ${enrollment.label}. This device keeps it with your passwords; next time, sign in with it.',
                    style: context.aText.bodySmall?.copyWith(
                      color: colors.textTertiary,
                    ),
                    textAlign: TextAlign.center,
                  ),
                const SizedBox(height: 24),
                if (!PasskeyService.supported)
                  Text(
                    kIsWeb
                        ? 'This browser cannot create passkeys. Open the link in a current Chrome or Safari.'
                        : 'This app cannot create passkeys here. Open the link in Chrome or Safari.',
                    style: TextStyle(color: colors.error),
                    textAlign: TextAlign.center,
                  )
                else if (enrollment == null && _error == null)
                  const KodamaLoadingView()
                else if (enrollment != null)
                  AButton(
                    label: _busy ? 'Creating…' : 'Create passkey',
                    onPressed: _busy ? null : _create,
                  ),
                if (_error != null) ...[
                  const SizedBox(height: 12),
                  Text(
                    _error!,
                    style: TextStyle(color: colors.error),
                    textAlign: TextAlign.center,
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
