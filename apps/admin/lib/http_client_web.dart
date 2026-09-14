import 'package:http/browser_client.dart';
import 'package:http/http.dart' as http;

/// Browser client that sends the platform session cookie with every request.
http.Client createHttpClient() => BrowserClient()..withCredentials = true;
