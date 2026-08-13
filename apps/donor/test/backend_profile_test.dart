import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_donor/generated/config.dart';
import 'package:kodama_donor/service/backend_profile_service.dart';

void main() {
  group('BackendProfile.effectiveBearerToken', () {
    test('local profile falls back to KodamaConfig.bearerToken', () {
      const p = BackendProfile(
        id: localBackendId,
        name: 'Local network',
        kind: BackendKind.local,
        builtin: true,
      );
      expect(p.effectiveBearerToken, KodamaConfig.bearerToken);
    });

    test('fixed profile with empty token does not fall back to local token', () {
      const p = BackendProfile(
        id: 'gcp-dev',
        name: 'GCP — dev',
        kind: BackendKind.fixed,
        baseUrl: 'https://dev.api.kodama.house',
        bearerToken: '',
        builtin: true,
      );
      expect(p.effectiveBearerToken, isEmpty);
    });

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
}
