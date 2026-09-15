import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

class SignInPage extends StatelessWidget {
  const SignInPage({
    super.key,
    required this.onSignIn,
    required this.onRetry,
    required this.canRedirect,
    this.message,
  });

  final VoidCallback onSignIn;
  final VoidCallback onRetry;
  final bool canRedirect;
  final String? message;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return Scaffold(
      body: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: ACard(
            padding: const EdgeInsets.all(32),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text('Kodama platform', style: text.headlineMedium),
                const SizedBox(height: 8),
                Text(
                  'Operator desk. Sign in with your Google primary account — '
                  'send-as aliases (@kodama.house, @aenimalabs.com) are not Google logins.',
                  style: text.bodyMedium,
                ),
                if (message != null) ...[
                  const SizedBox(height: 16),
                  Text(message!, style: TextStyle(color: Theme.of(context).colorScheme.error)),
                ],
                const SizedBox(height: 24),
                if (canRedirect)
                  FilledButton.icon(
                    onPressed: onSignIn,
                    icon: const Icon(Icons.login),
                    label: const Text('Sign in with Google'),
                  )
                else ...[
                  Text(
                    'This build cannot open Google sign-in. Set auth.admin_token in config and re-run '
                    '`uv run inv admin.config-gen`, or use the hosted web desk.',
                    style: text.bodySmall,
                  ),
                  const SizedBox(height: 12),
                  OutlinedButton(onPressed: onRetry, child: const Text('Retry')),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
