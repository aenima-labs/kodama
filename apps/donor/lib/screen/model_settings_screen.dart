import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../service/model_settings_service.dart';

/// Debug-only screen for picking per-session STT / Reasoning (LLM) / TTS
/// providers, models, and voices, plus the VAD end-silence tuning knob.
///
/// Pushed from `donor_screen.dart` behind a `kDebugMode` check, alongside the
/// existing backend/profile selector — it is not part of the shipped donor
/// experience. Selections are persisted locally via [ModelSettingsStore] and
/// sent to the backend as `model_settings` on the next `POST /v1/sessions`
/// call (see `ApiService.createSession`); the backend resolves any field left
/// unset to its deployment default (see provider.ModelSettings on the Go side).
class ModelSettingsScreen extends StatefulWidget {
  final ModelOptionsService optionsService;

  const ModelSettingsScreen({super.key, required this.optionsService});

  @override
  State<ModelSettingsScreen> createState() => _ModelSettingsScreenState();
}

class _ModelSettingsScreenState extends State<ModelSettingsScreen> {
  final _store = const ModelSettingsStore();
  ModelOptions? _options;
  ModelSettings _settings = const ModelSettings();
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final options = await widget.optionsService.fetch();
      final settings = await _store.load();
      if (!mounted) return;
      setState(() {
        _options = options;
        _settings = settings;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = 'Failed to load model options: $e';
        _loading = false;
      });
    }
  }

  Future<void> _update(ModelSettings Function(ModelSettings) fn) async {
    final next = fn(_settings);
    setState(() => _settings = next);
    await _store.save(next);
  }

  Future<void> _resetAll() async {
    await _store.save(const ModelSettings());
    if (!mounted) return;
    setState(() => _settings = const ModelSettings());
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('Model settings'),
        actions: [
          IconButton(
            icon: const Icon(Icons.restart_alt),
            tooltip: 'Reset to deployment defaults',
            onPressed: _loading ? null : _resetAll,
          ),
        ],
      ),
      body: _loading
          ? const ALoadingView(label: 'Loading model options…')
          : _error != null
              ? _ErrorView(message: _error!, onRetry: _load)
              : _buildForm(context),
    );
  }

  Widget _buildForm(BuildContext context) {
    final colors = context.aColors;
    final options = _options!;

    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        Text(
          'These settings apply to the next session you start (Begin). '
          'Leave a field on "Default" to use the backend\'s deployment config.',
          style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
        ),
        const SizedBox(height: 20),
        _StageSection(
          title: 'Speech-to-text (STT)',
          icon: Icons.mic,
          stage: options.stt,
          selectedProvider: _settings.sttProvider,
          selectedModel: _settings.sttModel,
          onProviderChanged: (v) => _update((s) => s.copyWith(
                sttProvider: v,
                sttModel: '', // provider changed — model choice no longer valid
              )),
          onModelChanged: (v) => _update((s) => s.copyWith(sttModel: v)),
          modelLabel: 'Model',
        ),
        const SizedBox(height: 8),
        _TextSettingRow(
          label: 'Language (e.g. en, es, fr)',
          value: _settings.sttLanguage,
          onChanged: (v) => _update((s) => s.copyWith(sttLanguage: v)),
        ),
        const Divider(height: 32),
        _StageSection(
          title: 'Reasoning (LLM)',
          icon: Icons.psychology,
          stage: options.llm,
          selectedProvider: _settings.llmProvider,
          selectedModel: _settings.llmModel,
          onProviderChanged: (v) => _update((s) => s.copyWith(
                llmProvider: v,
                llmModel: '',
              )),
          onModelChanged: (v) => _update((s) => s.copyWith(llmModel: v)),
          modelLabel: 'Model',
        ),
        const SizedBox(height: 8),
        _TemperatureSlider(
          value: _settings.llmTemperature,
          onChanged: (v) => _update((s) => s.copyWith(llmTemperature: v)),
        ),
        const Divider(height: 32),
        _StageSection(
          title: 'Text-to-speech (TTS)',
          icon: Icons.volume_up,
          stage: options.tts,
          selectedProvider: _settings.ttsProvider,
          selectedModel: _settings.ttsModel,
          selectedVoice: _settings.ttsVoice,
          onProviderChanged: (v) => _update((s) => s.copyWith(
                ttsProvider: v,
                ttsModel: '',
                ttsVoice: '',
              )),
          onModelChanged: (v) => _update((s) => s.copyWith(ttsModel: v)),
          onVoiceChanged: (v) => _update((s) => s.copyWith(ttsVoice: v)),
          modelLabel: 'Model',
        ),
        const Divider(height: 32),
        Text(
          'Voice detection (cut-off tuning)',
          style: context.aText.titleSmall?.copyWith(color: colors.textSecondary),
        ),
        const SizedBox(height: 8),
        Text(
          'How long a silence must last before Kodama treats your turn as '
          'finished. Raise this if you\'re being cut off mid-sentence; '
          'lower it for snappier replies. Default: '
          '${(options.vadEndSilenceFramesDefault * 20 / 1000).toStringAsFixed(1)}s.',
          style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
        ),
        _EndSilenceSlider(
          frames: _settings.vadEndSilenceFrames,
          defaultFrames: options.vadEndSilenceFramesDefault,
          onChanged: (v) => _update((s) => s.copyWith(vadEndSilenceFrames: v)),
        ),
      ],
    );
  }
}

class _ErrorView extends StatelessWidget {
  final String message;
  final VoidCallback onRetry;
  const _ErrorView({required this.message, required this.onRetry});

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(message, textAlign: TextAlign.center),
            const SizedBox(height: 12),
            AButton(label: 'Retry', size: AButtonSize.medium, onPressed: onRetry),
          ],
        ),
      ),
    );
  }
}

/// One stage's provider + model (+ voice, for TTS) pickers.
class _StageSection extends StatelessWidget {
  final String title;
  final IconData icon;
  final StageOptions stage;
  final String selectedProvider;
  final String selectedModel;
  final String? selectedVoice;
  final String modelLabel;
  final ValueChanged<String> onProviderChanged;
  final ValueChanged<String> onModelChanged;
  final ValueChanged<String>? onVoiceChanged;

  const _StageSection({
    required this.title,
    required this.icon,
    required this.stage,
    required this.selectedProvider,
    required this.selectedModel,
    required this.modelLabel,
    required this.onProviderChanged,
    required this.onModelChanged,
    this.selectedVoice,
    this.onVoiceChanged,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effectiveProviderId =
        selectedProvider.isNotEmpty ? selectedProvider : stage.defaultProvider;
    final provider = stage.providers.firstWhere(
      (p) => p.id == effectiveProviderId,
      orElse: () => stage.providers.isNotEmpty
          ? stage.providers.first
          : const ProviderOption(id: '', label: 'None'),
    );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Icon(icon, size: 18, color: colors.accent),
            const SizedBox(width: 8),
            Text(title, style: context.aText.titleSmall?.copyWith(color: colors.textSecondary)),
          ],
        ),
        const SizedBox(height: 8),
        _Dropdown<String>(
          label: 'Provider',
          value: effectiveProviderId,
          items: [
            const DropdownMenuItem(value: '', child: Text('Default')),
            ...stage.providers.map((p) => DropdownMenuItem(
                  value: p.id,
                  enabled: p.available,
                  child: Text(
                    p.available ? p.label : '${p.label} (no API key configured)',
                  ),
                )),
          ],
          onChanged: (v) => onProviderChanged(v ?? ''),
        ),
        if (provider.models.isNotEmpty) ...[
          const SizedBox(height: 8),
          _Dropdown<String>(
            label: modelLabel,
            value: selectedModel,
            items: [
              const DropdownMenuItem(value: '', child: Text('Default')),
              ...provider.models.map(
                (m) => DropdownMenuItem(value: m.id, child: Text(m.label)),
              ),
            ],
            onChanged: (v) => onModelChanged(v ?? ''),
          ),
        ],
        if (onVoiceChanged != null && provider.voices.isNotEmpty) ...[
          const SizedBox(height: 8),
          _Dropdown<String>(
            label: 'Voice',
            value: selectedVoice ?? '',
            items: [
              const DropdownMenuItem(value: '', child: Text('Default')),
              ...provider.voices.map(
                (v) => DropdownMenuItem(value: v.id, child: Text(v.label)),
              ),
            ],
            onChanged: (v) => onVoiceChanged!(v ?? ''),
          ),
        ],
      ],
    );
  }
}

class _Dropdown<T> extends StatelessWidget {
  final String label;
  final T value;
  final List<DropdownMenuItem<T>> items;
  final ValueChanged<T?> onChanged;

  const _Dropdown({
    required this.label,
    required this.value,
    required this.items,
    required this.onChanged,
  });

  @override
  Widget build(BuildContext context) {
    return DropdownButtonFormField<T>(
      initialValue: value,
      decoration: InputDecoration(
        labelText: label,
        isDense: true,
        border: const OutlineInputBorder(),
      ),
      items: items,
      onChanged: onChanged,
    );
  }
}

class _TextSettingRow extends StatefulWidget {
  final String label;
  final String value;
  final ValueChanged<String> onChanged;

  const _TextSettingRow({required this.label, required this.value, required this.onChanged});

  @override
  State<_TextSettingRow> createState() => _TextSettingRowState();
}

class _TextSettingRowState extends State<_TextSettingRow> {
  late final TextEditingController _controller;

  @override
  void initState() {
    super.initState();
    _controller = TextEditingController(text: widget.value);
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return TextField(
      controller: _controller,
      decoration: InputDecoration(
        labelText: widget.label,
        hintText: 'Default',
        isDense: true,
        border: const OutlineInputBorder(),
      ),
      onChanged: widget.onChanged,
    );
  }
}

class _TemperatureSlider extends StatelessWidget {
  final double value;
  final ValueChanged<double> onChanged;
  const _TemperatureSlider({required this.value, required this.onChanged});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return Row(
      children: [
        Text('Temperature', style: context.aText.bodySmall?.copyWith(color: colors.textSecondary)),
        Expanded(
          child: Slider(
            value: value.clamp(0, 2),
            min: 0,
            max: 2,
            divisions: 20,
            label: value == 0 ? 'Default' : value.toStringAsFixed(1),
            onChanged: onChanged,
          ),
        ),
        SizedBox(
          width: 56,
          child: Text(
            value == 0 ? 'Default' : value.toStringAsFixed(1),
            textAlign: TextAlign.end,
            style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
          ),
        ),
      ],
    );
  }
}

class _EndSilenceSlider extends StatelessWidget {
  final int frames; // 0 = default
  final int defaultFrames;
  final ValueChanged<int> onChanged;

  const _EndSilenceSlider({
    required this.frames,
    required this.defaultFrames,
    required this.onChanged,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    // 20ms per frame; allow roughly 0.3s–2.0s of trailing silence.
    final effective = frames > 0 ? frames : defaultFrames;
    return Row(
      children: [
        Text('End-silence', style: context.aText.bodySmall?.copyWith(color: colors.textSecondary)),
        Expanded(
          child: Slider(
            value: effective.clamp(15, 100).toDouble(),
            min: 15,
            max: 100,
            divisions: 17,
            label: '${(effective * 20 / 1000).toStringAsFixed(1)}s',
            onChanged: (v) => onChanged(v.round()),
          ),
        ),
        SizedBox(
          width: 56,
          child: Text(
            frames == 0 ? 'Default' : '${(effective * 20 / 1000).toStringAsFixed(1)}s',
            textAlign: TextAlign.end,
            style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
          ),
        ),
      ],
    );
  }
}
