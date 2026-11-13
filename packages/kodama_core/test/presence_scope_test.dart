import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

void main() {
  final people = [
    PresenceProfile(
      id: 'aino',
      slug: 'donor-aina',
      displayName: 'Aino Kaarnisto',
      createdAt: DateTime.utc(2026, 11, 2),
    ),
    PresenceProfile(
      id: 'arnold',
      slug: 'arnold-schwarzenegger',
      displayName: 'Arnold Schwarzenegger',
      createdAt: DateTime.utc(2026, 9, 1),
    ),
  ];

  test('a static token still lists every presence', () {
    expect(
      presencesVisibleToToken(
        people: people,
        deviceToken: null,
        boundSlug: null,
      ).map((p) => p.slug),
      ['donor-aina', 'arnold-schwarzenegger'],
    );
  });

  test('a passkey token lists only its presence', () {
    expect(
      presencesVisibleToToken(
        people: people,
        deviceToken: 'device-token',
        boundSlug: 'donor-aina',
      ).map((p) => p.slug),
      ['donor-aina'],
    );
  });

  test('a passkey with no bound presence lists nobody', () {
    expect(
      presencesVisibleToToken(
        people: people,
        deviceToken: 'device-token',
        boundSlug: '',
      ),
      isEmpty,
    );
  });
}
