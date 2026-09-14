import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import 'generated/config.dart';
import 'navigate.dart' as nav;
import 'pages/catalog_page.dart';
import 'pages/sign_in_page.dart';
import 'platform_api.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(const KodamaPlatformApp());
}

/// Process-wide API client. The web build talks to its own origin with the
/// session cookie; desktop/iOS dev builds use the admin token from config.
final PlatformApi api = PlatformApi(
  baseUrl: PlatformConfig.platformBaseUrl,
  bearerToken: PlatformConfig.adminToken,
);

class KodamaPlatformApp extends StatelessWidget {
  const KodamaPlatformApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Kodama platform',
      theme: AenimaTheme.dark,
      darkTheme: AenimaTheme.dark,
      themeMode: ThemeMode.dark,
      home: const SignInGate(),
    );
  }
}

/// Shows the catalog when `/v1/me` resolves, the sign-in page on 401.
class SignInGate extends StatefulWidget {
  const SignInGate({super.key});

  @override
  State<SignInGate> createState() => _SignInGateState();
}

class _SignInGateState extends State<SignInGate> {
  late Future<Operator> _me = api.me();

  void _retry() => setState(() => _me = api.me());

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<Operator>(
      future: _me,
      builder: (context, snap) {
        if (snap.connectionState != ConnectionState.done) {
          return const Scaffold(body: Center(child: CircularProgressIndicator()));
        }
        if (snap.hasError) {
          final err = snap.error;
          if (err is PlatformApiException && (err.status == 401 || err.status == 403)) {
            return SignInPage(
              message: err.status == 403 ? err.message : null,
              onSignIn: () => nav.redirectTo(api.signInUrl(nav.canRedirect ? nav.currentLocation : '/')),
              canRedirect: nav.canRedirect,
              onRetry: _retry,
            );
          }
          return Scaffold(
            body: AEmptyState(
              icon: Icons.cloud_off,
              message: 'Platform unreachable: $err',
              isError: true,
              actionLabel: 'Retry',
              onAction: _retry,
            ),
          );
        }
        return CatalogPage(
          operator: snap.data!,
          onSignOut: () async {
            await api.logout();
            _retry();
          },
        );
      },
    );
  }
}
