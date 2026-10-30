import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

void main() {
  tearDown(() => KodamaConfig.install(const KodamaConfig()));

  test('defaults are empty so package tests run without a generated file', () {
    final c = KodamaConfig.current;
    expect(c.role, KodamaRole.donor);
    expect(c.apiPort, 8080);
    expect(c.livekitPort, 7880);
    expect(c.useTls, isFalse);
    expect(c.bearerToken, isEmpty);
    expect(c.gcpDevBearerToken, isEmpty);
    expect(c.forceBackendId, isEmpty);
  });

  test('install replaces the process-wide config and the provider follows', () {
    KodamaConfig.install(
      const KodamaConfig(role: KodamaRole.listener, bearerToken: 'tok'),
    );
    final container = ProviderContainer();
    addTearDown(container.dispose);
    expect(KodamaConfig.current.role, KodamaRole.listener);
    expect(container.read(kodamaConfigProvider).bearerToken, 'tok');
  });

  test('a provider override wins over the installed config', () {
    final container = ProviderContainer(
      overrides: [
        kodamaConfigProvider.overrideWithValue(
          const KodamaConfig(bearerToken: 'override'),
        ),
      ],
    );
    addTearDown(container.dispose);
    expect(container.read(kodamaConfigProvider).bearerToken, 'override');
  });

  test('roles carry distinct wire names, schemes and web hosts', () {
    expect(KodamaRole.donor.wire, 'donor');
    expect(KodamaRole.donor.linkScheme, 'kodama-donor');
    expect(KodamaRole.donor.webHost, 'donor.kodama.house');
    expect(KodamaRole.listener.wire, 'listener');
    expect(KodamaRole.listener.linkScheme, 'kodama-listener');
    expect(KodamaRole.listener.webDevHost, 'dev.listener.kodama.house');
  });
}
