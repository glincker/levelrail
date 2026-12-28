import Foundation

public struct Instance: Codable, Equatable, Sendable {
    public let instanceID: String
    public let name: String
    public let version: String
    public let fingerprint: String

    public init(instanceID: String, name: String, version: String, fingerprint: String) {
        self.instanceID = instanceID
        self.name = name
        self.version = version
        self.fingerprint = fingerprint
    }

    enum CodingKeys: String, CodingKey {
        case instanceID = "instance_id"
        case name, version, fingerprint
    }

    /// The same server, whatever its version or display name.
    public func isSameServer(as other: Instance) -> Bool {
        instanceID == other.instanceID && fingerprint == other.fingerprint
    }
}

public enum AccessProfile: String, Sendable {
    case read, deploy, full

    var wireValue: String? { self == .full ? nil : rawValue }
}

public struct DeviceLogin: Decodable, Sendable {
    public let deviceCode: String
    public let userCode: String
    public let verificationURI: String
    public let verificationURIComplete: String?
    public let expiresIn: Int
    public let interval: Int

    enum CodingKeys: String, CodingKey {
        case deviceCode = "device_code"
        case userCode = "user_code"
        case verificationURI = "verification_uri"
        case verificationURIComplete = "verification_uri_complete"
        case expiresIn = "expires_in"
        case interval
    }
}

public struct DeviceToken: Decodable, Sendable {
    public let id: String
    public let name: String
    public let abilities: [String]
    public let token: String
}

public struct App: Decodable, Sendable {
    public let name: String
    public let image: String?
}

public struct Page<Item: Sendable>: Sendable {
    public let items: [Item]
    public let nextCursor: String?
}

public struct Deploy: Decodable, Sendable {
    public let id: String
    public let status: String?
    public let outcome: String?
    public let outcomeReason: String?
    public let error: String?

    enum CodingKeys: String, CodingKey {
        case id, status, outcome, error
        case outcomeReason = "outcome_reason"
    }
}

public struct DeployCondition: Decodable, Sendable {
    public let type: String
    public let status: String
    public let reason: String?
    public let message: String?

    enum CodingKeys: String, CodingKey {
        case type = "Type"
        case status = "Status"
        case reason = "Reason"
        case message = "Message"
    }
}

public struct InboxItem: Decodable, Sendable {
    public let id: String
    public let ruleName: String?
    public let severity: String?
    public let event: String?
    public let read: Bool
    public let cursor: String
    public let nextCursor: String?

    enum CodingKeys: String, CodingKey {
        case id, severity, event, read, cursor
        case ruleName = "rule_name"
        case nextCursor = "next_cursor"
    }
}

public enum LevelrailError: Error, Equatable {
    case insecureURL
    case serverIdentityMismatch(expected: String, got: String)
    case notSignedIn
    case api(status: Int, message: String)
    case loginDenied
    case loginExpired
}
