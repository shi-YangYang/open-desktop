import Darwin
import SwiftUI
import UniformTypeIdentifiers

struct FileState: Decodable, Equatable, Sendable {
    var id = ""
    var state = ""
    var name = ""
    var size: Int64 = 0
    var done: Int64 = 0
    var message = ""
    var label: String {
        let names = ["reading":"读取中","offered":"等待同意","sending":"发送中","sent":"等待校验",
                     "invited":"收到文件请求","receiving":"接收中","verified":"校验通过"]
        return (names[state] ?? "") + " · " + name + " · " + ByteCountFormatter.string(fromByteCount:size,countStyle:.file)
    }
}

// The Go object owns the anonymous spool and enforces all transitions.
// Retain the C handle for the whole operation, including cancelled UI tasks.
final class FilePipe: @unchecked Sendable {
    private let handle: UInt
    init(_ handle: UInt) {self.handle = handle}
    deinit { SparkFreeTransfer(handle) }

    private func check(_ error:UnsafeMutablePointer<CChar>?) throws {
        if let error {
            defer {free(error)}
            throw LinkError(String(cString:error))
        }
    }
    func status() -> FileState {
        guard let text = SparkTransferStatus(handle) else {return FileState()}
        defer {free(text)}
        return (try? JSONDecoder().decode(FileState.self,from:Data(String(cString:text).utf8))) ?? FileState()
    }
    func command(_ action:String,_ text:String) throws {
        try action.withCString { key in try text.withCString { value in
            try check(SparkTransferAction(handle,UnsafeMutablePointer(mutating:key),UnsafeMutablePointer(mutating:value)))
        }}
    }
    func offer(_ url: URL) throws {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped {url.stopAccessingSecurityScopedResource()} }
        let details = try url.resourceValues(forKeys:[.isRegularFileKey,.isSymbolicLinkKey,.fileSizeKey])
        guard url.isFileURL, details.isRegularFile == true, details.isSymbolicLink != true,
              let length = details.fileSize else {throw LinkError("请选择普通文件。")}
        let source = try FileHandle(forReadingFrom:url)
        defer {try? source.close()}
        let start = url.lastPathComponent.withCString { SparkStartFile(handle,UnsafeMutablePointer(mutating:$0)) }
        try check(start.error)
        guard let value = start.value else {throw LinkError("无法创建文件传输。")}
        defer {free(value)}
        let id = String(cString:value)
        do {
            var count = 0
            while let chunk = try source.read(upToCount:128*1024), !chunk.isEmpty {
                try Task.checkCancellation()
                count += chunk.count
                try chunk.withUnsafeBytes { data in
                    try check(SparkStageFile(handle,value,UnsafeMutableRawPointer(mutating:data.baseAddress),Int32(data.count)))
                }
            }
            guard count == length else {throw LinkError("文件在读取时发生了变化，请重试。")}
            try Task.checkCancellation()
            try command("offer",id)
        } catch {
            try? command("cancel",id)
            throw error
        }
    }
    func verified(_ file:FileState) throws -> Data {
        try Task.checkCancellation()
        let fd = file.id.withCString { SparkVerifiedFile(handle, UnsafeMutablePointer(mutating: $0), file.size) }
        guard fd >= 0 else { throw LinkError("文件已过期。") }
        defer { Darwin.close(fd) }
        if file.size == 0 { return Data() }

        // FileDocument needs Data. Map the verified spool instead of buffering
        // another copy on the heap; the mapping outlives the descriptor.
        let count = Int(file.size)
        guard let bytes = mmap(nil, count, PROT_READ, MAP_PRIVATE, fd, 0), bytes != MAP_FAILED else {
            throw LinkError("无法打开已校验的文件。")
        }
        return Data(bytesNoCopy: bytes, count: count, deallocator: .unmap)
    }
}

@MainActor
final class FileBridge: ObservableObject {
    @Published private(set) var pipe: FilePipe?
    @Published private(set) var state = FileState()
    @Published var error = ""
    private weak var socket:Transport?
    private var polling: Task<Void,Never>?
    private var preparing: Task<Void,Error>?

    func configure(_ link:Transport, allowed:Bool) {
        guard allowed && link.allows("files") else {reset();return}
        if pipe == nil { socket = link; pipe = link.filePipe() }
    }
    func revoke() {
        if let socket { Task {try? await socket.send("aux",#"{"type":"share","files":false}"#)} }
        reset()
    }
    func reset() {
        socket = nil
        polling?.cancel();polling = nil
        preparing?.cancel();preparing = nil
        let previous = pipe
        pipe = nil
        state = FileState()
        error = ""
        // A still-open file picker must not be able to submit to another
        // session after reconnection.
        if let previous {
            Task.detached {try? previous.command("cancel",previous.status().id)}
        }
    }

    // Keep UI updates bounded even while many packets are in flight.
    private func observe() {
        guard let selected = pipe, polling == nil else {return}
        polling = Task { [weak self] in
            while !Task.isCancelled {
                let next = await Task.detached {selected.status()}.value
                guard let self, !Task.isCancelled, selected === self.pipe else {return}
                if self.state != next {self.state = next}
                if next.state.isEmpty || next.state == "verified" {
                    self.polling = nil
                    return
                }
                do { try await Task.sleep(for:.milliseconds(180)) } catch {return}
            }
        }
    }
    func receive(_ packet:String) async {
        guard let selected = pipe else {return}
        await Task.detached {try? selected.command("receive",packet)}.value
        if pipe === selected {observe()}
    }
    func send(_ url:URL, through selected:FilePipe) {
        guard pipe === selected, preparing == nil else {return}
        error = ""
        let task = Task.detached(priority:.utility) {try selected.offer(url)}
        preparing = task
        Task {
            let outcome = await task.result
            guard pipe === selected else {return}
            preparing = nil
            if case .failure(let failure) = outcome {error = failure.localizedDescription}
            observe()
        }
    }
    func command(_ operation:String,id:String) {
        guard let selected = pipe, state.id == id else {return}
        error = ""
        Task {
            do {try await Task.detached {try selected.command(operation,id)}.value}
            catch {if pipe === selected {self.error = error.localizedDescription}}
            if pipe === selected {observe()}
        }
    }
}

private struct VerifiedDocument: FileDocument {
    static var readableContentTypes: [UTType] {[.data]}
    let file:FileState
    let owner:FilePipe
    init(_ file:FileState,_ owner:FilePipe){self.file=file;self.owner=owner}
    init(configuration:ReadConfiguration)throws {throw LinkError("只允许另存已验证文件。")}
    func fileWrapper(configuration:WriteConfiguration)throws -> FileWrapper {
        FileWrapper(regularFileWithContents:try owner.verified(file))
    }
}

struct FileTools: View {
    @ObservedObject var bridge:FileBridge
    var host:Bool = false
    @State private var picking = false
    @State private var source:FilePipe?
    @State private var exporting = false
    @State private var document:VerifiedDocument?
    var body: some View {
        if let pipe = bridge.pipe {
            let status = bridge.state
            VStack(alignment:.leading,spacing:6) {
                HStack {
                    if status.id.isEmpty {
                        Button("发送文件",systemImage:"paperclip"){source = pipe; picking = true}
                        Text(status.message).font(.caption).foregroundStyle(.secondary)
                        if host { Spacer(); Button("关闭文件传输"){bridge.revoke()} }
                    } else {
                        Text(status.label).font(.callout).lineLimit(2).truncationMode(.middle)
                        Spacer()
                        if status.state == "invited" {
                            Button("接收"){bridge.command("accept",id:status.id)}
                        } else if status.state == "verified" {
                            Button("另存"){document = VerifiedDocument(status,pipe);exporting = true}
                        }
                        Button(status.state == "invited" ? "拒绝" : status.state == "verified" ? "丢弃" : "取消",role:.destructive) {
                            bridge.command("cancel",id:status.id)
                        }
                    }
                }
                if status.state == "sending" || status.state == "receiving" {
                    ProgressView(value:Double(status.done),total:Double(max(1,status.size)))
                }
                if !bridge.error.isEmpty {Text(bridge.error).font(.caption).foregroundStyle(.orange)}
            }
            .fileImporter(isPresented:$picking,allowedContentTypes:[.data]) { result in
                defer {source = nil}
                guard let source, bridge.pipe === source else {return}
                if case .success(let url) = result { bridge.send(url,through:source) }
                if case .failure(let error) = result { bridge.error = error.localizedDescription }
            }
            .fileExporter(isPresented:$exporting,document:document,contentType:.data,
                          defaultFilename:document?.file.name) { result in
                defer {document = nil}
                guard let document, document.owner === bridge.pipe else {return}
                if case .success = result {bridge.command("save",id:document.file.id)}
                if case .failure(let error) = result {bridge.error = error.localizedDescription}
            }
            .onDisappear {source = nil; document = nil}
        }
    }
}
