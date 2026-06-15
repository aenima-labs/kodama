import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';

import 'package:kodama_donor/service/backend_discovery.dart';

void main() {
  group('parseTxtString', () {
    test('returns value for present key', () {
      final txt = {'service': Uint8List.fromList('kodama-api'.codeUnits)};
      expect(parseTxtString(txt, 'service'), equals('kodama-api'));
    });

    test('returns null for missing key', () {
      final txt = {'other': Uint8List.fromList('x'.codeUnits)};
      expect(parseTxtString(txt, 'service'), isNull);
    });

    test('returns null for null map', () {
      expect(parseTxtString(null, 'service'), isNull);
    });

    test('returns null for empty bytes', () {
      final txt = {'service': Uint8List(0)};
      expect(parseTxtString(txt, 'service'), isNull);
    });

    test('returns null for null value', () {
      final txt = <String, Uint8List?>{'service': null};
      expect(parseTxtString(txt, 'service'), isNull);
    });
  });

  group('parseTxtInt', () {
    test('parses numeric string value', () {
      final txt = {'api_port': Uint8List.fromList('8080'.codeUnits)};
      expect(parseTxtInt(txt, 'api_port'), equals(8080));
    });

    test('returns null for non-numeric value', () {
      final txt = {'api_port': Uint8List.fromList('not-a-number'.codeUnits)};
      expect(parseTxtInt(txt, 'api_port'), isNull);
    });

    test('returns null for missing key', () {
      final txt = <String, Uint8List?>{};
      expect(parseTxtInt(txt, 'api_port'), isNull);
    });

    test('parses livekit_port correctly', () {
      final txt = {'livekit_port': Uint8List.fromList('7880'.codeUnits)};
      expect(parseTxtInt(txt, 'livekit_port'), equals(7880));
    });
  });

  group('BackendEndpoints', () {
    test('stores apiUrl and livekitUrl', () {
      const endpoints = BackendEndpoints(
        apiUrl: 'http://192.168.1.5:8080',
        livekitUrl: 'ws://192.168.1.5:7880',
      );
      expect(endpoints.apiUrl, equals('http://192.168.1.5:8080'));
      expect(endpoints.livekitUrl, equals('ws://192.168.1.5:7880'));
    });

    test('toString includes both URLs', () {
      const endpoints = BackendEndpoints(
        apiUrl: 'http://10.0.0.1:8080',
        livekitUrl: 'ws://10.0.0.1:7880',
      );
      expect(endpoints.toString(), contains('http://10.0.0.1:8080'));
      expect(endpoints.toString(), contains('ws://10.0.0.1:7880'));
    });
  });
}
