/// Result of reading a physical NTAG215 (UID + optional NDEF URI public id).
class NfcPadRead {
  final String uid;
  final String publicId;

  const NfcPadRead({required this.uid, this.publicId = ''});
}

/// Result of programming a pad: factory UID and the public id written as NDEF.
class NfcPadWrite {
  final String uid;
  final String publicId;

  const NfcPadWrite({required this.uid, required this.publicId});
}
