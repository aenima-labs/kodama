/// A single timestamped line in the in-app activity log.
class LogLine {
  final DateTime time;
  final String message;
  const LogLine(this.time, this.message);
}

/// A single turn of the live conversation transcript, as reported by the
/// backend over the "transcript" data-channel message.
class TranscriptLine {
  final DateTime time;
  final String role; // "user" or "agent"
  final String text;
  const TranscriptLine(this.time, this.role, this.text);
}
