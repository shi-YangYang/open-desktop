import SwiftUI
#if os(macOS)
import AppKit
#endif

struct UpdateReport: Decodable {
    struct Release: Codable {
        let product, target, version, notes, sha256, signature: String
        let size: Int64
        let store: String?
    }
    let current: String
    let release: Release?
}

enum UpdateTransport {
    static func value(_ result: SparkUpdateResult) throws -> String {
        defer { free(result.value); free(result.error) }
        if let error = result.error { throw LinkError(String(cString:error)) }
        guard let value = result.value else { throw LinkError("更新服务没有返回数据。") }
        return String(cString:value)
    }

    static func check() async throws -> UpdateReport {
        try await Task.detached(priority:.utility) {
            let text = try value(SparkCheckUpdate())
            return try JSONDecoder().decode(UpdateReport.self,from:Data(text.utf8))
        }.value
    }
}

#if os(macOS)
// The progress view and worker share this handle. Release it only after the
// last read and the blocking Go call have both returned.
@MainActor private final class PackageDownload {
    private let handle: UInt
    private(set) var stopped = false

    init() throws {
        let result = SparkCreateDownload()
        if let error = result.error {
            defer { free(error) }
            throw LinkError(String(cString:error))
        }
        handle = result.handle
    }

    deinit { SparkFreeDownload(handle) }

    var received: Int64 { SparkDownloadedBytes(handle) }

    func stop() {
        stopped = true
        SparkCancelDownload(handle)
    }

    func run(manifest: String, folder: String) async throws -> String {
        let task = handle
        defer { withExtendedLifetime(self) {} }
        return try await Task.detached(priority:.utility) {
            let result = manifest.withCString { json in
                folder.withCString { path in
                    SparkDownloadPackage(task,UnsafeMutablePointer(mutating:json),UnsafeMutablePointer(mutating:path))
                }
            }
            return try UpdateTransport.value(result)
        }.value
    }
}
#endif

struct UpdateControl: View {
    let suggested: String
    let fixed: Bool
    @AppStorage("spark-sharkode.update-server") private var remembered = ""
    @State private var started = false
    #if os(macOS)
    @State private var transfer: PackageDownload?
    @State private var stopping = false
    #endif
    @State private var checking = false
    @State private var downloading = false
    @State private var presented = false
    @State private var offer: UpdateReport.Release?
    @State private var status = ""
    @Environment(\.openURL) private var openURL

    private var automatic: Binding<Bool> {
        Binding(get:{ !remembered.isEmpty && (fixed || remembered == suggested) },
                set:{ remembered = $0 ? suggested : "" })
    }

    private var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "—"
    }

    var body: some View {
        Button {
            presented = true
            if offer == nil { Task { await check() } }
        } label: {
            Label(offer.map { "可更新至 v" + $0.version } ?? "检查更新",
                  systemImage: "arrow.down.circle")
        }
        .buttonStyle(.borderless)
        .font(.callout)
        .task {
            guard !started else { return }
            started = true
            if automatic.wrappedValue { await check() }
        }
        #if os(macOS)
        .onDisappear { transfer?.stop() }
        #endif
        .sheet(isPresented:$presented) {
            VStack(alignment:.leading, spacing:16) {
                HStack {
                    Text("客户端更新").font(.title2.bold())
                    Spacer()
                    Button("完成") { presented = false }.disabled(downloading)
                }
                Text("当前版本 v"+version).foregroundStyle(.secondary)
                Toggle("启动时检查更新",isOn:automatic)
                HStack {
                    Button("检查更新") { Task { await check() } }
                        .buttonStyle(.bordered)
                        .disabled(suggested.isEmpty || checking || downloading)
                    if checking { ProgressView().controlSize(.small) }
                }
                if !status.isEmpty { Text(status).foregroundStyle(.secondary).font(.callout) }
                if let release = offer {
                    Divider()
                    Text("新版本 v"+release.version).font(.headline)
                    if !release.notes.isEmpty {
                        ScrollView { Text(release.notes).frame(maxWidth:.infinity,alignment:.leading) }
                            .frame(maxHeight:125)
                    }
                    #if os(macOS)
                    if let transfer {
                        TimelineView(.periodic(from:.now,by:0.3)) { _ in
                            let bytes = transfer.received
                            let percent = bytes * 100 / max(1,release.size)
                            ProgressView(value:Double(bytes),total:Double(max(1,release.size))) {
                                Text(percent < 100 ? "已下载 \(percent)%" : "正在校验安装包…")
                                    .font(.callout.monospacedDigit())
                            } currentValueLabel: {
                                Text(ByteCountFormatter.string(fromByteCount:bytes,countStyle:.file))
                            }
                        }
                        Button(stopping ? "正在停止…" : "停止下载") {
                            stopping = true
                            transfer.stop()
                        }.disabled(stopping)
                    } else {
                        Button("下载并打开安装包 · "+ByteCountFormatter.string(fromByteCount:release.size,countStyle:.file)) {
                            Task { await download(release) }
                        }.buttonStyle(.borderedProminent).disabled(checking || downloading)
                    }
                    #else
                    if let value = release.store,let url = URL(string:value) {
                        Button("前往 "+(url.host=="testflight.apple.com" ? "TestFlight" : "App Store")+" 更新") {
                            openURL(url)
                        }.buttonStyle(.borderedProminent)
                    }
                    #endif
                }
                #if os(iOS)
                Spacer()
                #endif
            }
            .padding(24)
            #if os(macOS)
            .frame(width:455)
            #endif
            .interactiveDismissDisabled(downloading)
        }
    }

    @MainActor private func check() async {
        guard !checking && !downloading else { return }
        checking = true
        defer { checking = false }
        offer = nil
        status = "正在检查…"
        do {
            let info = try await UpdateTransport.check()
            guard !Task.isCancelled else { return }
            offer = info.release
            status = offer == nil ? "当前已是最新版本。" : "版本签名已验证。"
        } catch { status = error.localizedDescription }
    }

    #if os(macOS)
    @MainActor private func download(_ release:UpdateReport.Release) async {
        guard !downloading && !checking else { return }
        downloading = true
        defer { downloading = false; transfer = nil; stopping = false }
        status = ""
        do {
            let dir = try FileManager.default.url(for:.downloadsDirectory,in:.userDomainMask,appropriateFor:nil,create:true)
            let json = String(decoding:try JSONEncoder().encode(release),as:UTF8.self)
            let task = try PackageDownload()
            transfer = task
            let path = try await task.run(manifest:json,folder:dir.path)
            let file = URL(fileURLWithPath:path)
            if task.stopped || Task.isCancelled {
                try? FileManager.default.removeItem(at:file)
                status = "已停止下载。"
                return
            }
            if NSWorkspace.shared.open(file) {
                status = "校验通过。退出旧版后，将新应用拖到「应用程序」并替换。"
            } else {
                NSWorkspace.shared.activateFileViewerSelecting([file])
                status = "校验通过。请从下载目录打开安装包。"
            }
        } catch {status = error.localizedDescription}
    }
    #endif
}
