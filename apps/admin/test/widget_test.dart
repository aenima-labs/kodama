import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_admin/pages/sign_in_page.dart';
import 'package:kodama_admin/platform_api.dart';
import 'package:kodama_admin/widgets.dart';

void main() {
  testWidgets('sign-in page names the platform and allowed domains', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: SignInPage(onSignIn: () {}, onRetry: () {}, canRedirect: true),
    ));
    expect(find.text('Kodama platform'), findsOneWidget);
    expect(find.textContaining('Google primary'), findsOneWidget);
    expect(find.textContaining('@kodama.house'), findsOneWidget);
    expect(find.textContaining('send-as aliases'), findsOneWidget);
    expect(find.text('Sign in with Google'), findsOneWidget);
  });

  testWidgets('status badge renders the status text', (tester) async {
    await tester.pumpWidget(const MaterialApp(home: Scaffold(body: StatusBadge(status: 'active'))));
    expect(find.text('active'), findsOneWidget);
  });

  test('models decode platform JSON', () {
    final run = EvalRun.fromJson({
      'id': 'r1',
      'presence_id': 'p1',
      'pack_id': 'grounding',
      'case_ids': ['a', 'b'],
      'status': 'failed',
      'n_pass': 1,
      'n_cases': 2,
      'created_at': '2026-09-14T10:00:00Z',
    });
    expect(run.isDone, isTrue);
    expect(run.caseIds, ['a', 'b']);
    expect(run.createdAt, isNotNull);

    final cmp = RunComparison.fromJson({
      'a': {'id': 'r1', 'pack_id': 'grounding', 'status': 'failed'},
      'b': {'id': 'r2', 'pack_id': 'grounding', 'status': 'passed'},
      'cases': [
        {'case_id': 'c1', 'change': 'fixed', 'passed_a': false, 'passed_b': true, 'new_failures': [], 'resolved_failures': ['x']},
      ],
      'summary': {'fixed': 1, 'regressed': 0, 'same': 0, 'only_a': 0, 'only_b': 0},
    });
    expect(cmp.cases.single.change, 'fixed');
    expect(cmp.summary['fixed'], 1);
  });
}
