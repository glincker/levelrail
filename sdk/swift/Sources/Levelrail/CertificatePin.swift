import CryptoKit
import Foundation
import Security

/// Accepts only the certificate with the pinned SHA-256 fingerprint. It never follows a
/// redirect, so the token stays on the server it was issued by.
final class SessionGuard: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
    let pin: String?

    init(pin: String?) {
        self.pin = pin.map(Self.normalize)
    }

    static func normalize(_ fingerprint: String) -> String {
        fingerprint.replacingOccurrences(of: ":", with: "")
            .trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    static func matches(certificate der: Data, pin: String) -> Bool {
        let sum = SHA256.hash(data: der).map { String(format: "%02x", $0) }.joined()
        return sum == normalize(pin)
    }

    func urlSession(
        _ session: URLSession, task: URLSessionTask, didReceive challenge: URLAuthenticationChallenge,
        completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void
    ) {
        guard let pin, challenge.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust else {
            completionHandler(.performDefaultHandling, nil)
            return
        }
        guard let trust = challenge.protectionSpace.serverTrust,
              let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate],
              let leaf = chain.first,
              Self.matches(certificate: SecCertificateCopyData(leaf) as Data, pin: pin)
        else {
            completionHandler(.cancelAuthenticationChallenge, nil)
            return
        }
        completionHandler(.useCredential, URLCredential(trust: trust))
    }

    func urlSession(
        _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }
}
