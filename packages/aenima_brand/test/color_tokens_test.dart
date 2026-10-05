import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  final themes = {
    'dark': AenimaColors.dark(),
    'light': AenimaColors.light(),
    'kodama dark': AenimaColors.kodama(),
    'kodama light': AenimaColors.kodama(brightness: Brightness.light),
  };

  group('fixed surfaces', () {
    test('media and QR colors are the same in every theme', () {
      final first = themes.values.first;
      for (final entry in themes.entries) {
        final c = entry.value;
        expect(c.mediaBackdrop, first.mediaBackdrop, reason: entry.key);
        expect(c.onMedia, first.onMedia, reason: entry.key);
        expect(c.mediaScrim, first.mediaScrim, reason: entry.key);
        expect(c.onMediaMuted, first.onMediaMuted, reason: entry.key);
        expect(c.qrSurface, first.qrSurface, reason: entry.key);
        expect(c.shadow, first.shadow, reason: entry.key);
      }
    });

    test('media reads light on dark and the QR zone stays light', () {
      final c = AenimaColors.kodama(brightness: Brightness.light);
      expect(c.mediaBackdrop.computeLuminance(), lessThan(0.05));
      expect(c.onMedia.computeLuminance(), greaterThan(0.9));
      expect(c.onMediaMuted.a, closeTo(0.7, 0.01));
      expect(c.mediaScrim.a, closeTo(0.87, 0.01));
      expect(c.qrSurface.computeLuminance(), greaterThan(0.9));
    });

    test('copyWith and lerp carry the new tokens', () {
      final base = AenimaColors.dark();
      final changed = base.copyWith(qrSurface: const Color(0xFFEEEEEE));
      expect(changed.qrSurface, const Color(0xFFEEEEEE));
      expect(changed.mediaBackdrop, base.mediaBackdrop);
      final mid = base.lerp(changed, 1);
      expect(mid.qrSurface, const Color(0xFFEEEEEE));
    });
  });

  group('Kodama register', () {
    test('ink reads against the ground on both papers', () {
      final dark = AenimaColors.kodama();
      final light = AenimaColors.kodama(brightness: Brightness.light);
      expect(dark.textPrimary, KodamaColors.mark);
      expect(dark.background, KodamaColors.background);
      expect(light.textPrimary, KodamaColors.background);
      expect(light.background, KodamaColors.mark);
    });

    test('stardust motes are gold tints that differ per paper', () {
      expect(KodamaColors.goldDeep, isNot(KodamaColors.goldPale));
      expect(
        KodamaColors.goldPale.computeLuminance(),
        greaterThan(KodamaColors.goldDeep.computeLuminance()),
      );
    });

    test('the icon gold is brighter than the accent ochre', () {
      expect(
        KodamaColors.gold.computeLuminance(),
        greaterThan(KodamaColors.accent.computeLuminance()),
      );
    });
  });

  group('PaintMask', () {
    test('coverage carries only alpha', () {
      final c = PaintMask.coverage(0.4);
      expect(c.a, closeTo(0.4, 0.01));
      expect(c.r, 0);
      expect(c.g, 0);
      expect(c.b, 0);
    });

    test('gray helpers are opaque and equal across scales', () {
      expect(PaintMask.grey(1), PaintMask.greyByte(255));
      expect(PaintMask.greyByte(0).a, 1);
      expect(PaintMask.spriteFalloff, hasLength(5));
      expect(PaintMask.spriteFalloff.last, PaintMask.clear);
    });
  });
}
