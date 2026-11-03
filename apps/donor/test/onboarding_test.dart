import 'dart:async';
import 'dart:convert';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:kodama_donor/screen/onboarding/ask_form_screen.dart';
import 'package:kodama_donor/screen/onboarding/onboarding_status_screen.dart';
import 'package:kodama_donor/screen/onboarding/questionnaire_form_screen.dart';
import 'package:kodama_donor/service/donor_pane.dart';
import 'package:kodama_donor/service/onboarding_service.dart';
import 'package:kodama_donor/ui/donor_pane_shell.dart';

const _statusFixture = {
  'complete': false,
  'section': 'questionnaire',
  'node_id': 'hexaco_form',
  'goal': 'Work through the statements at the donor\'s pace.',
  'graph_version': 1,
  'tasks': [
    {
      'id': 'ask_preferred_name',
      'section': 'introduction',
      'type': 'ask',
      'goal': 'Ask what the donor would like to be called.',
      'state': 'done',
    },
    {
      'id': 'hexaco_intro',
      'section': 'questionnaire',
      'type': 'say',
      'goal': 'Introduce the first sitting.',
      'state': 'done',
      'skippable': true,
    },
    {
      'id': 'hexaco_form',
      'section': 'questionnaire',
      'type': 'form',
      'state': 'active',
      'bank': 'instrument',
      'ref': 'hexaco-pi-r',
      'answered': 12,
      'total': 100,
    },
    {
      'id': 'pvq_form',
      'section': 'questionnaire',
      'type': 'form',
      'state': 'locked',
      'bank': 'instrument',
      'ref': 'pvq-rr',
      'answered': 0,
      'total': 57,
    },
    {
      'id': 'mfq_form',
      'section': 'questionnaire',
      'type': 'form',
      'state': 'locked',
      'bank': 'instrument',
      'ref': 'mfq-30',
      'answered': 0,
      'total': 32,
    },
  ],
  'form': {
    'bank': 'instrument',
    'ref': 'hexaco-pi-r',
    'node_id': 'hexaco_form',
    'answered': 12,
    'total': 100,
  },
};

const _formFixture = {
  'bank': 'instrument',
  'ref': 'hexaco-pi-r',
  'name': 'Session 1',
  'items': [
    {'id': '1', 'text': 'I enjoy being around other people.'},
  ],
  'scale': {
    'min': 1,
    'max': 5,
    'labels': ['strongly disagree', 'strongly agree'],
  },
  'answered': 0,
  'total': 1,
};

OnboardingService _service(http.Client client) => OnboardingService(
  baseUrl: 'http://test',
  bearerToken: 'tok',
  presenceSlug: 'donor-elias',
  httpClient: client,
);

Widget _wrap(Widget child) => ProviderScope(
  child: MaterialApp(theme: AenimaTheme.dark, home: child),
);

void main() {
  group('OnboardingStatus.fromJson', () {
    test('parses the reviewable task list fixture', () {
      final status = OnboardingStatus.fromJson(_statusFixture);
      expect(status.complete, isFalse);
      expect(status.section, 'questionnaire');
      expect(status.nodeId, 'hexaco_form');
      expect(status.tasks, hasLength(5));
      final hexaco = status.tasks.firstWhere((t) => t.ref == 'hexaco-pi-r');
      expect(hexaco.state, 'active');
      expect(hexaco.answered, 12);
      expect(hexaco.total, 100);
      expect(status.form?.ref, 'hexaco-pi-r');
      final ask = status.tasks.firstWhere((t) => t.id == 'ask_preferred_name');
      expect(ask.isAsk, isTrue);
      expect(ask.isForm, isFalse);
      final mfq = status.tasks.firstWhere((t) => t.ref == 'mfq-30');
      expect(mfq.goal, isEmpty);
    });
  });

  group('OnboardingStatusScreen', () {
    testWidgets('renders sessions from the status fixture', (tester) async {
      final client = MockClient((request) async {
        expect(request.headers['Authorization'], 'Bearer tok');
        expect(request.url.path, '/v1/presences/donor-elias/onboarding');
        return http.Response(jsonEncode(_statusFixture), 200);
      });

      await tester.pumpWidget(
        _wrap(OnboardingStatusScreen(service: _service(client))),
      );
      await tester.pump();
      await tester.pump();

      expect(find.text('SELF-PORTRAIT'), findsOneWidget);
      expect(find.text('Self-portrait sessions'), findsOneWidget);
      expect(find.text('Session 1 · traits'), findsOneWidget);
      expect(find.text('12 of 100'), findsOneWidget);
      expect(find.text('Session 2 · more questions'), findsOneWidget);
      expect(find.text('personality test'), findsNothing);
      expect(find.textContaining('moral'), findsNothing);

      // Covered steps keep type-specific marks, not a generic check.
      expect(find.byIcon(Icons.check_circle), findsNothing);
      expect(find.byIcon(Icons.person), findsOneWidget);
      expect(find.byIcon(Icons.auto_stories), findsOneWidget);
      expect(find.byIcon(Icons.radio_button_checked), findsOneWidget);
      expect(find.byIcon(Icons.lock_outline), findsNWidgets(2));
    });

    testWidgets('an answered name step opens to be changed', (tester) async {
      final client = MockClient(
        (request) async => http.Response(jsonEncode(_statusFixture), 200),
      );
      final opened = <String?>[];
      await tester.pumpWidget(
        _wrap(
          OnboardingStatusScreen(
            service: _service(client),
            onOpenAsk: opened.add,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(
        find.byKey(const ValueKey('change-ask_preferred_name')),
        findsOneWidget,
      );
      await tester.tap(find.text('ask preferred name'));
      await tester.pumpAndSettle();
      expect(opened, ['ask_preferred_name']);
    });

    testWidgets('a complete self-portrait still lists every step', (
      tester,
    ) async {
      final complete = {
        ..._statusFixture,
        'complete': true,
        'node_id': '',
        'form': null,
        'tasks': [
          for (final t in _statusFixture['tasks']! as List)
            {...(t as Map<String, dynamic>), 'state': 'done'},
        ],
      };
      final client = MockClient(
        (request) async => http.Response(jsonEncode(complete), 200),
      );
      final opened = <String?>[];
      await tester.pumpWidget(
        _wrap(
          OnboardingStatusScreen(
            service: _service(client),
            onOpenAsk: opened.add,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(
        find.textContaining('Self-portrait sessions are complete'),
        findsOneWidget,
      );
      expect(find.text('Session 1 · traits'), findsOneWidget);
      await tester.tap(find.text('ask preferred name'));
      await tester.pumpAndSettle();
      expect(opened, ['ask_preferred_name']);
    });
  });

  group('QuestionnaireFormScreen', () {
    testWidgets('Likert tap POSTs bank/ref/item_id/response', (tester) async {
      Map<String, dynamic>? posted;
      final client = MockClient((request) async {
        if (request.method == 'GET' &&
            request.url.path.endsWith('/onboarding/form')) {
          return http.Response(jsonEncode(_formFixture), 200);
        }
        if (request.method == 'POST' &&
            request.url.path.endsWith('/onboarding/answer')) {
          posted = jsonDecode(request.body) as Map<String, dynamic>;
          return http.Response(
            jsonEncode({'recorded': true, 'complete': true}),
            200,
          );
        }
        return http.Response(
          'unexpected ${request.method} ${request.url}',
          404,
        );
      });

      await tester.pumpWidget(
        _wrap(QuestionnaireFormScreen(service: _service(client))),
      );
      await tester.pump();
      await tester.pump();

      expect(find.text('I enjoy being around other people.'), findsOneWidget);
      // The Likert row is now a slider (ALikertSlider) rather than 5 tap
      // targets; tapping its center snaps the thumb to the middle division
      // of a 1..5 scale, i.e. value 3.
      await tester.tap(find.byType(Slider));
      await tester.pumpAndSettle();

      expect(posted, {
        'bank': 'instrument',
        'ref': 'hexaco-pi-r',
        'item_id': '1',
        'response': '3',
      });
    });

    testWidgets('scoring eases the card into the answered list', (
      tester,
    ) async {
      await tester.binding.setSurfaceSize(const Size(800, 1600));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      var gets = 0;
      final client = MockClient((request) async {
        if (request.method == 'GET' &&
            request.url.path.endsWith('/onboarding/form')) {
          gets++;
          final items = gets == 1
              ? [
                  {'id': '1', 'text': 'I enjoy being around other people.'},
                  {'id': '2', 'text': 'I prefer quiet evenings.'},
                ]
              : [
                  {
                    'id': '1',
                    'text': 'I enjoy being around other people.',
                    'response': '3',
                  },
                  {'id': '2', 'text': 'I prefer quiet evenings.'},
                ];
          return http.Response(
            jsonEncode({
              'bank': 'instrument',
              'ref': 'hexaco-pi-r',
              'name': 'Session 1',
              'items': items,
              'scale': {
                'min': 1,
                'max': 5,
                'labels': ['strongly disagree', 'strongly agree'],
              },
              'answered': gets == 1 ? 0 : 1,
              'total': 2,
            }),
            200,
          );
        }
        if (request.method == 'POST' &&
            request.url.path.endsWith('/onboarding/answer')) {
          return http.Response(
            jsonEncode({'recorded': true, 'complete': false}),
            200,
          );
        }
        return http.Response(
          'unexpected ${request.method} ${request.url}',
          404,
        );
      });

      await tester.pumpWidget(
        _wrap(QuestionnaireFormScreen(service: _service(client))),
      );
      await tester.pump();
      await tester.pump();

      expect(find.text('I prefer quiet evenings.'), findsNothing);
      final cardHeight = tester.getSize(find.byKey(const ValueKey('1'))).height;

      await tester.tap(find.byType(Slider));
      // Flush the save, then sample the fold. The scored slot should only
      // shrink (the row crossfades inside it), and the tail of the list
      // should stay put instead of jumping ahead of the new height.
      await tester.pump();
      var previousHeight = cardHeight;
      double? midHeight;
      double? enteringHeight;
      for (var step = 0; step < 6; step++) {
        await tester.pump(const Duration(milliseconds: 70));
        final height = tester.getSize(find.byKey(const ValueKey('1'))).height;
        expect(height, lessThanOrEqualTo(previousHeight + 0.5));
        previousHeight = height;
        if (step == 4) {
          midHeight = height;
          enteringHeight = tester
              .getSize(find.byKey(const ValueKey('2')))
              .height;
        }
        final position = tester
            .state<ScrollableState>(find.byType(Scrollable))
            .position;
        expect(
          position.pixels,
          lessThanOrEqualTo(position.maxScrollExtent + 0.5),
        );
      }

      await tester.pumpAndSettle();

      final rowHeight = tester.getSize(find.byKey(const ValueKey('1'))).height;
      final fullHeight = tester.getSize(find.byKey(const ValueKey('2'))).height;
      expect(rowHeight, lessThan(cardHeight - 1));
      expect(midHeight!, lessThan(cardHeight - 1));
      expect(midHeight, greaterThan(rowHeight + 1));
      expect(enteringHeight!, greaterThan(0));
      expect(enteringHeight, lessThan(fullHeight - 1));
      expect(find.text('3 / 5'), findsOneWidget);
      expect(find.text('I prefer quiet evenings.'), findsOneWidget);
      expect(find.text('1 / 2'), findsOneWidget);
    });

    testWidgets('unmounting before load completes does not throw', (
      tester,
    ) async {
      final client = MockClient((request) => Completer<http.Response>().future);
      await tester.pumpWidget(
        _wrap(QuestionnaireFormScreen(service: _service(client))),
      );
      await tester.pumpWidget(_wrap(const SizedBox.shrink()));
      await tester.pump();
    });
  });

  group('AskFormScreen', () {
    testWidgets('Save POSTs facts map', (tester) async {
      Map<String, dynamic>? posted;
      final client = MockClient((request) async {
        if (request.method == 'GET' &&
            request.url.path.endsWith('/onboarding/ask')) {
          return http.Response(
            jsonEncode({
              'node_id': 'ask_preferred_name',
              'goal': 'What should we call you?',
              'fields': [
                {
                  'key': 'preferred_name',
                  'type': 'string',
                  'required': true,
                  'label': 'What should we call you?',
                },
                {
                  'key': 'pronouns',
                  'type': 'string',
                  'required': false,
                  'label': 'Pronouns',
                },
              ],
            }),
            200,
          );
        }
        if (request.method == 'POST' &&
            request.url.path.endsWith('/onboarding/facts')) {
          posted = jsonDecode(request.body) as Map<String, dynamic>;
          return http.Response(
            jsonEncode({
              'recorded': true,
              'status': {
                'complete': false,
                'section': 'introduction',
                'node_id': 'explain_kodama',
                'graph_version': 1,
                'tasks': [],
              },
            }),
            200,
          );
        }
        return http.Response(
          'unexpected ${request.method} ${request.url}',
          404,
        );
      });

      await tester.pumpWidget(_wrap(AskFormScreen(service: _service(client))));
      await tester.pump();
      await tester.pump();

      expect(find.text('What should we call you? *'), findsOneWidget);
      await tester.enterText(find.byType(TextField).first, 'Anton');
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();

      expect(posted, {
        'facts': {'preferred_name': 'Anton'},
      });
    });
  });

  group('AskFormScreen revisiting', () {
    testWidgets('changes an answered name and clears pronouns', (tester) async {
      Uri? fetched;
      Map<String, dynamic>? posted;
      var completed = false;
      final client = MockClient((request) async {
        if (request.method == 'GET') {
          fetched = request.url;
          return http.Response(
            jsonEncode({
              'node_id': 'ask_preferred_name',
              'fields': [
                {
                  'key': 'preferred_name',
                  'type': 'string',
                  'required': true,
                  'value': 'Anton',
                  'label': 'What should we call you?',
                },
                {
                  'key': 'pronouns',
                  'type': 'string',
                  'required': false,
                  'value': 'he/him',
                  'label': 'Pronouns',
                },
              ],
            }),
            200,
          );
        }
        posted = jsonDecode(request.body) as Map<String, dynamic>;
        return http.Response(
          jsonEncode({
            'recorded': true,
            'status': {'complete': true, 'graph_version': 1, 'tasks': []},
          }),
          200,
        );
      });

      await tester.pumpWidget(
        _wrap(
          AskFormScreen(
            service: _service(client),
            nodeId: 'ask_preferred_name',
            onComplete: () => completed = true,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(fetched?.queryParameters['node_id'], 'ask_preferred_name');
      expect(find.text('YOUR NAME'), findsOneWidget);
      expect(find.text('Anton'), findsOneWidget);
      await tester.enterText(find.byType(TextField).first, 'Toni');
      await tester.enterText(find.byType(TextField).last, '');
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();

      expect(posted, {
        'facts': {'preferred_name': 'Toni', 'pronouns': ''},
        'node_id': 'ask_preferred_name',
      });
      expect(completed, isTrue);
    });
  });

  group('DonorPaneNotifier', () {
    test('keeps a revisited ask step open when no ask is current', () {
      final container = ProviderContainer();
      addTearDown(container.dispose);
      final notifier = container.read(donorPaneProvider.notifier);

      notifier.openAsk(nodeId: 'ask_preferred_name');
      notifier.ensureAvailable(formCurrent: false, askCurrent: false);
      expect(container.read(donorPaneProvider).pane, DonorPane.ask);
      expect(container.read(donorPaneProvider).askNodeId, 'ask_preferred_name');

      notifier.openAsk();
      notifier.ensureAvailable(formCurrent: false, askCurrent: false);
      expect(container.read(donorPaneProvider).pane, DonorPane.selfPortrait);
    });
  });

  group('DonorPaneShell onboarding', () {
    const formProgress = OnboardingProgress(
      complete: false,
      nodeId: 'hexaco_form',
      nodeType: 'form',
      ref: 'hexaco-pi-r',
    );

    http.Client statusAndFormClient() => MockClient((request) async {
      if (request.url.path.endsWith('/onboarding')) {
        return http.Response(jsonEncode(_statusFixture), 200);
      }
      if (request.url.path.endsWith('/onboarding/form')) {
        return http.Response(jsonEncode(_formFixture), 200);
      }
      return http.Response('unexpected ${request.method} ${request.url}', 404);
    });

    Future<void> pumpFormPane(WidgetTester tester) async {
      await tester.pumpWidget(
        _wrap(
          DonorPaneShell(
            presence: const SizedBox.shrink(),
            onboardingService: _service(statusAndFormClient()),
            liveProgress: formProgress,
          ),
        ),
      );
      await tester.pumpAndSettle();
      ProviderScope.containerOf(
        tester.element(find.byType(DonorPaneShell)),
      ).read(donorPaneProvider.notifier).showForProgress(formProgress);
      await tester.pumpAndSettle();
    }

    testWidgets('showForProgress lands on the questionnaire, not Overview', (
      tester,
    ) async {
      await pumpFormPane(tester);

      expect(find.text('I enjoy being around other people.'), findsOneWidget);
      expect(find.text('Self-portrait sessions'), findsNothing);

      await tester.tap(find.byTooltip('Pages'));
      await tester.pumpAndSettle();
      expect(find.byTooltip('Self-portrait'), findsOneWidget);
      expect(find.byTooltip('Questionnaire'), findsOneWidget);
      expect(find.byTooltip('Details'), findsNothing);
    });

    testWidgets(
      'Self-portrait rail tab switches in place without a Close control',
      (tester) async {
        await pumpFormPane(tester);
        expect(find.text('I enjoy being around other people.'), findsOneWidget);

        await tester.tap(find.byTooltip('Pages'));
        await tester.pumpAndSettle();
        await tester.tap(find.byTooltip('Self-portrait'));
        await tester.pumpAndSettle();

        expect(find.text('Self-portrait sessions'), findsOneWidget);
        expect(find.text('Session 1 · traits'), findsOneWidget);
        expect(find.byTooltip('Close'), findsNothing);
      },
    );
  });
}
