import 'dart:convert';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:kodama_donor/service/donor_pane.dart';
import 'package:kodama_donor/service/onboarding_service.dart';
import 'package:kodama_donor/ui/donor_pane_shell.dart';

OnboardingService _service(http.Client client) => OnboardingService(
  baseUrl: 'http://example.test',
  bearerToken: 'tok',
  presenceSlug: 'donor-elias',
  httpClient: client,
);

Widget _wrap(Widget child) {
  return ProviderScope(
    child: MaterialApp(
      theme: AenimaTheme.dark,
      home: Scaffold(body: child),
    ),
  );
}

const _formStatus = {
  'complete': false,
  'section': 'questionnaire',
  'node_id': 'hexaco_form',
  'node_type': 'form',
  'graph_version': 1,
  'tasks': [
    {
      'id': 'hexaco_form',
      'section': 'questionnaire',
      'type': 'form',
      'state': 'active',
      'ref': 'hexaco-pi-r',
    },
  ],
};

const _introStatus = {
  'complete': false,
  'section': 'introduction',
  'node_id': 'explain_kodama',
  'node_type': 'say',
  'graph_version': 1,
  'tasks': [
    {
      'id': 'explain_kodama',
      'section': 'introduction',
      'type': 'say',
      'state': 'active',
    },
  ],
};

void main() {
  test('showForProgress selects questionnaire for a skippable intro', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    container
        .read(donorPaneProvider.notifier)
        .showForProgress(
          const OnboardingProgress(
            complete: false,
            section: 'questionnaire',
            nodeId: 'l1_session_1_intro',
            nodeType: 'say',
            ref: 'hexaco-pi-r',
          ),
        );
    expect(container.read(donorPaneProvider).pane, DonorPane.questionnaire);
    expect(container.read(donorPaneProvider).formRef, 'hexaco-pi-r');
  });

  test('reaching the questionnaire opens it from the self-portrait', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final notifier = container.read(donorPaneProvider.notifier);
    notifier.select(DonorPane.selfPortrait);

    final intro = const OnboardingProgress(
      complete: false,
      section: 'questionnaire',
      nodeId: 'l1_session_1_intro',
      nodeType: 'say',
      ref: 'hexaco-pi-r',
    );
    final decision = decideAutoNavigate(
      progress: intro,
      current: container.read(donorPaneProvider),
      lastNodeId: 'explain_kodama',
      onboardingScreenOpen: false,
    );
    expect(decision.open, intro);
    expect(decision.rememberNodeId, 'l1_session_1_intro');

    notifier.showForProgress(intro);
    expect(container.read(donorPaneProvider).pane, DonorPane.questionnaire);

    final again = decideAutoNavigate(
      progress: intro,
      current: container.read(donorPaneProvider),
      lastNodeId: decision.rememberNodeId,
      onboardingScreenOpen: false,
    );
    expect(again.open, isNull);
  });

  test('showForProgress selects questionnaire for a live form', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    container
        .read(donorPaneProvider.notifier)
        .showForProgress(
          const OnboardingProgress(
            complete: false,
            nodeId: 'hexaco_form',
            nodeType: 'form',
            ref: 'hexaco-pi-r',
          ),
        );
    expect(container.read(donorPaneProvider).pane, DonorPane.questionnaire);
    expect(container.read(donorPaneProvider).formRef, 'hexaco-pi-r');
  });

  test('showForProgress selects ask for a live ask node', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    container
        .read(donorPaneProvider.notifier)
        .showForProgress(
          const OnboardingProgress(
            complete: false,
            nodeId: 'ask_preferred_name',
            nodeType: 'ask',
          ),
        );
    expect(container.read(donorPaneProvider).pane, DonorPane.ask);
  });

  test('ensureAvailable leaves a past form in place', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    container
        .read(donorPaneProvider.notifier)
        .openForm(ref: 'hexaco-pi-r', past: true);
    container
        .read(donorPaneProvider.notifier)
        .ensureAvailable(formCurrent: false, askCurrent: false);
    expect(container.read(donorPaneProvider).pane, DonorPane.questionnaire);
  });

  test('ensureAvailable yanks a stale live form back to overview', () {
    final container = ProviderContainer();
    addTearDown(container.dispose);
    container.read(donorPaneProvider.notifier).openForm(ref: 'hexaco-pi-r');
    container
        .read(donorPaneProvider.notifier)
        .ensureAvailable(formCurrent: false, askCurrent: false);
    expect(container.read(donorPaneProvider).pane, DonorPane.selfPortrait);
  });

  testWidgets('rail hides Details when no ask is current', (tester) async {
    final client = MockClient((request) async {
      return http.Response(jsonEncode(_introStatus), 200);
    });
    await tester.pumpWidget(
      _wrap(
        DonorPaneShell(
          presence: const Text('presence'),
          onboardingService: _service(client),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('Pages'));
    await tester.pumpAndSettle();

    expect(find.byTooltip('Presence'), findsOneWidget);
    expect(find.byTooltip('Self-portrait'), findsOneWidget);
    expect(find.byTooltip('Transcript'), findsOneWidget);
    expect(find.byTooltip('Details'), findsNothing);
    expect(find.byTooltip('Questionnaire'), findsNothing);
  });

  testWidgets('rail shows Questionnaire when a form is current', (
    tester,
  ) async {
    final client = MockClient((request) async {
      if (request.url.path.endsWith('/onboarding')) {
        return http.Response(jsonEncode(_formStatus), 200);
      }
      if (request.url.path.endsWith('/onboarding/form')) {
        return http.Response(
          jsonEncode({
            'bank': 'instrument',
            'ref': 'hexaco-pi-r',
            'node_id': 'hexaco_form',
            'answered': 0,
            'total': 1,
            'sequence': [],
          }),
          200,
        );
      }
      return http.Response('unexpected', 404);
    });
    await tester.pumpWidget(
      _wrap(
        DonorPaneShell(
          presence: const Text('presence'),
          onboardingService: _service(client),
          liveProgress: const OnboardingProgress(
            complete: false,
            nodeId: 'hexaco_form',
            nodeType: 'form',
            ref: 'hexaco-pi-r',
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('Pages'));
    await tester.pumpAndSettle();

    expect(find.byTooltip('Questionnaire'), findsOneWidget);
    expect(find.byTooltip('Details'), findsNothing);
  });

  testWidgets('a questionnaire intro is not bounced back to the self-portrait', (
    tester,
  ) async {
    final client = MockClient((request) async {
      if (request.url.path.endsWith('/onboarding')) {
        return http.Response(jsonEncode(_formStatus), 200);
      }
      if (request.url.path.endsWith('/onboarding/form')) {
        return http.Response(
          jsonEncode({
            'bank': 'instrument',
            'ref': 'hexaco-pi-r',
            'node_id': 'hexaco_form',
            'answered': 0,
            'total': 1,
            'items': [
              {'id': '1', 'text': 'I enjoy being around other people.'},
            ],
            'scale': {'min': 1, 'max': 5, 'labels': ['no', 'yes']},
          }),
          200,
        );
      }
      return http.Response('unexpected', 404);
    });
    const intro = OnboardingProgress(
      complete: false,
      section: 'questionnaire',
      nodeId: 'l1_session_1_intro',
      nodeType: 'say',
      ref: 'hexaco-pi-r',
    );
    await tester.pumpWidget(
      _wrap(
        DonorPaneShell(
          presence: const Text('presence'),
          onboardingService: _service(client),
          liveProgress: intro,
        ),
      ),
    );
    await tester.pumpAndSettle();

    final container = ProviderScope.containerOf(
      tester.element(find.byType(DonorPaneShell)),
    );
    container.read(donorPaneProvider.notifier).showForProgress(intro);
    await tester.pumpAndSettle();
    expect(find.text('I enjoy being around other people.'), findsOneWidget);

    await tester.pumpWidget(
      _wrap(
        DonorPaneShell(
          presence: const Text('presence'),
          onboardingService: _service(client),
          liveProgress: const OnboardingProgress(
            complete: false,
            section: 'questionnaire',
            nodeId: 'hexaco_form',
            nodeType: 'form',
            ref: 'hexaco-pi-r',
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(container.read(donorPaneProvider).pane, DonorPane.questionnaire);
    expect(find.text('I enjoy being around other people.'), findsOneWidget);
    expect(find.text('Self-portrait sessions'), findsNothing);
  });

  testWidgets('unlock opens the questionnaire when that stage is current', (
    tester,
  ) async {
    final client = MockClient((request) async {
      if (request.url.path.endsWith('/onboarding')) {
        return http.Response(
          jsonEncode({
            ..._formStatus,
            'node_id': 'l1_session_1_intro',
            'node_type': 'say',
            'form': {
              'bank': 'instrument',
              'ref': 'hexaco-pi-r',
              'node_id': 'hexaco_form',
              'answered': 0,
              'total': 1,
            },
          }),
          200,
        );
      }
      if (request.url.path.endsWith('/onboarding/form')) {
        return http.Response(
          jsonEncode({
            'bank': 'instrument',
            'ref': 'hexaco-pi-r',
            'node_id': 'hexaco_form',
            'answered': 0,
            'total': 1,
            'items': [
              {'id': '1', 'text': 'I enjoy being around other people.'},
            ],
            'scale': {'min': 1, 'max': 5, 'labels': ['no', 'yes']},
          }),
          200,
        );
      }
      return http.Response('unexpected', 404);
    });
    var unlocked = false;
    Widget shell() => _wrap(
      DonorPaneShell(
        presence: const Text('presence'),
        onboardingService: _service(client),
        sessionUnlocked: unlocked,
      ),
    );

    await tester.pumpWidget(shell());
    await tester.pumpAndSettle();
    expect(find.text('presence'), findsOneWidget);

    unlocked = true;
    await tester.pumpWidget(shell());
    await tester.pumpAndSettle();

    expect(find.text('I enjoy being around other people.'), findsOneWidget);
    expect(find.text('presence'), findsNothing);
  });

  testWidgets('expanded rail is flush with the right edge', (tester) async {
    final client = MockClient((request) async {
      return http.Response(jsonEncode(_introStatus), 200);
    });
    await tester.pumpWidget(
      _wrap(
        DonorPaneShell(
          presence: const Text('presence'),
          onboardingService: _service(client),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('Pages'));
    await tester.pumpAndSettle();

    final shell = tester.getRect(find.byType(DonorPaneShell));
    final rail = tester.getRect(find.byKey(DonorPaneShell.railKey));
    expect(rail.width, DonorPaneShell.chromeInset);
    expect(rail.right, shell.right);
    expect(rail.top, shell.top);
    expect(rail.bottom, shell.bottom);
  });

  testWidgets('hold-and-slide on the handle selects the next pane', (
    tester,
  ) async {
    final client = MockClient((request) async {
      return http.Response(jsonEncode(_introStatus), 200);
    });
    await tester.pumpWidget(
      _wrap(
        DonorPaneShell(
          presence: const Text('presence'),
          onboardingService: _service(client),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final container = ProviderScope.containerOf(
      tester.element(find.byType(DonorPaneShell)),
    );
    expect(container.read(donorPaneProvider).pane, DonorPane.presence);

    final gesture = await tester.startGesture(
      tester.getCenter(find.byTooltip('Pages')),
    );
    // A vertical slide opens the rail and selects the tab under the finger.
    await gesture.moveBy(const Offset(0, DonorPaneShell.tabHeight));
    await tester.pump();
    expect(find.byKey(DonorPaneShell.railKey), findsOneWidget);
    expect(container.read(donorPaneProvider).pane, DonorPane.selfPortrait);

    await gesture.up();
    await tester.pump();
  });

  testWidgets('rail is full height; first tab sits below viewPadding.top', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1.0;
    tester.view.padding = const FakeViewPadding(top: 59, bottom: 34);
    tester.view.viewPadding = const FakeViewPadding(top: 59, bottom: 34);
    addTearDown(tester.view.reset);

    final client = MockClient((request) async {
      return http.Response(jsonEncode(_introStatus), 200);
    });
    await tester.pumpWidget(
      _wrap(
        DonorPaneShell(
          presence: const Text('presence'),
          onboardingService: _service(client),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(
      tester.getRect(find.byTooltip('Pages')).top,
      greaterThanOrEqualTo(59),
    );

    await tester.tap(find.byTooltip('Pages'));
    await tester.pumpAndSettle();

    final shell = tester.getRect(find.byType(DonorPaneShell));
    final rail = tester.getRect(find.byKey(DonorPaneShell.railKey));
    expect(rail.top, shell.top);
    expect(rail.bottom, shell.bottom);
    expect(
      tester.getRect(find.byTooltip('Presence')).top,
      greaterThanOrEqualTo(59),
    );
  });

  testWidgets('collapsed Speaking indicator lines up with its icon', (
    tester,
  ) async {
    final client = MockClient((request) async {
      return http.Response(jsonEncode(_introStatus), 200);
    });
    await tester.pumpWidget(
      _wrap(
        DonorPaneShell(
          presence: const Text('presence'),
          onboardingService: _service(client),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('Pages'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Speaking'));
    await tester.pumpAndSettle();

    final collapsed = tester.getRect(find.byKey(DonorPaneShell.handleKey));
    // Speaking is a utility tab. A flat index from the top would park the
    // mark in the gap under the main tabs (presence, self-portrait, transcript).
    expect(collapsed.top, greaterThan(3 * DonorPaneShell.tabHeight));

    await tester.tap(find.byTooltip('Pages'));
    await tester.pumpAndSettle();
    final icon = tester.getRect(find.byTooltip('Speaking'));
    expect(collapsed.center.dy, closeTo(icon.center.dy, 0.5));
  });
}
