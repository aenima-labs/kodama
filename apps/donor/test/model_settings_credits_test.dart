import 'dart:convert';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_donor/screen/model_settings_screen.dart';
import 'package:kodama_donor/service/model_settings_service.dart';

const _catalog = {
  'stt': {
    'default': 'openai',
    'providers': [
      {
        'id': 'openai',
        'label': 'OpenAI Whisper API',
        'available': true,
        'billing': 'exhausted',
        'billing_detail': 'insufficient_quota',
        'models': [
          {'id': 'whisper-1', 'label': 'whisper-1'},
        ],
      },
    ],
  },
  'llm': {
    'default': 'openai',
    'providers': [
      {
        'id': 'openai',
        'label': 'OpenAI',
        'available': true,
        'billing': 'exhausted',
        'billing_detail': 'insufficient_quota',
        'models': [
          {'id': 'gpt-5.6-luna', 'label': 'GPT-5.6 Luna'},
        ],
      },
    ],
  },
  'tts': {
    'default': 'elevenlabs',
    'providers': [
      {
        'id': 'elevenlabs',
        'label': 'ElevenLabs',
        'available': true,
        'billing': 'exhausted',
        'billing_detail': 'character quota reached',
        'voices': [
          {'id': 'jessica', 'label': 'Jessica'},
        ],
      },
    ],
  },
  'memorizer': {
    'default': 'openai',
    'providers': [
      {
        'id': 'openai',
        'label': 'OpenAI',
        'available': true,
        'billing': 'exhausted',
        'billing_detail': 'insufficient_quota',
      },
    ],
  },
  'vad': {'end_silence_frames_default': 45, 'speech_threshold_default': 200},
};

void main() {
  setUpAll(() {
    GoogleFonts.config.allowRuntimeFetching = false;
  });

  test('ProviderOption parses an exhausted billing probe', () {
    final p = ProviderOption.fromJson({
      'id': 'openai',
      'label': 'OpenAI',
      'available': true,
      'billing': 'exhausted',
      'billing_detail': 'insufficient_quota',
    });
    expect(p.billing, 'exhausted');
    expect(p.billingDetail, 'insufficient_quota');
    expect(p.available, isTrue);
  });

  testWidgets('model settings warns when a provider is out of credits', (
    tester,
  ) async {
    final client = MockClient((request) async {
      if (request.url.path == '/v1/model-options') {
        return http.Response(jsonEncode(_catalog), 200);
      }
      return http.Response('{}', 200);
    });
    addTearDown(client.close);

    await tester.pumpWidget(
      MaterialApp(
        theme: AenimaTheme.dark,
        home: ModelSettingsScreen(
          showCloseButton: false,
          optionsService: ModelOptionsService(
            baseUrl: 'http://fixture.test',
            bearerToken: 't',
            httpClient: client,
          ),
          settingsService: ProfileSettingsService(
            baseUrl: 'http://fixture.test',
            bearerToken: 't',
            presenceSlug: 'elias',
            httpClient: client,
          ),
        ),
      ),
    );
    await tester.pump();
    await tester.pump();

    expect(
      find.textContaining('Out of credits: OpenAI Whisper API, ElevenLabs'),
      findsOneWidget,
    );
    expect(
      find.textContaining(
        'OpenAI Whisper API is out of credits. insufficient_quota',
      ),
      findsOneWidget,
    );
    expect(
      find.textContaining('OpenAI is out of credits. insufficient_quota'),
      findsOneWidget,
    );

    await tester.tap(find.byType(DropdownButtonFormField<String>).first);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(
      find.text('OpenAI Whisper API (default, out of credits)'),
      findsAtLeastNWidgets(1),
    );
    expect(find.textContaining('Default ('), findsNothing);
  });
}
