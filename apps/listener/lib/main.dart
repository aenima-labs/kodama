import 'package:flutter/foundation.dart' show defaultTargetPlatform, kIsWeb;
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_web_plugins/url_strategy.dart';
import 'package:kodama_core/client.dart';

import 'generated/config.dart';
import 'router.dart';

export 'router.dart' show KodamaListenerApp;

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  KodamaClient.app = 'listener';
  KodamaClient.version = '1.1.0+3';
  KodamaClient.platform = kIsWeb ? 'web' : defaultTargetPlatform.name.toLowerCase();
  KodamaConfig.install(kodamaConfig);
  // Path URLs so a pairing link at /l/handoff/:code survives the host
  // rewriting every path to index.html.
  usePathUrlStrategy();
  final container = ProviderContainer();
  await container.read(sessionTokenProvider.notifier).restore();
  runApp(
    UncontrolledProviderScope(
      container: container,
      child: const KodamaListenerApp(),
    ),
  );
}
