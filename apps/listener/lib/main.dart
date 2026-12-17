import 'package:flutter/foundation.dart' show defaultTargetPlatform, kIsWeb;
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_web_plugins/url_strategy.dart';
import 'package:kodama_core/client.dart';

import 'generated/config.dart';
import 'router.dart';
import 'service/listener_gate.dart';

export 'router.dart' show KodamaListenerApp;

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  // Safari plays speech only after a tap; listen for it from the start.
  installWebAudioUnlock();
  KodamaClient.app = 'listener';
  KodamaClient.version = '1.1.0+3';
  KodamaClient.platform = kIsWeb
      ? 'web'
      : defaultTargetPlatform.name.toLowerCase();
  KodamaConfig.install(kodamaConfig);
  // Path URLs so a pairing link at /l/handoff/:code survives the host
  // rewriting every path to index.html.
  usePathUrlStrategy();
  final container = ProviderContainer();
  final tokens = container.read(sessionTokenProvider.notifier);
  final backend = await const BackendProfileStore().selected();
  // Hosted kodama-api scales to zero: start it while the lock screen shows.
  wakeBackend(backend);
  if (listenerUnlockMethod(backend) == UnlockMethod.passkey) {
    // Every start is locked, and the unlock signs in afresh: a sign-in left
    // over from a closed tab must not outlive the lock.
    await tokens.signOut();
  } else {
    await tokens.restore();
  }
  runApp(
    UncontrolledProviderScope(
      container: container,
      child: const KodamaListenerApp(),
    ),
  );
}
