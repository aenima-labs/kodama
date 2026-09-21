import Flutter
import UIKit

/// Defers the top-edge system gesture so Control Center needs a second swipe
/// instead of stealing the first-tab press on the right-edge pane rail.
@objc class KodamaFlutterViewController: FlutterViewController {
  override var preferredScreenEdgesDeferringSystemGestures: UIRectEdge {
    return super.preferredScreenEdgesDeferringSystemGestures.union(.top)
  }
}
