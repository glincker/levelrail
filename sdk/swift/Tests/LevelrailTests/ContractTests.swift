import CryptoKit
import XCTest
@testable import Levelrail

/// Replays sdk/fixtures, the same payloads the other SDKs are checked against.
final class ContractTests: XCTestCase {
    private func fixture() throws -> [String: Any] {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().appendingPathComponent("../../../fixtures/contract.json").standardized
        let data = try Data(contentsOf: url)
        return try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
    }

    private func decode<T: Decodable>(_ type: T.Type, _ object: Any?) throws -> T {
        let data = try JSONSerialization.data(withJSONObject: XCTUnwrap(object))
        return try JSONDecoder().decode(type, from: data)
    }

    func testDeviceSignIn() throws {
        let device = try XCTUnwrap(fixture()["device"] as? [String: Any])
        let start = try decode(DeviceLogin.self, device["start"])
        XCTAssertEqual(start.userCode, "ABCD-EFGH")
        XCTAssertEqual(try decode(DeviceToken.self, device["token"]).abilities, ["read"])
    }

    func testChangeStreamAndInbox() throws {
        let f = try fixture()
        var parser = SSEParser()
        let events = Array(try XCTUnwrap(f["changes"] as? String).utf8).compactMap { parser.push($0) }
        XCTAssertEqual(events.map(\.event), ["ping", "changes"])
        let message = try JSONDecoder().decode(ChangeMessage.self, from: Data(XCTUnwrap(events.last).data.utf8))
        XCTAssertEqual(message.topics, ["apps", "inbox"])
        let inbox = try decode([InboxItem].self, f["inbox"])
        XCTAssertEqual(inbox.first?.cursor, "c1")
    }

    func testCertificatePinFailsClosed() {
        let der = Data("certificate".utf8)
        let pin = SHA256.hash(data: der).map { String(format: "%02X", $0) }.joined(separator: ":")
        XCTAssertTrue(SessionGuard.matches(certificate: der, pin: pin))
        XCTAssertFalse(SessionGuard.matches(certificate: Data("other".utf8), pin: pin))
    }

    func testPlainHTTPIsRefused() throws {
        let remote = try XCTUnwrap(URL(string: "http://panel.example.com"))
        XCTAssertThrowsError(try LevelrailClient(baseURL: remote))
    }

    func testChangedServerIdentity() {
        let a = Instance(instanceID: "a", name: "n", version: "1", fingerprint: "x")
        XCTAssertFalse(a.isSameServer(as: Instance(instanceID: "a", name: "n", version: "1", fingerprint: "y")))
    }
}
