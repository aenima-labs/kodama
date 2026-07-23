import 'dart:convert';

import 'package:http/http.dart' as http;
import 'package:shared_preferences/shared_preferences.dart';

/// Per-session overrides for the STT/Reasoning(LLM)/TTS stages, plus the VAD
/// knobs that control how aggressively a turn is cut off. Every field is
/// optional (empty string / zero = "use the backend's deployment default").
/// Mirrors `provider.ModelSettings` on the backend
/// (kodama/backend/internal/model/provider/settings.go) — keep field names
/// and JSON keys in sync with that struct.
class ModelSettings {
  final String sttProvider;
  final String sttModel;
  final String sttLanguage;

  final String llmProvider;
  final String llmModel;
  final double llmTemperature;

  final String ttsProvider;
  final String ttsModel;
  final String ttsVoice;

  final int vadEndSilenceFrames;
  final double vadSpeechThreshold;

  const ModelSettings({
    this.sttProvider = '',
    this.sttModel = '',
    this.sttLanguage = '',
    this.llmProvider = '',
    this.llmModel = '',
    this.llmTemperature = 0,
    this.ttsProvider = '',
    this.ttsModel = '',
    this.ttsVoice = '',
    this.vadEndSilenceFrames = 0,
    this.vadSpeechThreshold = 0,
  });

  bool get isEmpty =>
      sttProvider.isEmpty &&
      sttModel.isEmpty &&
      sttLanguage.isEmpty &&
      llmProvider.isEmpty &&
      llmModel.isEmpty &&
      llmTemperature == 0 &&
      ttsProvider.isEmpty &&
      ttsModel.isEmpty &&
      ttsVoice.isEmpty &&
      vadEndSilenceFrames == 0 &&
      vadSpeechThreshold == 0;

  ModelSettings copyWith({
    String? sttProvider,
    String? sttModel,
    String? sttLanguage,
    String? llmProvider,
    String? llmModel,
    double? llmTemperature,
    String? ttsProvider,
    String? ttsModel,
    String? ttsVoice,
    int? vadEndSilenceFrames,
    double? vadSpeechThreshold,
  }) => ModelSettings(
        sttProvider: sttProvider ?? this.sttProvider,
        sttModel: sttModel ?? this.sttModel,
        sttLanguage: sttLanguage ?? this.sttLanguage,
        llmProvider: llmProvider ?? this.llmProvider,
        llmModel: llmModel ?? this.llmModel,
        llmTemperature: llmTemperature ?? this.llmTemperature,
        ttsProvider: ttsProvider ?? this.ttsProvider,
        ttsModel: ttsModel ?? this.ttsModel,
        ttsVoice: ttsVoice ?? this.ttsVoice,
        vadEndSilenceFrames: vadEndSilenceFrames ?? this.vadEndSilenceFrames,
        vadSpeechThreshold: vadSpeechThreshold ?? this.vadSpeechThreshold,
      );

  /// Only non-empty/non-zero fields are included, matching the backend's
  /// `omitempty` JSON tags (an omitted field means "use the default").
  Map<String, dynamic> toJson() => {
        if (sttProvider.isNotEmpty) 'stt_provider': sttProvider,
        if (sttModel.isNotEmpty) 'stt_model': sttModel,
        if (sttLanguage.isNotEmpty) 'stt_language': sttLanguage,
        if (llmProvider.isNotEmpty) 'llm_provider': llmProvider,
        if (llmModel.isNotEmpty) 'llm_model': llmModel,
        if (llmTemperature != 0) 'llm_temperature': llmTemperature,
        if (ttsProvider.isNotEmpty) 'tts_provider': ttsProvider,
        if (ttsModel.isNotEmpty) 'tts_model': ttsModel,
        if (ttsVoice.isNotEmpty) 'tts_voice': ttsVoice,
        if (vadEndSilenceFrames != 0) 'vad_end_silence_frames': vadEndSilenceFrames,
        if (vadSpeechThreshold != 0) 'vad_speech_threshold': vadSpeechThreshold,
      };

  factory ModelSettings.fromJson(Map<String, dynamic> j) => ModelSettings(
        sttProvider: j['stt_provider'] as String? ?? '',
        sttModel: j['stt_model'] as String? ?? '',
        sttLanguage: j['stt_language'] as String? ?? '',
        llmProvider: j['llm_provider'] as String? ?? '',
        llmModel: j['llm_model'] as String? ?? '',
        llmTemperature: (j['llm_temperature'] as num?)?.toDouble() ?? 0,
        ttsProvider: j['tts_provider'] as String? ?? '',
        ttsModel: j['tts_model'] as String? ?? '',
        ttsVoice: j['tts_voice'] as String? ?? '',
        vadEndSilenceFrames: (j['vad_end_silence_frames'] as num?)?.toInt() ?? 0,
        vadSpeechThreshold: (j['vad_speech_threshold'] as num?)?.toDouble() ?? 0,
      );
}

/// One selectable model or voice, as returned by GET /v1/model-options.
class ModelChoice {
  final String id;
  final String label;
  const ModelChoice({required this.id, required this.label});

  factory ModelChoice.fromJson(Map<String, dynamic> j) =>
      ModelChoice(id: j['id'] as String, label: j['label'] as String);
}

/// One selectable provider for a stage, with its curated model/voice list.
class ProviderOption {
  final String id;
  final String label;
  final List<ModelChoice> models;
  final List<ModelChoice> voices;
  final bool available;

  const ProviderOption({
    required this.id,
    required this.label,
    this.models = const [],
    this.voices = const [],
    this.available = true,
  });

  factory ProviderOption.fromJson(Map<String, dynamic> j) => ProviderOption(
        id: j['id'] as String,
        label: j['label'] as String,
        models: ((j['models'] as List<dynamic>?) ?? [])
            .map((e) => ModelChoice.fromJson(e as Map<String, dynamic>))
            .toList(),
        voices: ((j['voices'] as List<dynamic>?) ?? [])
            .map((e) => ModelChoice.fromJson(e as Map<String, dynamic>))
            .toList(),
        available: j['available'] as bool? ?? true,
      );
}

/// The set of selectable providers for one pipeline stage (STT, LLM, or TTS).
class StageOptions {
  final List<ProviderOption> providers;
  final String defaultProvider;

  const StageOptions({this.providers = const [], this.defaultProvider = ''});

  factory StageOptions.fromJson(Map<String, dynamic> j) => StageOptions(
        providers: ((j['providers'] as List<dynamic>?) ?? [])
            .map((e) => ProviderOption.fromJson(e as Map<String, dynamic>))
            .toList(),
        defaultProvider: j['default'] as String? ?? '',
      );
}

/// The full catalog returned by GET /v1/model-options.
class ModelOptions {
  final StageOptions stt;
  final StageOptions llm;
  final StageOptions tts;
  final int vadEndSilenceFramesDefault;
  final double vadSpeechThresholdDefault;

  const ModelOptions({
    this.stt = const StageOptions(),
    this.llm = const StageOptions(),
    this.tts = const StageOptions(),
    this.vadEndSilenceFramesDefault = 0,
    this.vadSpeechThresholdDefault = 0,
  });

  factory ModelOptions.fromJson(Map<String, dynamic> j) => ModelOptions(
        stt: StageOptions.fromJson(j['stt'] as Map<String, dynamic>? ?? {}),
        llm: StageOptions.fromJson(j['llm'] as Map<String, dynamic>? ?? {}),
        tts: StageOptions.fromJson(j['tts'] as Map<String, dynamic>? ?? {}),
        vadEndSilenceFramesDefault:
            (j['vad']?['end_silence_frames_default'] as num?)?.toInt() ?? 0,
        vadSpeechThresholdDefault:
            (j['vad']?['speech_threshold_default'] as num?)?.toDouble() ?? 0,
      );
}

/// Fetches the model-options catalog from the backend.
class ModelOptionsService {
  final String baseUrl;
  final String bearerToken;

  const ModelOptionsService({required this.baseUrl, required this.bearerToken});

  Future<ModelOptions> fetch() async {
    final resp = await http.get(
      Uri.parse('$baseUrl/v1/model-options'),
      headers: {'Authorization': 'Bearer $bearerToken'},
    );
    if (resp.statusCode != 200) {
      throw Exception('Failed to fetch model options: ${resp.statusCode} ${resp.body}');
    }
    return ModelOptions.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }
}

const _settingsKey = 'kodama_model_settings';

/// Persists the debug-selected [ModelSettings] in [SharedPreferences],
/// mirroring the pattern used by `BackendProfileStore`.
class ModelSettingsStore {
  const ModelSettingsStore();

  Future<ModelSettings> load() async {
    final prefs = await SharedPreferences.getInstance();
    final raw = prefs.getString(_settingsKey);
    if (raw == null) return const ModelSettings();
    try {
      return ModelSettings.fromJson(jsonDecode(raw) as Map<String, dynamic>);
    } catch (_) {
      return const ModelSettings();
    }
  }

  Future<void> save(ModelSettings settings) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_settingsKey, jsonEncode(settings.toJson()));
  }
}
