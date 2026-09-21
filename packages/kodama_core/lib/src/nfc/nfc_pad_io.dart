import 'dart:async';
import 'dart:typed_data';

import 'package:nfc_manager/nfc_manager.dart';

import 'nfc_types.dart';

Future<bool> isAvailable() => NfcManager.instance.isAvailable();

Future<NfcPadRead> readPad() async {
  final tag = await _poll();
  final uid = _uidFromTag(tag);
  final publicId = _publicIdFromNdef(tag);
  await NfcManager.instance.stopSession();
  if (uid.isEmpty) {
    throw StateError('Tag had no UID');
  }
  return NfcPadRead(uid: uid, publicId: publicId);
}

Future<NfcPadWrite> writeHouseUri(String publicId) async {
  final tag = await _poll();
  final uid = _uidFromTag(tag);
  final ndef = Ndef.from(tag);
  if (ndef == null || !ndef.isWritable) {
    await NfcManager.instance.stopSession(errorMessage: 'Tag is not writable');
    throw StateError('NTAG is not NDEF-writable');
  }
  final uri = Uri.parse('https://kodama.house/t/$publicId');
  await ndef.write(NdefMessage([NdefRecord.createUri(uri)]));
  await NfcManager.instance.stopSession();
  if (uid.isEmpty) {
    throw StateError('Tag had no UID');
  }
  return NfcPadWrite(uid: uid, publicId: publicId);
}

Future<NfcTag> _poll() {
  final done = Completer<NfcTag>();
  NfcManager.instance
      .startSession(
        onDiscovered: (tag) async {
          if (!done.isCompleted) done.complete(tag);
        },
      )
      .catchError((Object e, StackTrace st) {
        if (!done.isCompleted) done.completeError(e, st);
      });
  return done.future.timeout(const Duration(seconds: 30));
}

String _uidFromTag(NfcTag tag) {
  final data = tag.data;
  for (final key in [
    'nfca',
    'nfcb',
    'nfcf',
    'nfcv',
    'iso15693',
    'mifare',
    'miFare',
  ]) {
    final block = data[key];
    if (block is Map && block['identifier'] != null) {
      return _hex(block['identifier']);
    }
  }
  return '';
}

String _publicIdFromNdef(NfcTag tag) {
  final ndef = Ndef.from(tag);
  final message = ndef?.cachedMessage;
  if (message == null) return '';
  for (final record in message.records) {
    if (record.payload.isEmpty) continue;
    final rest = String.fromCharCodes(record.payload.skip(1));
    final hay = rest.contains('://') ? rest : 'https://kodama.house/$rest';
    final uri = Uri.tryParse(hay);
    if (uri == null) continue;
    final parts = uri.path.split('/');
    final i = parts.indexOf('t');
    if (i >= 0 && i + 1 < parts.length) return parts[i + 1];
  }
  return '';
}

String _hex(Object raw) {
  if (raw is Uint8List) {
    return raw
        .map((b) => b.toRadixString(16).padLeft(2, '0'))
        .join()
        .toUpperCase();
  }
  if (raw is List) {
    return raw
        .map((b) => (b as int).toRadixString(16).padLeft(2, '0'))
        .join()
        .toUpperCase();
  }
  return raw.toString().toUpperCase();
}
