import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_listener/generated/config.dart';
import 'package:kodama_listener/service/backend_profile_service.dart';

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
}
