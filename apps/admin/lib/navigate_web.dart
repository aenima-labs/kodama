import 'package:web/web.dart' as web;

bool get canRedirect => true;

void redirectTo(String url) => web.window.location.assign(url);

String get currentLocation => web.window.location.href;
