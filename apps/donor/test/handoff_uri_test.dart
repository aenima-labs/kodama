import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_donor/service/web_runtime.dart';

void main() {
  group('parseHandoffCode', () {
    test('https universal link', () {
      expect(
        parseHandoffCode(
          Uri.parse('https://donor.kodama.house/l/handoff/ABC123XY'),
        ),
        'ABC123XY',
      );
    });

    test('custom scheme with path', () {
      expect(
        parseHandoffCode(Uri.parse('kodama-donor://handoff/ABC123XY')),
        'ABC123XY',
      );
    });

    test('custom scheme with query', () {
      expect(
        parseHandoffCode(Uri.parse('kodama-donor://handoff?code=abc123xy')),
        'ABC123XY',
      );
    });

    test('unrelated uri', () {
      expect(
        parseHandoffCode(Uri.parse('https://donor.kodama.house/')),
        isNull,
      );
    });
  });
}
