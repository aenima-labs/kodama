import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'screen/session_screen.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(const ProviderScope(child: KodamaListenerApp()));
}

class KodamaListenerApp extends StatelessWidget {
  const KodamaListenerApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Kodama',
      theme: AenimaTheme.light,
      darkTheme: AenimaTheme.dark,
      themeMode: ThemeMode.system,
      home: const SessionScreen(),
    );
  }
}
