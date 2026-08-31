import 'package:permission_handler/permission_handler.dart';

/// Outcome of a microphone permission request.
enum MicrophonePermissionStatus {
  granted,
  denied,
  permanentlyDenied,
  restricted;

  factory MicrophonePermissionStatus.from(PermissionStatus status) {
    if (status.isGranted || status.isLimited) {
      return MicrophonePermissionStatus.granted;
    }
    if (status.isRestricted) return MicrophonePermissionStatus.restricted;
    if (status.isPermanentlyDenied) {
      return MicrophonePermissionStatus.permanentlyDenied;
    }
    return MicrophonePermissionStatus.denied;
  }

  bool get isGranted => this == MicrophonePermissionStatus.granted;

  /// The OS will not show the dialog again; the user must change it in Settings.
  bool get needsSettings =>
      this == MicrophonePermissionStatus.permanentlyDenied ||
      this == MicrophonePermissionStatus.restricted;

  String get userMessage => switch (this) {
        MicrophonePermissionStatus.granted => '',
        MicrophonePermissionStatus.denied =>
          'Microphone access is needed to continue.',
        MicrophonePermissionStatus.permanentlyDenied =>
          'Microphone access is off. Enable it in Settings.',
        MicrophonePermissionStatus.restricted =>
          'Microphone access is restricted on this device.',
      };
}

/// Requests microphone access and opens the OS app-settings screen.
///
/// [requestStatus] and [openSettings] are injectable so unit tests can run
/// without the OS permission dialog.
class MicrophonePermission {
  const MicrophonePermission({
    Future<PermissionStatus> Function()? requestStatus,
    Future<bool> Function()? openSettings,
  })  : _requestStatus = requestStatus,
        _openSettings = openSettings;

  final Future<PermissionStatus> Function()? _requestStatus;
  final Future<bool> Function()? _openSettings;

  Future<MicrophonePermissionStatus> request() async {
    final request = _requestStatus ?? Permission.microphone.request;
    return MicrophonePermissionStatus.from(await request());
  }

  Future<bool> openSettings() {
    final open = _openSettings ?? openAppSettings;
    return open();
  }
}
