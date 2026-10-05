/// Where a family-app session is, as the UI sees it.
///
/// The voice controller's phase decides whether the microphone is live; the
/// backend's `agent.state` messages only refine the live states.
enum AgentState {
  /// No session.
  idle,

  /// Finding the backend (mDNS, cache, subnet sweep).
  discovering,

  /// Creating the session and joining the room.
  connecting,
  listening,
  thinking,
  deciding,
  heardButSilent,
  speaking,

  /// The OS took the audio session (call, backgrounding).
  interrupted,
  error,
}

/// Maps the wire `agent.state` value onto a live [AgentState]. Unknown values
/// read as listening, the safe resting state.
AgentState parseAgentState(String wire) => switch (wire) {
  'listening' => AgentState.listening,
  'thinking' => AgentState.thinking,
  'deciding' => AgentState.deciding,
  'heard_but_silent' => AgentState.heardButSilent,
  'speaking' => AgentState.speaking,
  _ => AgentState.listening,
};
