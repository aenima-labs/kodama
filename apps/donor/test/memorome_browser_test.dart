import 'dart:convert';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:kodama_donor/screen/memorome/memorome_browser_screen.dart';
import 'package:kodama_donor/service/memorome_service.dart';
import 'package:kodama_donor/service/memorome_tree.dart';

void main() {
  test('buildMemoromeTree skipPrefix avoids double compiled/raw folders', () {
    final entries = [
      MemoromeFileEntry(
        path: 'compiled/entities/mother.md',
        section: 'compiled',
        sizeBytes: 10,
        modified: DateTime.utc(2026, 1, 1),
      ),
    ];
    final nested = buildMemoromeTree(entries);
    expect(nested.single.name, 'compiled');

    final flat = buildMemoromeTree(entries, skipPrefix: 'compiled');
    expect(flat.single.name, 'entities');
    expect(
      flat.single.children.single.entry!.path,
      'compiled/entities/mother.md',
    );
  });

  testWidgets('FAB is only on the Raw side', (tester) async {
    final now = DateTime.now().toUtc().toIso8601String();
    final client = MockClient((req) async {
      if (req.url.path.endsWith('/tree')) {
        return http.Response(
          jsonEncode([
            {
              'path': 'compiled/voice/identity.md',
              'section': 'compiled',
              'size_bytes': 12,
              'modified': now,
            },
            {
              'path': 'raw/transcripts/session-1.md',
              'section': 'raw',
              'size_bytes': 8,
              'modified': now,
            },
          ]),
          200,
        );
      }
      if (req.url.path.endsWith('/media')) {
        return http.Response('[]', 200);
      }
      return http.Response('nope', 404);
    });
    final service = MemoromeService(
      baseUrl: 'http://example.test',
      bearerToken: 'tok',
      presenceSlug: 'donor-ada',
      httpClient: client,
    );

    await tester.pumpWidget(
      MaterialApp(
        theme: AenimaTheme.dark,
        home: MemoromeBrowserScreen(memoromeService: service),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('Compiled'), findsOneWidget);
    expect(find.text('Raw'), findsOneWidget);
    expect(find.text('Add photos or videos'), findsNothing);

    await tester.tap(find.text('Raw'));
    await tester.pumpAndSettle();
    expect(find.text('Add photos or videos'), findsOneWidget);
  });
}
