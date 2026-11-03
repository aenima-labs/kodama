import 'web_primary_button_stub.dart'
    if (dart.library.html) 'web_primary_button_web.dart'
    if (dart.library.js_interop) 'web_primary_button_web.dart'
    as impl;

/// A browser pointer went up or was cancelled, with the DOM pointer id and
/// `pointerType` (`mouse`, `touch`, `pen`).
typedef WebPrimaryRelease = void Function(int pointerId, String pointerType);

/// Whether the browser's primary button is still down.
///
/// Always false off the web. On the web this follows pointerdown / pointerup,
/// and it does not trust a `pointermove` that reports `buttons: 0` — Chrome
/// and Safari emit those while a trackpad button is still held.
bool get webPrimaryButtonDown => impl.webPrimaryButtonDown;

/// Starts listening for the real button state. No-op off the web.
void ensureWebPrimaryButtonTracker() => impl.ensureWebPrimaryButtonTracker();

/// Records that a Flutter pointer-down just opened a hold, before the next
/// DOM event arrives.
void markWebPrimaryButtonDown() => impl.markWebPrimaryButtonDown();

void addWebPrimaryReleaseListener(WebPrimaryRelease listener) =>
    impl.addWebPrimaryReleaseListener(listener);

void removeWebPrimaryReleaseListener(WebPrimaryRelease listener) =>
    impl.removeWebPrimaryReleaseListener(listener);
