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
