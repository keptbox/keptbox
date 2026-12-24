import CryptoKit
import Foundation

/// The chunks of a vault file, by the phone's own AES, which has hardware behind it (Android: VaultCipher.kt). The same
/// format as lib/vault.dart, which checks this code against itself before it is used (trustCipher).
public enum VaultCipher {
    private static let chunk: Int64 = 1 << 20
    private static let tag = 16

    private static func chunks(_ size: Int64) -> Int64 { max(1, (size + chunk - 1) / chunk) }

    private static func nonce(_ index: Int64, _ last: Bool) throws -> AES.GCM.Nonce {
        try AES.GCM.Nonce(data: Data([last ? 1 : 0, 0, 0, 0]) + big(index))
    }

    private static func place(_ id: Data, _ index: Int64, _ last: Bool) -> Data {
        Data("KBV1".utf8) + id + big(index) + Data([last ? 1 : 0])
    }

    private static func big(_ n: Int64) -> Data { withUnsafeBytes(of: n.bigEndian) { Data($0) } }

    private static func read(_ f: FileHandle, _ n: Int) throws -> Data {
        var out = Data()
        while out.count < n {
            guard let part = try f.read(upToCount: n - out.count), !part.isEmpty else { throw CocoaError(.fileReadCorruptFile) }
            out.append(part)
        }
        return out
    }

    /// Adds the chunks of [from] to the end of [to], where the header already is: its [size] bytes, then zeros up to
    /// [padded] (lib/vault.dart's paddedSize), so the server sees a rounded size.
    public static func seal(from: String, to: String, key: Data, id: Data, size: Int64, padded: Int64) throws {
        let input = try FileHandle(forReadingFrom: URL(fileURLWithPath: from)), output = try FileHandle(forWritingTo: URL(fileURLWithPath: to))
        defer {
            try? input.close()
            try? output.close()
        }
        try output.seekToEnd()
        let count = chunks(padded), secret = SymmetricKey(data: key)
        for i in 0..<count {
            try autoreleasepool {
                let last = i == count - 1
                let n = last ? padded - i * chunk : chunk
                let own = min(max(size - i * chunk, 0), n)
                var plain = try read(input, Int(own))
                plain.append(Data(count: Int(n - own)))
                let box = try AES.GCM.seal(plain, using: secret, nonce: nonce(i, last), authenticating: place(id, i, last))
                try output.write(contentsOf: box.ciphertext)
                try output.write(contentsOf: box.tag)
            }
        }
    }

    /// Opens the chunks after [skip] bytes of [from] into [to]. Throws if anything was changed.
    public static func open(from: String, to: String, key: Data, id: Data, size: Int64, skip: Int64) throws {
        let input = try FileHandle(forReadingFrom: URL(fileURLWithPath: from))
        defer { try? input.close() }
        guard FileManager.default.createFile(atPath: to, contents: nil) else { throw CocoaError(.fileWriteUnknown) }
        let output = try FileHandle(forWritingTo: URL(fileURLWithPath: to))
        defer { try? output.close() }
        try input.seek(toOffset: UInt64(skip))
        let count = chunks(size), secret = SymmetricKey(data: key)
        for i in 0..<count {
            try autoreleasepool {
                let last = i == count - 1
                let n = Int(last ? size - i * chunk : chunk)
                let sealed = try read(input, n + tag)
                let box = try AES.GCM.SealedBox(nonce: nonce(i, last), ciphertext: sealed.prefix(n), tag: sealed.suffix(tag))
                try output.write(contentsOf: AES.GCM.open(box, using: secret, authenticating: place(id, i, last)))
            }
        }
    }
}
