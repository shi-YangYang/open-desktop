import Foundation

struct NetworkEvent: Sendable {
    let kind: String
    let body: String
    let data: Data

    func decode<T: Decodable>(_ type: T.Type) throws -> T {
        try JSONDecoder().decode(type, from: Data(body.utf8))
    }
}

// Blocking reads and writes run on independent queues. A blocked video upload
// can't stall the UI, delay local Stop, or pin Swift's cooperative executor.
final class Transport: @unchecked Sendable {
    private let handle: UInt
    private let reader = DispatchQueue(label: "spark-sharkode.receive", qos: .userInitiated)
    private let writer = DispatchQueue(label: "spark-sharkode.send", qos: .userInitiated)

    private init(_ result: SparkResult) throws {
        if let error = result.error {
            defer { free(error) }
            throw LinkError(String(cString:error))
        }
        handle = result.handle
    }

    static func host(_ server: String, key: String) async throws -> Transport {
        try await open { server.withCString { address in key.withCString { secret in
            SparkHost(UnsafeMutablePointer(mutating:address), UnsafeMutablePointer(mutating:secret))
        }} }
    }

    static func viewer(_ link: String, onlyRelay: Bool) async throws -> Transport {
        try await open { link.withCString { SparkViewer(UnsafeMutablePointer(mutating:$0), onlyRelay ? 1 : 0) } }
    }

    private static func open(_ work: @escaping @Sendable () -> SparkResult) async throws -> Transport {
        try await withCheckedThrowingContinuation { continuation in
            DispatchQueue.global(qos:.userInitiated).async {
                continuation.resume(with: Result { try Transport(work()) })
            }
        }
    }

    var invite: String {
        guard let raw = SparkInvite(handle) else { return "" }
        defer { free(raw) }
        return String(cString: raw)
    }
    var inviteSeconds: Int { Int(SparkInviteSeconds(handle)) }
    var budget: SparkBudget { SparkReadBudget(handle) }
    func close() { SparkClose(handle) }
    deinit { SparkRelease(handle) }

    func next() async -> NetworkEvent? {
        await withCheckedContinuation { continuation in
            reader.async { [self] in
                let event = SparkNext(handle)
                guard let kind = event.kind, let body = event.body else {
                    continuation.resume(returning: nil)
                    return
                }
                defer { free(kind); free(body) }
                let data = event.data.map { Data(bytesNoCopy:$0, count:Int(event.count), deallocator:.free) } ?? Data()
                continuation.resume(returning: NetworkEvent(kind:String(cString:kind), body:String(cString:body), data:data))
            }
        }
    }

    func send<T: Encodable>(_ kind:String, json:T, data:Data = Data()) async throws {
        try await send(kind, String(decoding:JSONEncoder().encode(json), as:UTF8.self), data)
    }

    func send(_ kind:String, _ body:String = "", _ data:Data = Data()) async throws {
        try Task.checkCancellation()
        try await withCheckedThrowingContinuation { (continuation:CheckedContinuation<Void,Error>) in
            writer.async { [self] in
                let error = kind.withCString { name in body.withCString { value in data.withUnsafeBytes { raw in
                    SparkSend(handle, UnsafeMutablePointer(mutating:name), UnsafeMutablePointer(mutating:value),
                              UnsafeMutableRawPointer(mutating:raw.baseAddress), Int32(raw.count))
                }}}
                if let error {
                    defer { free(error) }
                    continuation.resume(throwing: LinkError(String(cString:error)))
                } else { continuation.resume() }
            }
        }
    }
}
