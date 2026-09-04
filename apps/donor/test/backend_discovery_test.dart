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

  group('normalizeDiscoveredHost', () {
    test('collapses doubled .local suffix', () {
      expect(
        normalizeDiscoveredHost('antons-mainbook-pro.local.local'),
        'antons-mainbook-pro.local',
      );
    });

    test('strips a trailing dot then collapses', () {
      expect(
        normalizeDiscoveredHost('antons-mainbook-pro.local.local.'),
        'antons-mainbook-pro.local',
      );
    });

    test('leaves a single .local suffix alone', () {
      expect(normalizeDiscoveredHost('macbook.local'), 'macbook.local');
    });

    test('leaves a plain hostname alone', () {
      expect(normalizeDiscoveredHost('macbook'), 'macbook');
    });

    test('collapses more than two .local suffixes', () {
      expect(
        normalizeDiscoveredHost('macbook.local.local.local'),
        'macbook.local',
      );
    });
  });

  group('isBonjourHost', () {
    test('detects a .local name', () {
      expect(isBonjourHost('Antons-MainBook-Pro.local'), isTrue);
    });

    test('detects a trailing-dot .local name', () {
      expect(isBonjourHost('macbook.local.'), isTrue);
    });

    test('rejects a LAN IP', () {
      expect(isBonjourHost('192.168.1.5'), isFalse);
    });

    test('rejects a public hostname', () {
      expect(isBonjourHost('api.kodama.house'), isFalse);
    });
  });

  group('looksLikeIPv4', () {
    test('accepts a dotted quad', () {
      expect(looksLikeIPv4('10.0.0.12'), isTrue);
    });

    test('rejects octets above 255', () {
      expect(looksLikeIPv4('192.168.1.256'), isFalse);
    });

    test('rejects a hostname', () {
      expect(looksLikeIPv4('Antons-MainBook-Pro.local'), isFalse);
    });
  });

  group('pickConnectableHost', () {
    test('prefers IPv4 over the Bonjour hostname', () {
      expect(
        pickConnectableHost(
          addresses: ['Antons-MainBook-Pro.local', '10.0.0.12'],
          host: 'Antons-MainBook-Pro.local',
        ),
        '10.0.0.12',
      );
    });

    test('skips IPv6 and uses IPv4', () {
      expect(
        pickConnectableHost(
          addresses: ['fe80::1', '10.0.0.12'],
          host: 'macbook.local',
        ),
        '10.0.0.12',
      );
    });

    test('falls back to the hostname when no IPv4 is present', () {
      expect(
        pickConnectableHost(
          addresses: ['fe80::1'],
          host: 'Antons-MainBook-Pro.local.',
        ),
        'Antons-MainBook-Pro.local',
      );
    });
  });

  group('hostPreservingCase', () {
    test('keeps mixed-case Bonjour names that Uri.host would lowercase', () {
      const url = 'http://Antons-MainBook-Pro.local:8080';
      expect(Uri.parse(url).host, 'antons-mainbook-pro.local');
      expect(hostPreservingCase(url), 'Antons-MainBook-Pro.local');
    });

    test('strips the port from an IPv4 URL', () {
      expect(hostPreservingCase('http://192.168.1.5:8080'), '192.168.1.5');
    });

    test('returns null for a non-URL', () {
      expect(hostPreservingCase('not-a-url'), isNull);
    });
  });
}
