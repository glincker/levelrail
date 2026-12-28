import Foundation

public struct ServerEvent: Equatable, Sendable {
    public let event: String
    public let data: String
}

/// Parses a text/event-stream byte by byte. `AsyncLineSequence` drops the blank lines
/// that end an event, so it cannot be used here.
struct SSEParser {
    private var line = [UInt8]()
    private var event = ""
    private var data = [String]()

    mutating func push(_ byte: UInt8) -> ServerEvent? {
        if byte == UInt8(ascii: "\r") { return nil }
        if byte != UInt8(ascii: "\n") {
            line.append(byte)
            return nil
        }
        let text = String(decoding: line, as: UTF8.self)
        line.removeAll(keepingCapacity: true)
        if text.isEmpty { return flush() }
        if text.hasPrefix(":") { return nil }
        let parts = text.split(separator: ":", maxSplits: 1, omittingEmptySubsequences: false)
        var value = parts.count > 1 ? String(parts[1]) : ""
        if value.hasPrefix(" ") { value.removeFirst() }
        switch parts[0] {
        case "event": event = value
        case "data": data.append(value)
        default: break
        }
        return nil
    }

    private mutating func flush() -> ServerEvent? {
        defer {
            event = ""
            data.removeAll()
        }
        if data.isEmpty { return nil }
        return ServerEvent(event: event.isEmpty ? "message" : event, data: data.joined(separator: "\n"))
    }
}
