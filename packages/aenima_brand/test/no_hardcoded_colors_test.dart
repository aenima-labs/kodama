// Guards the style system: color values are defined in one place
// (aenima_brand's primitives, tokens and theme) and every other file in the
// monorepo reads them through the theme.
//
// Run from packages/aenima_brand (as `flutter test` does).
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

/// Where color literals are allowed: the design system's own definitions.
const _definitionDirs = [
  'lib/src/primitives/',
  'lib/src/tokens/',
  'lib/src/theme/',
];

/// Source trees that must read colors from the theme.
final _scanned = <String>[
  'lib',
  '../kodama_core/lib',
  '../kodama_permissions/lib',
  for (final app in ['donor', 'listener']) '../../apps/$app/lib',
];

/// Files that may name [KodamaColors] directly: the paper palette and the
/// painters, which draw in the Kodama register on a paper of their own and
/// have no widget context to ask. Every other widget uses `context.aColors`
/// so it follows the active paper.
const _kodamaColorsAllowed = {
  '../kodama_core/lib/src/ui/paper_theme.dart',
  '../kodama_core/lib/src/ui/presence/presence_drive.dart',
  '../kodama_core/lib/src/ui/presence/styles/ink_enso.dart',
  '../kodama_core/lib/src/ui/mark/stardust_sphere_painter.dart',
};

final _literal = RegExp(
  r'\bColor\(\s*0x'
  r'|\bColor\.from(?:ARGB|RGBO)?\('
  r'|\bColors\.(?!transparent\b)\w+'
  r'|[\x27"]#[0-9A-Fa-f]{6,8}[\x27"]',
);

String _stripComment(String line) {
  final at = line.indexOf('//');
  if (at < 0) return line;
  // Keep `://` inside strings (URLs).
  final before = line.substring(0, at);
  if (before.endsWith(':')) return line;
  return before;
}

Iterable<File> _dartFiles(String root) sync* {
  final dir = Directory(root);
  if (!dir.existsSync()) return;
  for (final entity in dir.listSync(recursive: true)) {
    if (entity is! File || !entity.path.endsWith('.dart')) continue;
    if (entity.path.contains('/generated/')) continue;
    yield entity;
  }
}

bool _isDefinition(String path) =>
    _definitionDirs.any((d) => path == d || path.startsWith(d));

void main() {
  test('the monorepo layout is where the scan expects it', () {
    for (final root in _scanned) {
      expect(Directory(root).existsSync(), isTrue, reason: '$root missing');
    }
  });

  test('no color literals outside the design system definitions', () {
    final offenders = <String>[];
    for (final root in _scanned) {
      for (final file in _dartFiles(root)) {
        final path = file.path;
        if (_isDefinition(path)) continue;
        final lines = file.readAsLinesSync();
        for (var i = 0; i < lines.length; i++) {
          final code = _stripComment(lines[i]);
          if (_literal.hasMatch(code)) {
            offenders.add('$path:${i + 1}: ${lines[i].trim()}');
          }
        }
      }
    }
    expect(
      offenders,
      isEmpty,
      reason:
          'Define the color in aenima_brand (BrandPalette / AenimaColors) and '
          'read it through the theme:\n${offenders.join('\n')}',
    );
  });

  test('widgets and apps reach Kodama colors through the theme', () {
    final offenders = <String>[];
    for (final root in _scanned) {
      for (final file in _dartFiles(root)) {
        final path = file.path;
        if (_isDefinition(path) || _kodamaColorsAllowed.contains(path)) {
          continue;
        }
        final lines = file.readAsLinesSync();
        for (var i = 0; i < lines.length; i++) {
          if (_stripComment(lines[i]).contains('KodamaColors.')) {
            offenders.add('$path:${i + 1}: ${lines[i].trim()}');
          }
        }
      }
    }
    expect(
      offenders,
      isEmpty,
      reason:
          'Use context.aColors (or PaperPalette.of(context)) so the color '
          'follows the active paper:\n${offenders.join('\n')}',
    );
  });

  test('every allow-listed file still needs its allowance', () {
    for (final path in _kodamaColorsAllowed) {
      final file = File(path);
      expect(file.existsSync(), isTrue, reason: '$path was moved or removed');
      expect(
        file.readAsStringSync().contains('KodamaColors.'),
        isTrue,
        reason: '$path no longer uses KodamaColors; drop it from the list',
      );
    }
  });
}
