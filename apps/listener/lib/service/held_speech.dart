import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';

/// Speech the agent heard but judged not addressed to it (`agent.held`).
class HeldSpeech {
  const HeldSpeech({required this.turnId, required this.text});

  factory HeldSpeech.fromJson(Map<String, dynamic> json) => HeldSpeech(
    turnId: json['turn_id'] as String? ?? '',
    text: json['text'] as String? ?? '',
  );

  final String turnId;
  final String text;
}

/// How long the "answer anyway" cue stays up after Kodama holds speech.
const heldSpeechTimeout = Duration(seconds: 20);

/// The last held utterance, while it can still be answered. Cleared when
/// Kodama starts speaking, the session ends, or [heldSpeechTimeout] passes.
class HeldSpeechNotifier extends Notifier<HeldSpeech?> {
  Timer? _expiry;

  @override
  HeldSpeech? build() {
    final session = ref.read(sessionProvider.notifier);
    final sub = session.messages.listen((message) {
      if (message.type != 'agent.held') return;
      final held = HeldSpeech.fromJson(message.json);
      if (held.text.trim().isEmpty) return;
      _expiry?.cancel();
      _expiry = Timer(heldSpeechTimeout, dismiss);
      state = held;
    });
    ref.listen<AgentState>(sessionProvider.select((s) => s.agentState), (
      _,
      next,
    ) {
      if (next == AgentState.speaking || next == AgentState.idle) dismiss();
    });
    ref.onDispose(() {
      _expiry?.cancel();
      unawaited(sub.cancel());
    });
    return null;
  }

  void dismiss() {
    _expiry?.cancel();
    state = null;
  }

  /// Sends the held words to Kodama as a typed turn, which skips the
  /// addressing gate.
  Future<void> answerAnyway() async {
    final held = state;
    if (held == null) return;
    dismiss();
    final session = ref.read(sessionProvider.notifier);
    session.log('Answer anyway: ${held.text}');
    await session.publishData('user.text', {
      'type': 'user.text',
      'text': held.text,
    });
  }
}

final heldSpeechProvider = NotifierProvider<HeldSpeechNotifier, HeldSpeech?>(
  HeldSpeechNotifier.new,
);
