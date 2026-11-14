import 'package:aenima_brand/aenima_brand.dart';
import 'package:app_links/app_links.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

import 'screen/donor_screen.dart';
import 'screen/model_settings_screen.dart';
import 'service/model_settings_service.dart';
import 'ui/global_session_overlay.dart';

/// The root navigator, exposed so widgets outside the routed subtree (e.g.
/// [GlobalSessionOverlay], which wraps the whole [Router] via
/// `MaterialApp.router`'s `builder` and therefore sits above it) can still
/// push/pop routes imperatively.
final rootNavigatorKey = GlobalKey<NavigatorState>();

GoRouter createDonorRouter({
  required ProviderContainer container,
  Listenable? refreshListenable,
}) {
  return GoRouter(
    navigatorKey: rootNavigatorKey,
    observers: [popupRouteObserver],
    initialLocation: '/',
    refreshListenable: refreshListenable,
    redirect: (context, state) {
      final loc = state.matchedLocation;
      final enroll = parseEnrollCode(state.uri);
      if (enroll != null && loc != '/enroll') return enrollLocation(enroll);
      if (!requiresWebLogin) return null;
      final token = container.read(sessionTokenProvider);
      final loggedIn = token != null && token.isNotEmpty;
      if (loc == '/enroll') return null;
      final isLogin = loc == '/login';
      final isHandoff = loc.startsWith('/l/handoff');
      if (!loggedIn && !isLogin && !isHandoff) return '/login';
      // /login stays open when signed in: a passkey sign-in there replaces
      // whatever token this browser already holds.
      return null;
    },
    routes: [
      GoRoute(path: '/', builder: (context, state) => const DonorScreen()),
      GoRoute(
        path: '/login',
        builder: (context, state) =>
            WebLoginScreen(onSignedIn: () => context.go('/')),
      ),
      GoRoute(
        path: '/enroll',
        builder: (context, state) => EnrollPasskeyScreen(
          code: state.uri.queryParameters['code'] ?? '',
          onSignedIn: () => context.go('/'),
        ),
      ),
      // The platform's enrollment link, which the iOS app claims.
      GoRoute(
        path: '/l/enroll/:code',
        redirect: (context, state) =>
            enrollLocation(state.pathParameters['code'] ?? ''),
      ),
      GoRoute(
        path: '/scan',
        builder: (context, state) => PairBrowserScanScreen(
          onCode: (code) => context.go('/l/handoff/$code'),
        ),
      ),
      GoRoute(
        path: '/l/handoff/:code',
        builder: (context, state) => HandoffCompleteScreen(
          code: state.pathParameters['code'] ?? '',
          onFinished: () => context.go('/'),
        ),
      ),
      GoRoute(
        path: '/settings',
        builder: (context, state) {
          final sess = container.read(sessionProvider);
          final backend = sess.selectedBackend;
          final baseUrl =
              sess.apiUrl ??
              (backend?.kind == BackendKind.fixed ? backend!.baseUrl : null);
          final token = resolvedBearerToken(
            backend,
            container.read(sessionTokenProvider),
          );
          if (baseUrl == null || baseUrl.isEmpty) {
            return const KodamaPageScaffold(
              title: 'Model settings',
              body: AEmptyState(
                icon: Icons.tune,
                message: 'Connect to a backend first.',
              ),
            );
          }
          return ModelSettingsScreen(
            allowLocalModels: backend?.offersLocalModels ?? false,
            optionsService: ModelOptionsService(
              baseUrl: baseUrl,
              bearerToken: token,
            ),
            settingsService: ProfileSettingsService(
              baseUrl: baseUrl,
              bearerToken: token,
              presenceSlug: sess.presenceSlug,
            ),
          );
        },
      ),
    ],
  );
}

/// Listens for Universal Links / custom-scheme URIs: passkey invites and
/// sign-in handoff codes. The stream also delivers the link that launched
/// the app.
void bindAppLinks(GoRouter router) {
  if (kIsWeb) return;
  final links = AppLinks();
  links.uriLinkStream.listen((uri) {
    final enroll = parseEnrollCode(uri);
    if (enroll != null) {
      router.go(enrollLocation(enroll));
      return;
    }
    final code = parseHandoffCode(uri);
    if (code != null && code.isNotEmpty) {
      router.go('/l/handoff/$code');
    }
  });
}

class KodamaDonorApp extends ConsumerStatefulWidget {
  const KodamaDonorApp({super.key});

  @override
  ConsumerState<KodamaDonorApp> createState() => _KodamaDonorAppState();
}

class _KodamaDonorAppState extends ConsumerState<KodamaDonorApp> {
  GoRouter? _router;
  final _sessionTick = ValueNotifier<int>(0);

  @override
  void initState() {
    super.initState();
    ref.listenManual(sessionTokenProvider, (_, __) {
      _sessionTick.value++;
    });
    Future.microtask(() => ref.read(paperModeProvider.notifier).restore());
  }

  @override
  void dispose() {
    _sessionTick.dispose();
    super.dispose();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_router != null) return;
    final router = createDonorRouter(
      container: ProviderScope.containerOf(context),
      refreshListenable: _sessionTick,
    );
    bindAppLinks(router);
    _router = router;
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp.router(
      title: 'Kodama — Donor',
      theme: AenimaTheme.dark,
      darkTheme: AenimaTheme.dark,
      themeMode: ThemeMode.dark,
      routerConfig: _router!,
      builder: (context, child) => KodamaPaper(
        child: GlobalSessionOverlay(child: child ?? const SizedBox.shrink()),
      ),
    );
  }
}
