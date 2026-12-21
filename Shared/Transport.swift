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

    static func numbered(_ number: String, password: String, onlyRelay: Bool) async throws -> Transport {
        try await open { number.withCString { code in password.withCString { pin in
            SparkNumberViewer(UnsafeMutablePointer(mutating:code), UnsafeMutablePointer(mutating:pin), onlyRelay ? 1 : 0)
        }} }
    }

    private static func open(_ work: @escaping @Sendable () -> SparkResult) async throws -> Transport {
        try await withCheckedThrowingContinuation { continuation in
            DispatchQueue.global(qos:.userInitiated).async {
                continuation.resume(with: Result { try Transport(work()) })
            }
        }
    }

    func filePipe() -> FilePipe? {
        let folder = FileManager.default.temporaryDirectory.path
        let id = folder.withCString { SparkNewTransfer(handle,UnsafeMutablePointer(mutating:$0)) }
        return id == 0 ? nil : FilePipe(id)
    }

    func allows(_ feature: String) -> Bool {
        feature.withCString { SparkAllows(handle, UnsafeMutablePointer(mutating:$0)) != 0 }
    }

    func bind(_ name: String) async throws {
        try await Task.detached(priority:.utility) { [self] in
            if let raw = name.withCString({ SparkBind(handle,UnsafeMutablePointer(mutating:$0)) }) {
                defer { free(raw) }
                throw LinkError(String(cString:raw))
            }
        }.value
    }

    #if os(macOS)
    func allowReconnect() async throws {
        try await Task.detached(priority:.utility) { [self] in
            if let raw = SparkAllowReconnect(handle) {
                defer { free(raw) }
                throw LinkError(String(cString:raw))
            }
        }.value
    }
    #endif

    static func answer(_ device: DeviceRow, automatic: Bool) async throws -> Transport {
        guard let request = device.request else { throw LinkError("请求已失效") }
        return try await open { device.id.withCString { id in request.withCString { req in
            SparkAnswerDevice(UnsafeMutablePointer(mutating:id), UnsafeMutablePointer(mutating:req), automatic ? (device.verified == true ? 2 : 1) : 0)
        }} }
    }

    // Cancellation retains the handle until the long poll and the
    // cancellation callback have both returned.
    private final class Call: @unchecked Sendable {
        let id: UInt
        init(_ key: String, _ relay: Bool, _ code: String) throws {
            let result = key.withCString { id in code.withCString { pin in
                SparkDeviceRequest(UnsafeMutablePointer(mutating:id), UnsafeMutablePointer(mutating:pin),relay ? 1 : 0)
            }}
            if let message = result.error {
                defer { free(message) }
                throw LinkError(String(cString:message))
            }
            id = result.handle
        }
        deinit { SparkReleaseDevice(id) }
    }
    static func request(_ key: String, onlyRelay: Bool, code: String) async throws -> Transport {
        let call = try await Task.detached(priority:.userInitiated) { try Call(key,onlyRelay,code) }.value
        return try await withTaskCancellationHandler {
            try await open { SparkAwaitDevice(call.id) }
        } onCancel: {
            SparkCancelDevice(call.id)
        }
    }

    var invite: String {
        guard let raw = SparkInvite(handle) else { return "" }
        defer { free(raw) }
        return String(cString: raw)
    }
    var inviteSeconds: Int { Int(SparkInviteSeconds(handle)) }
    var budget: SparkBudget { SparkReadBudget(handle) }

    #if os(macOS)
    // Neither the serial sender nor the input reader can wait for a
    // renderer ACK. Retain the handle until this bounded wait returns.
    func waitForFrame() async -> Bool {
        await withCheckedContinuation { continuation in
            DispatchQueue.global(qos: .userInitiated).async { [self] in
                continuation.resume(returning: SparkWaitForFrame(handle) != 0)
            }
        }
    }
    #endif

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
