import 'package:flutter/foundation.dart' show defaultTargetPlatform, kIsWeb;
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_web_plugins/url_strategy.dart';
import 'package:kodama_core/client.dart';

import 'generated/config.dart';
import 'router.dart';

export 'router.dart' show KodamaDonorApp;

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  KodamaClient.app = 'donor';
  KodamaClient.version = '1.3.0+4';
  KodamaClient.platform = kIsWeb ? 'web' : defaultTargetPlatform.name.toLowerCase();
  KodamaConfig.install(kodamaConfig);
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
