import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_donor/service/donor_live.dart';

void main() {
  group('onboarding.progress logging', () {
    // Validates the JSON structure the Go backend emits and how it reads in
    // the activity log.
    test('in-progress message has correct shape', () {
      final msg = jsonEncode({
        'type': 'onboarding.progress',
        'complete': false,
        'section': 'introduction',
        'node_id': 'ask_preferred_name',
        'goal': 'Ask what the donor would like to be called...',
      });
      final decoded = jsonDecode(msg) as Map<String, dynamic>;
      expect(decoded['type'], 'onboarding.progress');
      expect(decoded['complete'], isFalse);
      expect(
        formatOnboardingProgressLog(decoded),
        'Onboarding — introduction / ask_preferred_name',
      );
    });

    test('complete message reads as complete', () {
      final msg = jsonEncode({'type': 'onboarding.progress', 'complete': true});
      final decoded = jsonDecode(msg) as Map<String, dynamic>;
      expect(formatOnboardingProgressLog(decoded), 'Onboarding — complete');
    });

    test('form chip includes answered/total/ref', () {
      final msg = jsonEncode({
        'type': 'onboarding.progress',
        'complete': false,
        'section': 'questionnaire',
        'node_id': 'hexaco_form',
        'goal': 'Work through the statements.',
        'ref': 'hexaco-pi-r',
        'answered': 12,
        'total': 100,
      });
      final decoded = jsonDecode(msg) as Map<String, dynamic>;
      expect(
        formatOnboardingProgressLog(decoded),
        'Onboarding — questionnaire / hexaco_form · hexaco-pi-r · 12/100',
      );
    });
  });

  group('QuestionnaireFocusCache', () {
    test('payload is null until set, and again after clear', () {
      final cache = QuestionnaireFocusCache();
      expect(cache.hasFocus, isFalse);
      expect(cache.payload(), isNull);

      cache.set(
        ref: 'hexaco-pi-r',
        itemId: '42',
        text: 'I enjoy being around other people.',
      );
      expect(cache.hasFocus, isTrue);
      expect(cache.payload(), {
        'type': 'questionnaire.focus',
        'ref': 'hexaco-pi-r',
        'item_id': '42',
        'text': 'I enjoy being around other people.',
      });

      cache.clear();
      expect(cache.hasFocus, isFalse);
      expect(cache.payload(), isNull);
    });

    test('survives a reconnect-shaped rewrite of the same item', () {
      final cache = QuestionnaireFocusCache();
      cache.set(ref: 'hexaco-pi-r', itemId: '1', text: 'Q1');
      // Room gone, form still mounted — flush would no-op, cache stays.
      expect(cache.payload()?['item_id'], '1');
      cache.set(ref: 'hexaco-pi-r', itemId: '1', text: 'Q1');
      expect(cache.payload()?['type'], 'questionnaire.focus');
    });
  });

  group('MediaFocusCache', () {
    test('payload mirrors what was set and clears', () {
      final cache = MediaFocusCache();
      expect(cache.payload(), isNull);
      cache.set(filenames: ['a.jpg'], text: 'hi', analysis: 'x', nudge: true);
      expect(cache.payload(), {
        'type': 'media.focus',
        'filenames': ['a.jpg'],
        'text': 'hi',
        'analysis': 'x',
        'nudge': true,
      });
      cache.clear();
      expect(cache.hasFocus, isFalse);
    });
  });
}
