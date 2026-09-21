import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_web_plugins/url_strategy.dart';

import 'router.dart';
import 'service/session_token_store.dart';

export 'router.dart' show KodamaDonorApp;

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  // Path URLs so QR / Universal Links at /l/handoff/:code work on hosted web
  // (hash strategy would ignore the path GCS serves as index.html).
  usePathUrlStrategy();
  final container = ProviderContainer();
  await container.read(sessionTokenProvider.notifier).restore();
  runApp(
    UncontrolledProviderScope(
      container: container,
      child: const KodamaDonorApp(),
    ),
  );
}
