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
      title: 'Kodama — Donate',
      theme: AenimaTheme.light,
      darkTheme: AenimaTheme.dark,
      themeMode: ThemeMode.system,
      home: const DonorScreen(),
    );
  }
}
