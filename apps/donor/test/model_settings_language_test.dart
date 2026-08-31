import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Model settings STT section has provider and model, not a language field', () {
    final src = File('lib/screen/model_settings_screen.dart').readAsStringSync();
    expect(src, contains("title: 'Speech-to-text (STT)'"));
    expect(src, contains('onProviderChanged'));
    expect(src, contains('onModelChanged'));
    expect(src, isNot(contains('Language (e.g.')));
    expect(src, isNot(contains('_TextSettingRow')));
  });
}
