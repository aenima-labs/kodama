import '../../client/listen_mode_service.dart';
import '../../client/session/agent_state.dart';

/// The mood the presence visual is currently expressing. Every value maps to
/// a distinct motion character so state is legible from behavior alone, with
/// no text anywhere on screen — mirroring the LED grammar from the hardware
/// spec ("breathing = idle, pulse = listening, steady = speaking").
enum SessionMood {
  /// Locked. No session. Desaturated, nearly still.
  dormant,

  /// Unlocking — the presence is spinning up from stillness.
  waking,

  /// Session live, nothing happening yet.
  idle,

  /// Mic open, listening for the donor.
  listening,

  /// The agent is reasoning about a reply.
  thinking,

  /// The agent is deciding whether to speak at all.
  deciding,

  /// Heard the donor but chose to stay quiet.
  heardButSilent,

  /// The agent is speaking.
  speaking,

  /// The OS took the audio session (incoming call, backgrounding). Still,
  /// dimmed — the session is alive but not listening.
  interrupted,

  /// Something went wrong.
  error,
}

/// Maps a session's [AgentState] onto the wordless [SessionMood] grammar.
///
/// With a manual listen mode and the gate closed, a live session reads as
/// [SessionMood.idle] rather than listening: the microphone is not being
/// heard. [AgentState.idle] has no mood of its own beyond dormant — apps
/// render it as their lock or idle identity.
SessionMood sessionMoodFor(
  AgentState state, {
  ListenMode listenMode = ListenMode.auto,
  bool listenArmed = false,
}) {
  if (listenMode.isManual && !listenArmed && state == AgentState.listening) {
    return SessionMood.idle;
  }
  return switch (state) {
    AgentState.idle => SessionMood.dormant,
    AgentState.discovering || AgentState.connecting => SessionMood.waking,
    AgentState.listening => SessionMood.listening,
    AgentState.thinking => SessionMood.thinking,
    AgentState.deciding => SessionMood.deciding,
    AgentState.heardButSilent => SessionMood.heardButSilent,
    AgentState.speaking => SessionMood.speaking,
    AgentState.interrupted => SessionMood.interrupted,
    AgentState.error => SessionMood.error,
  };
}
