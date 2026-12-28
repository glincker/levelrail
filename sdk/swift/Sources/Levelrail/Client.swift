import Foundation

/// A client for one server. Store `token` in the keychain; this type keeps it in memory only.
public actor LevelrailClient {
    public nonisolated let baseURL: URL
    private let session: URLSession
    private var token: String?
    private var pinned: Instance?
    private var verified = false

    /// - Parameters:
    ///   - certificateFingerprint: SHA-256 of an internal certificate, as the dashboard shows it.
    ///   - pinned: the server identity saved at sign-in. No token is sent to any other server.
    public init(
        baseURL: URL, token: String? = nil, certificateFingerprint: String? = nil,
        pinned: Instance? = nil, configuration: URLSessionConfiguration = .ephemeral
    ) throws {
        let loopback = ["localhost", "127.0.0.1", "::1"].contains(baseURL.host ?? "")
        guard baseURL.scheme == "https" || (baseURL.scheme == "http" && loopback && certificateFingerprint == nil) else {
            throw LevelrailError.insecureURL
        }
        self.baseURL = baseURL
        self.token = token
        self.pinned = pinned
        self.session = URLSession(
            configuration: configuration, delegate: SessionGuard(pin: certificateFingerprint), delegateQueue: nil)
    }

    /// The public identity. Show its fingerprint and ask the person to compare before signing in.
    public func instance() async throws -> Instance {
        try await send("GET", "/api/v1/instance", authenticated: false).value
    }

    /// Accepts `instance` as the server this client may send its token to.
    public func trust(_ instance: Instance) {
        pinned = instance
        verified = false
    }

    public func startDeviceLogin(clientName: String, access: AccessProfile = .read) async throws -> DeviceLogin {
        var body = ["client_name": clientName]
        body["profile"] = access.wireValue
        return try await send("POST", "/api/v1/auth/device/start", body: body, authenticated: false).value
    }

    /// Polls until the sign-in is approved, then keeps the token.
    public func awaitDeviceToken(_ login: DeviceLogin) async throws -> DeviceToken {
        let deadline = Date().addingTimeInterval(TimeInterval(login.expiresIn))
        while Date() < deadline {
            try await Task.sleep(nanoseconds: UInt64(max(login.interval, 1)) * 1_000_000_000)
            do {
                let granted: DeviceToken = try await send(
                    "POST", "/api/v1/auth/device/token", body: ["device_code": login.deviceCode],
                    authenticated: false).value
                token = granted.token
                return granted
            } catch LevelrailError.api(_, "authorization_pending") {
                continue
            } catch LevelrailError.api(_, "access_denied") {
                throw LevelrailError.loginDenied
            } catch LevelrailError.api(_, "expired_token") {
                throw LevelrailError.loginExpired
            }
        }
        throw LevelrailError.loginExpired
    }

    public func apps(cursor: String? = nil) async throws -> Page<App> {
        let query = cursor.map { [URLQueryItem(name: "cursor", value: $0)] } ?? []
        let reply: Reply<[App]> = try await send("GET", "/api/v1/apps", query: query)
        return Page(items: reply.value, nextCursor: reply.response.value(forHTTPHeaderField: "X-Next-Cursor"))
    }

    /// The app's deploy conditions, as the dashboard's history shows them.
    public func deployHistory(app: String) async throws -> [DeployCondition] {
        try await send("GET", "/api/v1/apps/\(app)/deploys").value
    }

    public func deploy(app: String, id: String = "latest") async throws -> Deploy {
        try await send("GET", "/api/v1/apps/\(app)/deploys/\(id)").value
    }

    /// Without `after` the newest items come first. With it, only newer items, oldest first.
    public func inbox(after: String? = nil) async throws -> [InboxItem] {
        let query = after.map { [URLQueryItem(name: "after", value: $0)] } ?? []
        return try await send("GET", "/api/v1/inbox", query: query).value
    }

    struct Reply<T: Decodable> {
        let value: T
        let response: HTTPURLResponse
    }

    func request(_ method: String, _ path: String, query: [URLQueryItem] = [], authenticated: Bool) async throws -> URLRequest {
        if authenticated { try await verifyServer() }
        guard var parts = URLComponents(url: baseURL.appendingPathComponent(path), resolvingAgainstBaseURL: false) else {
            throw LevelrailError.insecureURL
        }
        if !query.isEmpty { parts.queryItems = query }
        guard let url = parts.url else { throw LevelrailError.insecureURL }
        var req = URLRequest(url: url)
        req.httpMethod = method
        if authenticated {
            guard let token else { throw LevelrailError.notSignedIn }
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        return req
    }

    func bytes(for req: URLRequest) async throws -> (URLSession.AsyncBytes, URLResponse) {
        try await session.bytes(for: req)
    }

    private func verifyServer() async throws {
        guard let pinned, !verified else { return }
        let live = try await instance()
        guard live.isSameServer(as: pinned) else {
            throw LevelrailError.serverIdentityMismatch(expected: pinned.fingerprint, got: live.fingerprint)
        }
        verified = true
    }

    /// Forgets the identity check, so the next call verifies again (after sleep or a network change).
    public func reverify() {
        verified = false
    }

    private func send<T: Decodable>(
        _ method: String, _ path: String, query: [URLQueryItem] = [],
        body: [String: String]? = nil, authenticated: Bool = true
    ) async throws -> Reply<T> {
        var req = try await request(method, path, query: query, authenticated: authenticated)
        if let body {
            req.httpBody = try JSONEncoder().encode(body)
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        let (data, response) = try await session.data(for: req)
        guard let http = response as? HTTPURLResponse else {
            throw LevelrailError.api(status: 0, message: "not an HTTP response")
        }
        guard (200..<300).contains(http.statusCode) else {
            let message = (try? JSONDecoder().decode([String: String].self, from: data))?["error"]
            throw LevelrailError.api(status: http.statusCode, message: message ?? "request failed")
        }
        return Reply(value: try JSONDecoder().decode(T.self, from: data), response: http)
    }
}
