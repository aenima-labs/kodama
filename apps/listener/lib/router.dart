import 'package:aenima_brand/aenima_brand.dart';
import 'package:app_links/app_links.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

import 'screen/session_screen.dart';

final rootNavigatorKey = GlobalKey<NavigatorState>();

GoRouter createListenerRouter({
  required ProviderContainer container,
  Listenable? refreshListenable,
}) {
  return GoRouter(
    navigatorKey: rootNavigatorKey,
    observers: [popupRouteObserver],
    initialLocation: '/',
    refreshListenable: refreshListenable,
    // The lock at / is the login: holding the tree asks for the passkey
    // (see ListenerGateNotifier), as in the donor app. Only a desk
    // enrollment link goes elsewhere first.
    redirect: (context, state) {
      final loc = state.matchedLocation;
      final enroll = state.uri.queryParameters['enroll'];
      if (enroll != null && enroll.isNotEmpty && loc != '/enroll') {
        return Uri(
          path: '/enroll',
          queryParameters: {'code': enroll},
        ).toString();
      }
      return null;
    },
    routes: [
      GoRoute(path: '/', builder: (context, state) => const SessionScreen()),
      // Old bookmarks and the deck's links still say /login.
      GoRoute(path: '/login', redirect: (context, state) => '/'),
      GoRoute(
        path: '/enroll',
        builder: (context, state) => EnrollPasskeyScreen(
          code: state.uri.queryParameters['code'] ?? '',
          onSignedIn: () => context.go('/'),
        ),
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
    ],
  );
}

/// Universal Links and the kodama-listener scheme, on a phone.
void bindAppLinks(GoRouter router) {
  if (kIsWeb) return;
  final links = AppLinks();
  links.uriLinkStream.listen((uri) {
    final code = parseHandoffCode(uri);
    if (code != null && code.isNotEmpty) {
      router.go('/l/handoff/$code');
    }
  });
}

class KodamaListenerApp extends ConsumerStatefulWidget {
  const KodamaListenerApp({super.key});

  @override
  ConsumerState<KodamaListenerApp> createState() => _KodamaListenerAppState();
}

class _KodamaListenerAppState extends ConsumerState<KodamaListenerApp> {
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
    final router = createListenerRouter(
      container: ProviderScope.containerOf(context),
      refreshListenable: _sessionTick,
    );
    bindAppLinks(router);
    _router = router;
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp.router(
      title: 'Kodama',
      debugShowCheckedModeBanner: false,
      theme: AenimaTheme.dark,
      darkTheme: AenimaTheme.dark,
      themeMode: ThemeMode.dark,
      routerConfig: _router!,
      builder: (context, child) => KodamaPaper(
        child: ScreenScale(
          child: SessionListenOverlay(child: child ?? const SizedBox.shrink()),
        ),
      ),
    );
  }
}
