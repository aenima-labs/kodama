import '../activity_log.dart';
import '../backend/backend_profile.dart';
import 'agent_state.dart';

/// Everything the donor and listener session screens read.
///
/// App-specific live data (onboarding progress, reveal cards) lives in the
/// app's own providers, fed by [SessionNotifier.messages].
class SessionState {
  const SessionState({
    this.agentState = AgentState.idle,
    this.errorMessage,
    this.showOpenSettings = false,
    this.agentJoined = false,
    this.audioPacketsReceived = 0,
    this.amplitude = 0,
    this.activityLog = const [],
    this.transcript = const [],
    this.apiUrl,
    this.presenceSlug = '',
    this.presenceName = '',
    this.selectedBackend,
    this.sessionReady = false,
    this.listenArmed = false,
  });

  final AgentState agentState;
  final String? errorMessage;

  /// True when the current error requires the user to grant microphone
  /// access in the OS Settings app (permanently denied or restricted).
  final bool showOpenSettings;

  /// Whether the backend agent participant has joined the room.
  final bool agentJoined;

  /// Count of TTS replies received from the backend.
  final int audioPacketsReceived;

  /// Live voice-energy level (0..1) of the speaking agent. Stays 0 in every
  /// other mood so the user's microphone does not gust the dust.
  final double amplitude;

  /// Most recent activity-log lines (capped), newest last.
  final List<LogLine> activityLog;

  /// Live conversation transcript (capped), newest last.
  final List<TranscriptLine> transcript;

  /// The resolved API base URL (set after backend discovery, or from a fixed
  /// backend).
  final String? apiUrl;

  /// The selected presence slug. Empty until the chooser commits a person —
  /// there is no `donor-elias` fallback.
  final String presenceSlug;

  /// Display name for the identity cluster.
  final String presenceName;

  /// The backend to connect to (null until the store has finished its initial
  /// async load, at which point it is always set — see
  /// [SessionNotifier.restoreSession]). A `local` backend falls through to
  /// mDNS discovery; a `fixed` one is used directly.
  final BackendProfile? selectedBackend;

  /// False until [SessionNotifier.restoreSession] finishes, so the first
  /// frame does not flash the chooser in front of a saved presence.
  final bool sessionReady;

  /// True while the listen button is held/toggled on. Lives here rather than
  /// as screen-local state so the overlay hosting the button and the screen
  /// (which gates the presence mood on it) agree on one value.
  final bool listenArmed;

  bool get hasPresence => presenceSlug.isNotEmpty;

  /// Copies with changes. [errorMessage] is **not** carried over: omitting
  /// it clears the error. Pass `errorMessage: state.errorMessage` to keep it.
  SessionState copyWith({
    AgentState? agentState,
    String? errorMessage,
    bool? showOpenSettings,
    bool? agentJoined,
    int? audioPacketsReceived,
    double? amplitude,
    List<LogLine>? activityLog,
    List<TranscriptLine>? transcript,
    String? apiUrl,
    String? presenceSlug,
    String? presenceName,
    BackendProfile? selectedBackend,
    bool? sessionReady,
    bool? listenArmed,
  }) => SessionState(
    agentState: agentState ?? this.agentState,
    errorMessage: errorMessage,
    showOpenSettings: showOpenSettings ?? this.showOpenSettings,
    agentJoined: agentJoined ?? this.agentJoined,
    audioPacketsReceived: audioPacketsReceived ?? this.audioPacketsReceived,
    amplitude: amplitude ?? this.amplitude,
    activityLog: activityLog ?? this.activityLog,
    transcript: transcript ?? this.transcript,
    apiUrl: apiUrl ?? this.apiUrl,
    presenceSlug: presenceSlug ?? this.presenceSlug,
    presenceName: presenceName ?? this.presenceName,
    selectedBackend: selectedBackend ?? this.selectedBackend,
    sessionReady: sessionReady ?? this.sessionReady,
    listenArmed: listenArmed ?? this.listenArmed,
  );
}
