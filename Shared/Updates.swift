import SwiftUI
#if os(macOS)
import AppKit
#endif

private struct UpdateReport: Decodable {
    struct Release: Codable {
        let product, target, version, notes, sha256, signature: String
        let size: Int64
        let store: String?
    }
    let current: String
    let release: Release?
}

private enum UpdateTransport {
    static func call(server: String, manifest: String = "", folder: String = "") async throws -> String {
        try await Task.detached(priority: .utility) {
            let result = server.withCString { url in
                manifest.withCString { json in
                    folder.withCString { path in
                        SparkUpdate(UnsafeMutablePointer(mutating:url),
                                    UnsafeMutablePointer(mutating:json),
                                    UnsafeMutablePointer(mutating:path))
                    }
                }
            }
            defer { free(result.value); free(result.error) }
            if let error = result.error { throw LinkError(String(cString:error)) }
            guard let value = result.value else { throw LinkError("更新服务没有返回数据。") }
            return String(cString:value)
        }.value
    }
}

struct UpdateControl: View {
    let suggested: String
    let fixed: Bool
    @AppStorage("spark-sharkode.update-server") private var remembered = ""
    @State private var server = ""
    @State private var automatic = false
    @State private var checking = false
    @State private var downloading = false
    @State private var presented = false
    @State private var offer: UpdateReport.Release?
    @State private var status = ""
    @Environment(\.openURL) private var openURL

    private var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "—"
    }

    var body: some View {
        Button {
            if server.isEmpty { server = fixed || remembered.isEmpty ? suggested : remembered }
            presented = true
        } label: {
            Label(offer.map { "可更新至 v" + $0.version } ?? "检查更新 · v" + version,
                  systemImage: "arrow.down.circle")
        }
        .buttonStyle(.borderless)
        .font(.callout)
        .task {
            if !remembered.isEmpty && server.isEmpty {
                server = fixed ? suggested : remembered
                automatic = true
                await check()
            }
        }
        .sheet(isPresented:$presented) {
            VStack(alignment:.leading, spacing:16) {
                HStack {
                    Text("客户端更新").font(.title2.bold())
                    Spacer()
                    Button("完成") { presented = false }.disabled(downloading)
                }
                Text("当前版本 v"+version).foregroundStyle(.secondary)
                if !fixed {
                    TextField("https://中转服务器域名",text:$server)
                        .textFieldStyle(.roundedBorder)
                        #if os(iOS)
                        .textInputAutocapitalization(.never).keyboardType(.URL).autocorrectionDisabled()
                        #endif
                        .disabled(checking || downloading)
                        .onChange(of:server) { _,_ in
                            if !checking { offer = nil; status = "" }
                        }
                }
                Toggle(fixed ? "启动时检查更新" : "记住地址，启动时检查更新",isOn:$automatic)
                    .disabled(checking || downloading)
                    .onChange(of:automatic) { _,value in if !value { remembered = "" } }
                HStack {
                    Button("检查更新") { Task { await check() } }
                        .buttonStyle(.bordered)
                        .disabled(server.isEmpty || checking || downloading)
                    if checking || downloading { ProgressView().controlSize(.small) }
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
                    Button("下载并打开安装包 · "+ByteCountFormatter.string(fromByteCount:release.size,countStyle:.file)) {
                        Task { await download(release) }
                    }.buttonStyle(.borderedProminent).disabled(checking || downloading)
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
        let destination = server.trimmingCharacters(in:.whitespacesAndNewlines)
        do {
            let text = try await UpdateTransport.call(server:destination)
            let info = try JSONDecoder().decode(UpdateReport.self,from:Data(text.utf8))
            guard !Task.isCancelled else { return }
            remembered = automatic ? destination : ""
            offer = info.release
            status = offer == nil ? "当前已是最新版本。" : "版本签名已验证。"
        } catch { status = error.localizedDescription }
    }

    #if os(macOS)
    @MainActor private func download(_ release:UpdateReport.Release) async {
        guard !downloading && !checking else { return }
        downloading = true
        defer { downloading = false }
        status = "正在下载并校验安装包…"
        do {
            let dir = try FileManager.default.url(for:.downloadsDirectory,in:.userDomainMask,appropriateFor:nil,create:true)
            let json = String(decoding:try JSONEncoder().encode(release),as:UTF8.self)
            let path = try await UpdateTransport.call(server:server,manifest:json,folder:dir.path)
            let file = URL(fileURLWithPath:path)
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
