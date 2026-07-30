import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'screen/donor_screen.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(const ProviderScope(child: KodamaDonorApp()));
}

class KodamaDonorApp extends StatelessWidget {
  const KodamaDonorApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Kodama — Donor',
      theme: AenimaTheme.dark,
      darkTheme: AenimaTheme.dark,
      // Pinned to dark: the living bonsai is a night/candlelight register
      // (see the redesign plan), and pinning it also guarantees the native
      // splash screen's solid deepNavy hands off to an identical first
      // Flutter frame regardless of the device's system theme.
      themeMode: ThemeMode.dark,
      home: const DonorScreen(),
    );
  }
}
