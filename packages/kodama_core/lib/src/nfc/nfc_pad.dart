import 'nfc_pad_stub.dart' if (dart.library.io) 'nfc_pad_io.dart' as impl;
import 'nfc_types.dart';

export 'nfc_types.dart';

class NfcPad {
  static Future<bool> isAvailable() => impl.isAvailable();

  /// Read UID (and NDEF URI path /t/{public_id} if present).
  static Future<NfcPadRead> read() => impl.readPad();

  /// Write `https://kodama.house/t/{publicId}` and return the factory UID.
  static Future<NfcPadWrite> writeHouseUri(String publicId) =>
      impl.writeHouseUri(publicId);
}
