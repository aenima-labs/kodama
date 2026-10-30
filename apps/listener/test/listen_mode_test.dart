import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';
import 'package:kodama_listener/main.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() {
    SharedPreferences.setMockInitialValues({
      'kodama_listen_mode': 'hold',
      'kodama_backend_selected_id': 'gcp-dev',
      'kodama_backend_last_profile':
          '{"gcp-dev":{"slug":"donor-elias","displayName":"Elias"}}',
    });
    KodamaConfig.install(
      const KodamaConfig(
        role: KodamaRole.listener,
        defaultBackendId: 'gcp-dev',
        gcpDevBearerToken: 'test-token',
      ),
    );
  });

  tearDown(() => KodamaConfig.install(const KodamaConfig()));

  testWidgets('an idle session hides the listen button even in hold mode', (
    tester,
  ) async {
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.byType(DraggableListenButton), findsNothing);
    expect(find.byType(ListenButton), findsNothing);
    await tester.pump(const Duration(seconds: 30));
  });
}
