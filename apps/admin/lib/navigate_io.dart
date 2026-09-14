/// Non-web builds cannot follow a browser redirect; sign-in there uses the
/// admin token from generated config instead.
bool get canRedirect => false;

void redirectTo(String url) {}

String get currentLocation => '/';
