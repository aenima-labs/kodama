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
        'id': 'local',
        'label': 'Whisper (local)',
        'available': false,
        'models': [
          {'id': 'base.en', 'label': 'base.en'},
        ],
      },
      {
        'id': 'openai',
        'label': 'OpenAI Whisper API',
        'available': true,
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
        'id': 'local',
        'label': 'Ollama (local)',
        'available': false,
        'models': [
          {'id': 'gemma4:e4b', 'label': 'Gemma 4 E4B'},
        ],
      },
      {
        'id': 'openai',
        'label': 'OpenAI',
        'available': true,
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
        'id': 'local',
        'label': 'Piper (local)',
        'available': false,
        'voices': [
          {'id': 'en_US-lessac-medium', 'label': 'Lessac'},
        ],
      },
      {
        'id': 'elevenlabs',
        'label': 'ElevenLabs',
        'available': true,
        'voices': [
          {'id': 'jessica', 'label': 'Jessica'},
        ],
      },
    ],
  },
  'memorizer': {
    'default': 'openai',
    'providers': [
      {'id': 'local', 'label': 'Ollama (local)', 'available': false},
      {'id': 'openai', 'label': 'OpenAI', 'available': true},
    ],
  },
  'vad': {'end_silence_frames_default': 45, 'speech_threshold_default': 200},
};

void main() {
  setUpAll(() {
    GoogleFonts.config.allowRuntimeFetching = false;
  });

  testWidgets('hosted model settings omit unavailable local providers', (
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
          allowLocalModels: false,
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

    await tester.tap(find.byType(DropdownButtonFormField<String>).first);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));

    expect(find.text('Whisper (local) (unavailable)'), findsNothing);
    expect(find.text('OpenAI Whisper API (default)'), findsAtLeastNWidgets(1));
    expect(find.textContaining('Default ('), findsNothing);
  });
}
