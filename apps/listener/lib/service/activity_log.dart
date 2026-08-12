/// A single timestamped line in the in-app activity log.
///
/// The listener's log is the only diagnostic surface available on a release
/// build, where there is no attached `flutter run` console to read.
class LogLine {
  final DateTime time;
  final String message;
  const LogLine(this.time, this.message);
}
