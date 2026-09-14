import 'nfc_types.dart';

Future<bool> isAvailable() async => false;

Future<NfcPadRead> readPad() async {
  throw UnsupportedError('NFC is not available on this platform');
}

Future<NfcPadWrite> writeHouseUri(String publicId) async {
  throw UnsupportedError('NFC is not available on this platform');
}
