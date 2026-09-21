import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:kodama_donor/screen/memorome/memorome_reader_screen.dart';
import 'package:kodama_donor/service/memorome_service.dart';

MemoromeFileEntry _file(String path) => MemoromeFileEntry(
  path: path,
  section: path.startsWith('raw/') ? 'raw' : 'compiled',
  sizeBytes: 100,
  modified: DateTime.utc(2025, 1, 1),
);

const _index = '''
# Index

See [Aino](entities/aino-karvonen.md) for family.
''';

const _aino = '''
---
title: Aino Karvonen
tags: [entity, person]
links:
  - to: compiled/events/meeting-aino.md
    kind: involves
updated: 2025-01-01
---

# Aino Karvonen

Elias's wife.
''';

const _meeting = '''
---
title: Meeting Aino
tags: [event]
---

# Meeting Aino

They met.
''';

Widget _wrap(MemoromeService service, MemoromeFileEntry initial) {
  return MaterialApp(
    theme: AenimaTheme.dark,
    home: MemoromeReaderScreen(
      memoromeService: service,
      allFiles: [
        _file('compiled/index.md'),
        _file('compiled/entities/aino-karvonen.md'),
        _file('compiled/events/meeting-aino.md'),
      ],
      initialFile: initial,
    ),
  );
}

MemoromeService _service() {
  final pages = <String, String>{
    'compiled/index.md': _index,
    'compiled/entities/aino-karvonen.md': _aino,
    'compiled/events/meeting-aino.md': _meeting,
  };
  final client = MockClient((request) async {
    final path = request.url.queryParameters['path'] ?? '';
    final body = pages[path];
    if (body == null) return http.Response('missing', 404);
    return http.Response(body, 200);
  });
  return MemoromeService(
    baseUrl: 'http://example.test',
    bearerToken: 'tok',
    presenceSlug: 'donor-elias',
    httpClient: client,
  );
}

void main() {
  testWidgets('tapping an index markdown link loads the target page', (
    tester,
  ) async {
    await tester.pumpWidget(_wrap(_service(), _file('compiled/index.md')));
    await tester.pumpAndSettle();
    expect(find.textContaining('family'), findsWidgets);

    await tester.tap(
      find.byWidgetPredicate((w) => w.runtimeType.toString() == 'LinkButton'),
    );
    await tester.pumpAndSettle();

    expect(find.text('Aino Karvonen'), findsWidgets);
    expect(find.text('See also'), findsOneWidget);
  });

  testWidgets('catalog-style line is a tappable markdown link', (tester) async {
    final catalog = '''
# Index

[Aino](entities/aino-karvonen.md) - Elias's wife
''';
    final client = MockClient((request) async {
      final path = request.url.queryParameters['path'] ?? '';
      if (path == 'compiled/index.md') return http.Response(catalog, 200);
      if (path == 'compiled/entities/aino-karvonen.md') {
        return http.Response(_aino, 200);
      }
      return http.Response('missing', 404);
    });
    final service = MemoromeService(
      baseUrl: 'http://example.test',
      bearerToken: 'tok',
      presenceSlug: 'donor-elias',
      httpClient: client,
    );
    await tester.pumpWidget(_wrap(service, _file('compiled/index.md')));
    await tester.pumpAndSettle();
    expect(
      find.byWidgetPredicate((w) => w.runtimeType.toString() == 'LinkButton'),
      findsOneWidget,
    );
    await tester.tap(
      find.byWidgetPredicate((w) => w.runtimeType.toString() == 'LinkButton'),
    );
    await tester.pumpAndSettle();
    expect(find.text('See also'), findsOneWidget);
  });

  testWidgets('See also from frontmatter navigates to the linked page', (
    tester,
  ) async {
    await tester.pumpWidget(
      _wrap(_service(), _file('compiled/entities/aino-karvonen.md')),
    );
    await tester.pumpAndSettle();
    expect(find.text('See also'), findsOneWidget);

    await tester.tap(find.text('meeting-aino (involves)'));
    await tester.pumpAndSettle();

    expect(find.text('Meeting Aino'), findsWidgets);
  });
}
