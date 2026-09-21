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
    await tester.pump();
    expect(find.byKey(DonorPaneShell.railKey), findsOneWidget);

    await gesture.moveBy(const Offset(0, DonorPaneShell.tabHeight));
    await tester.pump();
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
}
