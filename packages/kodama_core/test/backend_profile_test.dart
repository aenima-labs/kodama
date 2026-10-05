import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  group('BackendProfile.effectiveBearerToken', () {
    test('local profile falls back to KodamaConfig.current.bearerToken', () {
      const p = BackendProfile(
        id: localBackendId,
        name: 'Local network',
        kind: BackendKind.local,
        builtin: true,
      );
      expect(p.effectiveBearerToken, KodamaConfig.current.bearerToken);
    });

    test(
      'fixed profile with empty token does not fall back to local token',
      () {
        const p = BackendProfile(
          id: 'gcp-dev',
          name: 'GCP — dev',
          kind: BackendKind.fixed,
          baseUrl: 'https://dev.api.kodama.house',
          bearerToken: '',
          builtin: true,
        );
        expect(p.effectiveBearerToken, isEmpty);
      },
    );

    test('fixed profile uses its own baked token', () {
      const p = BackendProfile(
        id: 'gcp-dev',
        name: 'GCP — dev',
        kind: BackendKind.fixed,
        baseUrl: 'https://dev.api.kodama.house',
        bearerToken: 'hosted-token',
        builtin: true,
      );
      expect(p.effectiveBearerToken, 'hosted-token');
    });
  });

  group('BackendProfile.houseLabel', () {
    test('maps builtin ids to Here / Dev / Prod', () {
      expect(
        const BackendProfile(
          id: localBackendId,
          name: 'Local network',
          kind: BackendKind.local,
          builtin: true,
        ).houseLabel,
        'Here',
      );
      expect(
        const BackendProfile(
          id: 'gcp-dev',
          name: 'GCP — dev',
          kind: BackendKind.fixed,
          builtin: true,
        ).houseLabel,
        'Dev',
      );
      expect(
        const BackendProfile(
          id: 'gcp-prod',
          name: 'GCP — prod',
          kind: BackendKind.fixed,
          builtin: true,
        ).houseLabel,
        'Prod',
      );
    });

    test('local houses offer local models; hosted houses do not', () {
      expect(
        const BackendProfile(
          id: localBackendId,
          name: 'Local network',
          kind: BackendKind.local,
        ).offersLocalModels,
        isTrue,
      );
      expect(
        const BackendProfile(
          id: localhostBackendId,
          name: 'Local API',
          kind: BackendKind.fixed,
          baseUrl: 'http://localhost:8080',
        ).offersLocalModels,
        isTrue,
      );
      expect(
        const BackendProfile(
          id: 'gcp-dev',
          name: 'GCP — dev',
          kind: BackendKind.fixed,
          baseUrl: 'https://dev.api.kodama.house',
        ).offersLocalModels,
        isFalse,
      );
      expect(
        const BackendProfile(
          id: 'gcp-prod',
          name: 'GCP — prod',
          kind: BackendKind.fixed,
          baseUrl: 'https://api.kodama.house',
        ).offersLocalModels,
        isFalse,
      );
    });

    test('custom houses keep their name', () {
      const p = BackendProfile(
        id: 'custom-1',
        name: 'Staging',
        kind: BackendKind.fixed,
        baseUrl: 'https://staging.example',
      );
      expect(p.houseLabel, 'Staging');
    });
  });

  group('BackendProfileStore list', () {
    test('ignores leftover custom profiles in SharedPreferences', () async {
      SharedPreferences.setMockInitialValues({
        'kodama_backend_profiles':
            '[{"id":"custom-1","name":"Staging","kind":"fixed","baseUrl":"https://staging.example","builtin":false}]',
      });
      const store = BackendProfileStore();
      final ids = (await store.list()).map((p) => p.id);
      expect(ids, isNot(contains('custom-1')));
    });
  });

  group('LastPresence', () {
    test('visibleName prefers displayName then slug', () {
      expect(
        const LastPresence(
          slug: 'donor-elias',
          displayName: 'Elias Karvonen',
        ).visibleName,
        'Elias Karvonen',
      );
      expect(
        const LastPresence(slug: 'donor-elias').visibleName,
        'donor-elias',
      );
    });

    test('fromJson reads the object form and the legacy slug string', () {
      expect(
        LastPresence.fromJson({'slug': 'arnold', 'displayName': 'Arnold'}).slug,
        'arnold',
      );
      expect(LastPresence.fromJson('donor-elias').slug, 'donor-elias');
      expect(LastPresence.fromJson('donor-elias').displayName, isEmpty);
    });
  });

  group('effectiveSelectedBackendId', () {
    test('forceBackendId wins over a persisted local house', () {
      expect(
        effectiveSelectedBackendId(
          forceBackendId: 'gcp-dev',
          persistedId: localBackendId,
          fallback: localBackendId,
        ),
        'gcp-dev',
      );
    });

    test('persisted id wins when force is empty', () {
      expect(
        effectiveSelectedBackendId(
          forceBackendId: '',
          persistedId: 'gcp-prod',
          fallback: localBackendId,
        ),
        'gcp-prod',
      );
    });

    test('falls back when nothing is persisted', () {
      expect(
        effectiveSelectedBackendId(
          forceBackendId: '',
          persistedId: null,
          fallback: 'gcp-dev',
        ),
        'gcp-dev',
      );
    });
  });

  group('BackendProfileStore last presence', () {
    setUp(() {
      SharedPreferences.setMockInitialValues({});
    });

    test(
      'returns null when nothing has been saved — no donor-elias fallback',
      () async {
        const store = BackendProfileStore();
        expect(await store.lastPresence(localBackendId), isNull);
        expect(await store.lastProfileSlug(localBackendId), isNull);
      },
    );

    test('round-trips slug and displayName per house', () async {
      const store = BackendProfileStore();
      await store.setLastPresence(
        localBackendId,
        const LastPresence(slug: 'donor-elias', displayName: 'Elias Karvonen'),
      );
      await store.setLastPresence(
        'gcp-dev',
        const LastPresence(slug: 'arnold', displayName: 'Arnold'),
      );

      final local = await store.lastPresence(localBackendId);
      expect(local?.slug, 'donor-elias');
      expect(local?.displayName, 'Elias Karvonen');
      expect((await store.lastPresence('gcp-dev'))?.slug, 'arnold');
    });

    test('migrates a legacy slug-string map', () async {
      SharedPreferences.setMockInitialValues({
        'kodama_backend_last_profile': '{"local":"donor-elias"}',
      });
      const store = BackendProfileStore();
      final last = await store.lastPresence(localBackendId);
      expect(last?.slug, 'donor-elias');
      expect(last?.displayName, isEmpty);
    });
  });
  group('legacy listener build-default ids', () {
    tearDown(() => KodamaConfig.install(const KodamaConfig()));

    test('selection moves to the build default backend', () async {
      KodamaConfig.install(const KodamaConfig(defaultBackendId: 'gcp-dev'));
      SharedPreferences.setMockInitialValues({
        'kodama_backend_selected_id': legacyBuildDefaultBackendId,
      });
      expect(await const BackendProfileStore().selectedId(), 'gcp-dev');
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getString('kodama_backend_selected_id'), 'gcp-dev');
    });

    test('last presence follows the selection and the old key is gone', () async {
      KodamaConfig.install(const KodamaConfig(defaultBackendId: 'gcp-dev'));
      SharedPreferences.setMockInitialValues({
        'kodama_backend_last_profile':
            '{"build-default":{"slug":"arnold","displayName":"Arnold"}}',
      });
      const store = BackendProfileStore();
      final last = await store.lastPresence('gcp-dev');
      expect(last?.slug, 'arnold');
      expect(last?.displayName, 'Arnold');
      expect(await store.lastPresence(legacyBuildDefaultBackendId), isNull);
    });

    test('an existing entry for the target house is not overwritten', () async {
      KodamaConfig.install(const KodamaConfig(defaultBackendId: 'gcp-dev'));
      SharedPreferences.setMockInitialValues({
        'kodama_backend_last_profile':
            '{"build-default":{"slug":"old"},"gcp-dev":{"slug":"kept"}}',
      });
      expect(
        (await const BackendProfileStore().lastPresence('gcp-dev'))?.slug,
        'kept',
      );
    });

    test('without a default id the legacy selection becomes local', () async {
      SharedPreferences.setMockInitialValues({
        'kodama_backend_selected_id': legacyBuildDefaultBackendId,
      });
      expect(
        await const BackendProfileStore().selectedId(),
        localBackendId,
      );
    });
  });
}
