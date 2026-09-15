import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_listener/generated/config.dart';
import 'package:kodama_listener/service/backend_profile_service.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  group('BackendProfile.effectiveBearerToken', () {
    test('build-default falls back to KodamaConfig.bearerToken', () {
      const p = BackendProfile(
        id: buildDefaultBackendId,
        name: 'Build default',
        baseUrl: 'http://localhost:8080',
        builtin: true,
      );
      expect(p.effectiveBearerToken, KodamaConfig.bearerToken);
    });

    test('GCP builtin with empty token does not fall back to default', () {
      const p = BackendProfile(
        id: 'gcp-dev',
        name: 'GCP — dev',
        baseUrl: 'https://dev.api.kodama.house',
        bearerToken: '',
        builtin: true,
      );
      expect(p.effectiveBearerToken, isEmpty);
    });

    test('GCP builtin uses its own baked token', () {
      const p = BackendProfile(
        id: 'gcp-dev',
        name: 'GCP — dev',
        baseUrl: 'https://dev.api.kodama.house',
        bearerToken: 'hosted-token',
        builtin: true,
      );
      expect(p.effectiveBearerToken, 'hosted-token');
    });

    test('custom profile with empty token falls back to default', () {
      const p = BackendProfile(
        id: 'custom-1',
        name: 'Custom',
        baseUrl: 'https://example.test',
      );
      expect(p.effectiveBearerToken, KodamaConfig.bearerToken);
    });
  });

  group('BackendProfile.houseLabel', () {
    test('maps localhost build-default to Here', () {
      const p = BackendProfile(
        id: buildDefaultBackendId,
        name: 'Build default',
        baseUrl: 'http://localhost:8080',
        builtin: true,
      );
      expect(p.houseLabel, 'Here');
    });

    test('maps gcp builtins to Dev / Prod', () {
      expect(
        const BackendProfile(
          id: 'gcp-dev',
          name: 'GCP — dev',
          baseUrl: 'https://dev.api.kodama.house',
          builtin: true,
        ).houseLabel,
        'Dev',
      );
      expect(
        const BackendProfile(
          id: 'gcp-prod',
          name: 'GCP — prod',
          baseUrl: 'https://api.kodama.house',
          builtin: true,
        ).houseLabel,
        'Prod',
      );
    });
  });

  group('effectiveSelectedBackendId', () {
    test('forceBackendId wins over a persisted local house', () {
      expect(
        effectiveSelectedBackendId(
          forceBackendId: 'gcp-dev',
          persistedId: buildDefaultBackendId,
          fallback: buildDefaultBackendId,
        ),
        'gcp-dev',
      );
    });

    test('persisted id wins when force is empty', () {
      expect(
        effectiveSelectedBackendId(
          forceBackendId: '',
          persistedId: 'gcp-prod',
          fallback: buildDefaultBackendId,
        ),
        'gcp-prod',
      );
    });
  });

  group('BackendProfileStore list', () {
    test('ignores leftover custom profiles in SharedPreferences', () async {
      SharedPreferences.setMockInitialValues({
        'kodama_backend_profiles':
            '[{"id":"custom-1","name":"Staging","baseUrl":"https://staging.example","builtin":false}]',
      });
      const store = BackendProfileStore();
      final ids = (await store.list()).map((p) => p.id);
      expect(ids, isNot(contains('custom-1')));
    });
  });

  group('BackendProfileStore last presence', () {
    setUp(() {
      SharedPreferences.setMockInitialValues({});
    });

    test('returns null when nothing has been saved — no donor-elias fallback',
        () async {
      const store = BackendProfileStore();
      expect(await store.lastPresence(buildDefaultBackendId), isNull);
      expect(await store.lastProfileSlug(buildDefaultBackendId), isNull);
    });

    test('round-trips slug and displayName per house', () async {
      const store = BackendProfileStore();
      await store.setLastPresence(
        buildDefaultBackendId,
        const LastPresence(slug: 'donor-elias', displayName: 'Elias Karvonen'),
      );
      final last = await store.lastPresence(buildDefaultBackendId);
      expect(last?.slug, 'donor-elias');
      expect(last?.displayName, 'Elias Karvonen');
    });
  });
}

