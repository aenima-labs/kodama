import AuthenticationServices

#if os(iOS)
import Flutter
import UIKit
#else
import FlutterMacOS
import AppKit
#endif

/// Passkeys through AuthenticationServices. Options and credentials cross
/// the channel as WebAuthn JSON strings with base64url fields: the shapes the
/// web app passes to navigator.credentials and go-webauthn reads.
public class KodamaPasskeysPlugin: NSObject, FlutterPlugin {
  public static func register(with registrar: FlutterPluginRegistrar) {
    #if os(iOS)
    let messenger = registrar.messenger()
    #else
    let messenger = registrar.messenger
    #endif
    let channel = FlutterMethodChannel(name: "app.kodama/passkeys", binaryMessenger: messenger)
    registrar.addMethodCallDelegate(KodamaPasskeysPlugin(), channel: channel)
  }

  /// The ceremony on screen; AuthenticationServices holds its delegate weakly.
  private var pending: Ceremony?

  public func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard call.method == "create" || call.method == "get" else {
      result(FlutterMethodNotImplemented)
      return
    }
    if pending != nil {
      result(FlutterError(code: "busy", message: "A passkey request is already open.", details: nil))
      return
    }
    do {
      let options = try PasskeyJSON.object(call.arguments as? String)
      let request = call.method == "create"
        ? try PasskeyJSON.registrationRequest(options)
        : try PasskeyJSON.assertionRequest(options)
      let ceremony = Ceremony { [weak self] reply in
        self?.pending = nil
        result(reply)
      }
      pending = ceremony
      ceremony.perform(request)
    } catch let error as PasskeyError {
      result(FlutterError(code: "bad_options", message: error.message, details: nil))
    } catch {
      result(FlutterError(code: "bad_options", message: error.localizedDescription, details: nil))
    }
  }
}

struct PasskeyError: Error {
  let message: String
}

private final class Ceremony: NSObject, ASAuthorizationControllerDelegate,
  ASAuthorizationControllerPresentationContextProviding
{
  private let finish: (Any?) -> Void
  private var controller: ASAuthorizationController?

  init(finish: @escaping (Any?) -> Void) {
    self.finish = finish
  }

  func perform(_ request: ASAuthorizationRequest) {
    let controller = ASAuthorizationController(authorizationRequests: [request])
    controller.delegate = self
    controller.presentationContextProvider = self
    self.controller = controller
    controller.performRequests()
  }

  func authorizationController(
    controller: ASAuthorizationController,
    didCompleteWithAuthorization authorization: ASAuthorization
  ) {
    do {
      finish(try PasskeyJSON.string(PasskeyJSON.credential(authorization.credential)))
    } catch let error as PasskeyError {
      finish(FlutterError(code: "failed", message: error.message, details: nil))
    } catch {
      finish(FlutterError(code: "failed", message: error.localizedDescription, details: nil))
    }
  }

  func authorizationController(controller: ASAuthorizationController, didCompleteWithError error: Error) {
    if let auth = error as? ASAuthorizationError, auth.code == .canceled {
      finish(FlutterError(code: "cancelled", message: "No passkey was chosen.", details: nil))
      return
    }
    finish(FlutterError(code: "failed", message: error.localizedDescription, details: nil))
  }

  func presentationAnchor(for controller: ASAuthorizationController) -> ASPresentationAnchor {
    #if os(iOS)
    let windows = UIApplication.shared.connectedScenes
      .compactMap { $0 as? UIWindowScene }
      .flatMap { $0.windows }
    return windows.first { $0.isKeyWindow } ?? windows.first ?? ASPresentationAnchor()
    #else
    let app = NSApplication.shared
    return app.keyWindow ?? app.mainWindow ?? app.windows.first ?? ASPresentationAnchor()
    #endif
  }
}

/// WebAuthn JSON in, AuthenticationServices requests out, and back.
enum PasskeyJSON {
  static func object(_ text: String?) throws -> [String: Any] {
    guard let data = text?.data(using: .utf8),
      let object = try JSONSerialization.jsonObject(with: data) as? [String: Any]
    else { throw PasskeyError(message: "Passkey options are not a JSON object.") }
    return object
  }

  static func string(_ object: [String: Any]) throws -> String {
    let data = try JSONSerialization.data(withJSONObject: object)
    return String(decoding: data, as: UTF8.self)
  }

  static func registrationRequest(_ options: [String: Any]) throws -> ASAuthorizationRequest {
    guard let rp = options["rp"] as? [String: Any], let rpId = rp["id"] as? String,
      let user = options["user"] as? [String: Any],
      let userId = bytes(user["id"]), let name = user["name"] as? String,
      let challenge = bytes(options["challenge"])
    else { throw PasskeyError(message: "Creation options need rp.id, user.id, user.name and a challenge.") }

    let provider = ASAuthorizationPlatformPublicKeyCredentialProvider(relyingPartyIdentifier: rpId)
    let request = provider.createCredentialRegistrationRequest(challenge: challenge, name: name, userID: userId)
    if let selection = options["authenticatorSelection"] as? [String: Any],
      let verification = selection["userVerification"] as? String
    {
      request.userVerificationPreference = .init(rawValue: verification)
    }
    if let attestation = options["attestation"] as? String {
      request.attestationPreference = .init(rawValue: attestation)
    }
    if #available(iOS 17.4, macOS 14.4, *) {
      request.excludedCredentials = descriptors(options["excludeCredentials"])
    }
    return request
  }

  static func assertionRequest(_ options: [String: Any]) throws -> ASAuthorizationRequest {
    guard let rpId = options["rpId"] as? String, let challenge = bytes(options["challenge"]) else {
      throw PasskeyError(message: "Request options need rpId and a challenge.")
    }
    let provider = ASAuthorizationPlatformPublicKeyCredentialProvider(relyingPartyIdentifier: rpId)
    let request = provider.createCredentialAssertionRequest(challenge: challenge)
    request.allowedCredentials = descriptors(options["allowCredentials"])
    if let verification = options["userVerification"] as? String {
      request.userVerificationPreference = .init(rawValue: verification)
    }
    return request
  }

  static func credential(_ credential: ASAuthorizationCredential) throws -> [String: Any] {
    switch credential {
    case let registration as ASAuthorizationPlatformPublicKeyCredentialRegistration:
      guard let attestation = registration.rawAttestationObject else {
        throw PasskeyError(message: "The new passkey came back without an attestation object.")
      }
      return envelope(
        id: registration.credentialID,
        response: [
          "clientDataJSON": base64url(registration.rawClientDataJSON),
          "attestationObject": base64url(attestation),
          "transports": ["hybrid", "internal"],
        ])
    case let assertion as ASAuthorizationPlatformPublicKeyCredentialAssertion:
      var response: [String: Any] = [
        "clientDataJSON": base64url(assertion.rawClientDataJSON),
        "authenticatorData": base64url(assertion.rawAuthenticatorData),
        "signature": base64url(assertion.signature),
      ]
      if !assertion.userID.isEmpty {
        response["userHandle"] = base64url(assertion.userID)
      }
      return envelope(id: assertion.credentialID, response: response)
    default:
      throw PasskeyError(message: "Unexpected credential type \(type(of: credential)).")
    }
  }

  private static func envelope(id: Data, response: [String: Any]) -> [String: Any] {
    [
      "id": base64url(id),
      "rawId": base64url(id),
      "type": "public-key",
      "authenticatorAttachment": "platform",
      "clientExtensionResults": [String: Any](),
      "response": response,
    ]
  }

  private static func descriptors(_ value: Any?) -> [ASAuthorizationPlatformPublicKeyCredentialDescriptor] {
    guard let list = value as? [[String: Any]] else { return [] }
    return list.compactMap { bytes($0["id"]) }.map {
      ASAuthorizationPlatformPublicKeyCredentialDescriptor(credentialID: $0)
    }
  }

  static func bytes(_ value: Any?) -> Data? {
    guard var text = value as? String else { return nil }
    text = text.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
    text += String(repeating: "=", count: (4 - text.count % 4) % 4)
    return Data(base64Encoded: text)
  }

  static func base64url(_ data: Data) -> String {
    data.base64EncodedString()
      .replacingOccurrences(of: "+", with: "-")
      .replacingOccurrences(of: "/", with: "_")
      .replacingOccurrences(of: "=", with: "")
  }
}
