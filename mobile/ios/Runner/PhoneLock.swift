import CryptoKit
import Foundation
import LocalAuthentication
import Security

/// Keys only the phone's lock gives back (Android: VaultLock, LockedLock). What is to be kept is sealed with a key of its own, and that
/// key is in the keychain, which asks for the lock itself: without an answer there is nothing to read, whatever the app does.
final class PhoneLock {
  enum Failure: String, Error { case gone, failed, noLock = "no screen lock" }

  enum Kind: String {
    /// The vault: Face ID or Touch ID as it is set up now. A face or a finger added later makes the key unreadable.
    case finger = "keptbox-vault"
    /// The locked folder: also the phone's code.
    case anyLock = "keptbox-locked-folder"

    var flags: SecAccessControlCreateFlags { self == .finger ? .biometryCurrentSet : .userPresence }
    var policy: LAPolicy { self == .finger ? .deviceOwnerAuthenticationWithBiometrics : .deviceOwnerAuthentication }
  }

  private var lately: (LAContext, Date)? // the answer to the app's own lock, for the folder behind it
  private let work = DispatchQueue(label: "app.keptbox.lock")

  var hasScreenLock: Bool { LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) }
  var hasFinger: Bool { LAContext().canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: nil) }

  /// Only asks: for the lock on the whole app. Nil: it could not ask now.
  func confirm(_ why: String, _ done: @escaping (Bool?) -> Void) {
    let ask = LAContext()
    var error: NSError?
    guard ask.canEvaluatePolicy(.deviceOwnerAuthentication, error: &error) else {
      return done(error?.code == LAError.passcodeNotSet.rawValue ? true : nil) // the phone has no lock of its own
    }
    ask.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: why.isEmpty ? "KeptBox" : why) { ok, error in
      DispatchQueue.main.async {
        if ok { self.lately = (ask, Date()) }
        let code = (error as? LAError)?.code
        done(ok ? true : code == .systemCancel || code == .appCancel || code == .notInteractive ? nil : false)
      }
    }
  }

  private func item(_ kind: Kind) -> [CFString: Any] {
    [kSecClass: kSecClassGenericPassword, kSecAttrService: "app.keptbox.lock", kSecAttrAccount: kind.rawValue]
  }

  func forget(_ kind: Kind) { SecItemDelete(item(kind) as CFDictionary) }

  /// Seals [plain] once the person has passed. Nil: they went back.
  func seal(_ plain: Data, _ kind: Kind, why: String, other: String?, done: @escaping (Result<(iv: Data, sealed: Data)?, Failure>) -> Void) {
    ask(kind, why, other) { [self] answer in
      guard case .success(let passed) = answer else { return done(.failure(answer.failure ?? .failed)) }
      guard passed != nil else { return done(.success(nil)) }
      let key = SymmetricKey(size: .bits256)
      forget(kind)
      var add = item(kind)
      add[kSecAttrAccessControl] = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenPasscodeSetThisDeviceOnly, kind.flags, nil)
      add[kSecValueData] = key.withUnsafeBytes { Data($0) }
      guard add[kSecAttrAccessControl] != nil, SecItemAdd(add as CFDictionary, nil) == errSecSuccess,
            let box = try? AES.GCM.seal(plain, using: key) else { return done(.failure(.failed)) }
      done(.success((Data(box.nonce), box.ciphertext + box.tag)))
    }
  }

  /// The bytes back, or nil if the person went back. With [passed] they have just answered for the whole app and are not asked twice.
  func open(_ iv: Data, _ sealed: Data, _ kind: Kind, why: String, other: String?, passed: Bool = false, done: @escaping (Result<Data?, Failure>) -> Void) {
    if kind == .anyLock, !hasScreenLock { return done(.failure(.noLock)) }
    // Asked for without an answer first: a key that is not there is no reason to ask the person anything.
    let still = LAContext()
    still.interactionNotAllowed = true
    if find(kind, still).0 == errSecItemNotFound { return done(.failure(.gone)) }
    let use: (LAContext) -> Void = { [self] context in
      work.async {
        let (status, key) = self.find(kind, context)
        let answer: Result<Data?, Failure>
        if status == errSecSuccess, let key {
          let plain = sealed.count >= 16 ? (try? AES.GCM.SealedBox(nonce: .init(data: iv), ciphertext: sealed.dropLast(16), tag: sealed.suffix(16)))
            .flatMap { try? AES.GCM.open($0, using: SymmetricKey(data: key)) } : nil
          answer = plain.map { .success($0) } ?? .failure(.failed)
        } else if status == errSecUserCanceled {
          answer = .success(nil)
        } else {
          answer = .failure(status == errSecItemNotFound ? .gone : .failed)
        }
        DispatchQueue.main.async { done(answer) }
      }
    }
    if passed, let (context, at) = lately, Date().timeIntervalSince(at) < 15 { return use(context) }
    ask(kind, why, other) { answer in
      switch answer {
      case .failure(let f): done(.failure(f))
      case .success(let context): context.map(use) ?? done(.success(nil))
      }
    }
  }

  private func find(_ kind: Kind, _ context: LAContext) -> (OSStatus, Data?) {
    var query = item(kind)
    query[kSecReturnData] = true
    query[kSecUseAuthenticationContext] = context
    var found: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &found)
    return (status, found as? Data)
  }

  /// The question itself. Success with nil: the person went back.
  private func ask(_ kind: Kind, _ why: String, _ other: String?, _ done: @escaping (Result<LAContext?, Failure>) -> Void) {
    let context = LAContext()
    if let other { context.localizedFallbackTitle = "" ; context.localizedCancelTitle = other }
    var error: NSError?
    guard context.canEvaluatePolicy(kind.policy, error: &error) else {
      return done(.failure(error?.code == LAError.passcodeNotSet.rawValue ? .noLock : .failed))
    }
    context.evaluatePolicy(kind.policy, localizedReason: why.isEmpty ? "KeptBox" : why) { ok, error in
      DispatchQueue.main.async {
        if ok { return done(.success(context)) }
        switch (error as? LAError)?.code {
        case .userCancel, .userFallback, .systemCancel, .appCancel: done(.success(nil))
        default: done(.failure(.failed))
        }
      }
    }
  }
}

private extension Result {
  var failure: Failure? { if case .failure(let f) = self { return f } else { return nil } }
}
