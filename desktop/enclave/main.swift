// Encrypts Wifihole's keys with a key that lives in this Mac's Secure Enclave and can't leave it.
// Unlike the Keychain, it never asks for a password. A copy of the files is worthless elsewhere.
//
//   wifihole-enclave seal|open KEYFILE < input > output
//
// KEYFILE holds the enclave's own wrapped form of the key, which only this Mac can use.
import CryptoKit
import Foundation

let args = CommandLine.arguments
guard args.count == 3, SecureEnclave.isAvailable else { exit(3) }
let file = URL(fileURLWithPath: args[2])
typealias Hidden = SecureEnclave.P256.KeyAgreement.PrivateKey

func hidden() throws -> Hidden {
    if let d = try? Data(contentsOf: file) { return try Hidden(dataRepresentation: d) }
    guard args[1] == "seal",
          let rule = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly, .privateKeyUsage, nil) else { exit(4) }
    let k = try Hidden(accessControl: rule)
    try k.dataRepresentation.write(to: file, options: .atomic)
    try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
    return k
}

func mix(_ s: SharedSecret, _ pub: Data) -> SymmetricKey {
    s.hkdfDerivedSymmetricKey(using: SHA256.self, salt: Data("wifihole".utf8), sharedInfo: pub, outputByteCount: 32)
}

do {
    let input = FileHandle.standardInput.readDataToEndOfFile(), k = try hidden()
    var out: Data
    if args[1] == "seal" {
        let once = P256.KeyAgreement.PrivateKey(), pub = once.publicKey.rawRepresentation
        guard let box = try AES.GCM.seal(input, using: mix(try once.sharedSecretFromKeyAgreement(with: k.publicKey), pub)).combined else { exit(5) }
        out = pub + box
    } else {
        guard input.count > 64 else { exit(6) }
        let pub = Data(input.prefix(64))
        let s = try k.sharedSecretFromKeyAgreement(with: P256.KeyAgreement.PublicKey(rawRepresentation: pub))
        out = try AES.GCM.open(AES.GCM.SealedBox(combined: Data(input.dropFirst(64))), using: mix(s, pub))
    }
    FileHandle.standardOutput.write(out)
} catch { exit(7) }
