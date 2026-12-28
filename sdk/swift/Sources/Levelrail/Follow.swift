import Foundation

public enum FollowEvent: Sendable {
    /// Lists under these topics changed; fetch them again.
    case changes(topics: [String])
    /// Inbox items newer than the last one seen.
    case inbox([InboxItem])
    /// The stream was re-established, for example after sleep; fetch everything on screen again.
    case resync
}

public struct FollowOptions: Sendable {
    public var firstRetry: TimeInterval
    public var maxRetry: TimeInterval

    public init(firstRetry: TimeInterval = 1, maxRetry: TimeInterval = 30) {
        self.firstRetry = firstRetry
        self.maxRetry = maxRetry
    }
}

struct ChangeMessage: Decodable {
    let topics: [String]
}

extension LevelrailClient {
    /// Follows changes until the task is cancelled, reconnecting as needed. Pass the cursor of
    /// the newest inbox item already shown so nothing is missed while disconnected.
    public nonisolated func follow(
        inboxAfter cursor: String? = nil, options: FollowOptions = FollowOptions()
    ) -> AsyncThrowingStream<FollowEvent, Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                var last = cursor
                var delay = options.firstRetry
                var connected = false
                while !Task.isCancelled {
                    do {
                        await reverify()
                        let req = try await request("GET", "/api/v1/events/changes", authenticated: true)
                        let (stream, response) = try await bytes(for: req)
                        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
                        guard status == 200 else { throw LevelrailError.api(status: status, message: "stream refused") }
                        if connected { continuation.yield(.resync) }
                        connected = true
                        delay = options.firstRetry
                        last = try await catchUp(after: last, into: continuation)
                        var parser = SSEParser()
                        for try await byte in stream {
                            guard let event = parser.push(byte), event.event != "ping",
                                  let message = try? JSONDecoder().decode(ChangeMessage.self, from: Data(event.data.utf8))
                            else { continue }
                            continuation.yield(.changes(topics: message.topics))
                            if message.topics.contains("inbox") {
                                last = try await catchUp(after: last, into: continuation)
                            }
                        }
                    } catch let error as LevelrailError where error.isFinal {
                        continuation.finish(throwing: error)
                        return
                    } catch {
                        // Network loss and sleep end up here; retry below.
                    }
                    try? await Task.sleep(nanoseconds: UInt64(delay * 1_000_000_000))
                    delay = min(delay * 2, options.maxRetry)
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    private func catchUp(
        after cursor: String?, into continuation: AsyncThrowingStream<FollowEvent, Error>.Continuation
    ) async throws -> String? {
        guard var last = cursor else {
            return try await inbox().first?.cursor
        }
        while true {
            let items = try await inbox(after: last)
            guard let newest = items.last else { return last }
            continuation.yield(.inbox(items))
            last = newest.cursor
            if newest.nextCursor == nil { return last }
        }
    }
}

extension LevelrailError {
    /// Retrying cannot fix these.
    var isFinal: Bool {
        switch self {
        case .serverIdentityMismatch, .notSignedIn, .insecureURL: return true
        case .api(let status, _): return status == 401 || status == 403
        default: return false
        }
    }
}
