import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_donor/service/model_settings_service.dart';

void main() {
  test(
    'Model settings STT section has provider and model, not a language field',
    () {
      final src = File(
        'lib/screen/model_settings_screen.dart',
      ).readAsStringSync();
      expect(src, contains("title: 'Speech-to-text (STT)'"));
      expect(src, contains('onProviderChanged'));
      expect(src, contains('onModelChanged'));
      expect(src, isNot(contains('Language (e.g.')));
      expect(src, isNot(contains('_TextSettingRow')));
    },
  );

  test('TTS section exposes an opt-in fallback picker', () {
    final src = File(
      'lib/screen/model_settings_screen.dart',
    ).readAsStringSync();
    expect(src, contains("title: 'Text-to-speech (TTS)'"));
    expect(src, contains("label: 'TTS fallback'"));
    expect(src, contains("value: 'openai'"));
    expect(src, contains("value: 'off'"));
  });

  test('withoutLocalProviders drops sidecar providers only', () {
    const local = ProviderOption(
      id: 'local',
      label: 'Ollama (local)',
      available: false,
    );
    const openai = ProviderOption(
      id: 'openai',
      label: 'OpenAI',
      available: true,
    );
    const options = ModelOptions(
      stt: StageOptions(providers: [local], defaultProvider: 'local'),
      llm: StageOptions(providers: [local, openai], defaultProvider: 'openai'),
      tts: StageOptions(providers: [local, openai], defaultProvider: 'local'),
      memorizer: StageOptions(
        providers: [local, openai],
        defaultProvider: 'openai',
      ),
      ttsFallbackDefault: 'off',
      vadEndSilenceFramesDefault: 45,
    );

    final hosted = options.withoutLocalProviders();
    expect(hosted.stt.providers, isEmpty);
    expect(hosted.stt.defaultProvider, isEmpty);
    expect(hosted.llm.providers.map((p) => p.id), ['openai']);
    expect(hosted.llm.defaultProvider, 'openai');
    expect(hosted.tts.providers.map((p) => p.id), ['openai']);
    expect(hosted.tts.defaultProvider, isEmpty);
    expect(hosted.memorizer.providers.map((p) => p.id), ['openai']);
    expect(hosted.ttsFallbackDefault, 'off');
    expect(hosted.vadEndSilenceFramesDefault, 45);
  });

  test('TtsSettings round-trips fallback_provider', () {
    const s = TtsSettings(provider: 'elevenlabs', fallbackProvider: 'openai');
    final json = s.toJson();
    expect(json['fallback_provider'], 'openai');
    final parsed = TtsSettings.fromJson(json);
    expect(parsed.fallbackProvider, 'openai');
    expect(parsed.provider, 'elevenlabs');
    expect(
      TtsSettings.fromJson({'provider': 'elevenlabs'}).fallbackProvider,
      '',
    );
  });
}
