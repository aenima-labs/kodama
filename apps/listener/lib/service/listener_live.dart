import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';

/// A clip of the donor's story the agent chose to show while answering.
class RevealCard {
  const RevealCard({
    required this.path,
    required this.caption,
    this.sourceLabel = '',
  });

  factory RevealCard.fromJson(Map<String, dynamic> json) => RevealCard(
    path: json['path'] as String? ?? '',
    caption: json['caption'] as String? ?? '',
    sourceLabel: json['source_label'] as String? ?? '',
  );

  final String path;
  final String caption;
  final String sourceLabel;
}

/// Listener-only live data riding the shared [sessionProvider]: the reveal
/// cards (`reveal.transcript_clip`) the agent shows while it answers.
/// Cleared when the session ends.
class ListenerLiveNotifier extends Notifier<List<RevealCard>> {
  @override
  List<RevealCard> build() {
    final session = ref.read(sessionProvider.notifier);
    final sub = session.messages.listen((message) {
      if (message.type == 'agent.held') return; // heldSpeechProvider
      if (message.type != 'reveal.transcript_clip') {
        session.log('Unhandled data message type: ${message.type}');
        return;
      }
      final card = RevealCard.fromJson(message.json);
      session.log('Reveal card: ${card.caption}');
      state = [...state, card];
    });
    ref.listen<AgentState>(sessionProvider.select((s) => s.agentState), (
      prev,
      next,
    ) {
      if (next == AgentState.idle && prev != AgentState.idle) {
        state = const [];
      }
    });
    ref.onDispose(() => unawaited(sub.cancel()));
    return const [];
  }
}

final revealCardsProvider =
    NotifierProvider<ListenerLiveNotifier, List<RevealCard>>(
      ListenerLiveNotifier.new,
    );
