import SwiftUI

// Shared by the connection form and the device list for this workspace.
final class ConnectionOptions: ObservableObject {
    @Published var name = ""
    #if os(macOS)
    @Published var remember = true
    static let fallback = "Mac"
    #else
    static let fallback = "iOS 设备"
    #endif
    var displayName: String {
        let trimmed = name.trimmingCharacters(in:.whitespacesAndNewlines)
        return trimmed.isEmpty ? Self.fallback : trimmed
    }
    var validName: Bool { displayName.unicodeScalars.count <= 32 && !displayName.contains("\0") }
}

struct DeviceNameField: View {
    @EnvironmentObject private var connection: ConnectionOptions
    var body: some View {
        VStack(alignment:.leading,spacing:8) {
            Text("本机名称").font(.headline)
            TextField(ConnectionOptions.fallback,text:$connection.name).sparkInput()
                .accessibilityLabel("本机名称")
            if !connection.validName {
                Text("名称最多 32 个字符").font(.callout).foregroundStyle(.orange)
            }
        }
    }
}

struct DeviceRow: Identifiable, Decodable, Equatable, Sendable {
    struct Rights: Decodable, Equatable, Sendable {
        let enabled, control, sound, clipboard, files, unattended: Bool
    }
    let id, role, host, viewer: String
    let alias, group, bookKey: String?
    let favorite, canImport: Bool?
    let lastConnected: Int64?
    let number: String?
    let hostOnline, viewerOnline: Bool
    let rights: Rights
    let request: String?
    let onlineSince: Int64?
    let accountJoin, needsPassword: Bool?
    let trustedUntil: Int64?
    let renewable: Bool?
    let needsCode, canReturn, verified, connected, hostLocked, sharing: Bool?
    var localHost: Bool { role == "host" }
    var name: String { alias ?? (localHost ? viewer : host) }
    var online: Bool { localHost ? viewerOnline : hostOnline }
    var expiry: Date { Date(timeIntervalSince1970:TimeInterval(trustedUntil ?? 0)) }
    var trusted: Bool { localHost && expiry > Date() && rights.enabled && rights.unattended }
    var returning: Bool { localHost ? trusted : canReturn == true }
    var canAnswer: Bool { localHost && request != nil && rights.enabled && rights.unattended && (trusted || verified == true) }
}

@MainActor
final class DeviceDirectory: ObservableObject {
    @Published private(set) var rows: [DeviceRow] = []
    @Published private(set) var busy = false
    @Published private(set) var message = ""
    private var revision = 0
    private var generation = 0
    var armed: [DeviceRow] { rows.filter(\.trusted) }
    var pending: Bool { rows.contains(where: { $0.localHost && $0.request != nil && !$0.canAnswer }) }

    struct CodePrompt: Identifiable {
        let id = UUID()
        let name: String
        let code: String
        let submit: ((String) -> Void)?
    }
    @Published var prompt: CodePrompt?

    func connect(_ row: DeviceRow, start: @escaping (String) -> Void) {
        if row.needsCode == true {
            prompt = CodePrompt(name:row.name, code:"", submit:start)
        } else { start("") }
    }
    #if os(macOS)
    func showCode(_ row: DeviceRow) {
        guard !busy, row.localHost, Self.localDesktop else { return }
        busy = true
        let stamp = generation
        Task {
            defer { busy = false }
            do {
                let code = try await Task.detached(priority:.userInitiated) {
                    let result = row.id.withCString { SparkDeviceCode(UnsafeMutablePointer(mutating:$0)) }
                    if let error = result.error {
                        defer {free(error)}
                        throw LinkError(String(cString:error))
                    }
                    guard let value = result.value else {throw LinkError("未收到设备验证码。")}
                    defer {free(value)}
                    return String(cString:value)
                }.value
                guard stamp == generation, Self.localDesktop else {return}
                prompt = CodePrompt(name:row.name, code:code, submit:nil)
            } catch {message = error.localizedDescription}
        }
    }
    #endif

    #if os(macOS)
    static var localDesktop: Bool {
        guard let state = CGSessionCopyCurrentDictionary() as? [String:Any],
              state[kCGSessionOnConsoleKey] as? Bool == true,
              state[kCGSessionLoginDoneKey] as? Bool == true,
              state["CGSSessionScreenIsLocked"] as? Bool != true,
              let app = NSWorkspace.shared.frontmostApplication?.bundleIdentifier else {return false}
        return app != "com.apple.loginwindow" && app != "com.apple.ScreenSaver.Engine"
    }
    #endif

    func watch(afterRefresh: () -> Void) async {
        while !Task.isCancelled {
            if !busy, await refresh() {afterRefresh()}
            do { try await Task.sleep(for:.seconds(6)) } catch {return}
        }
    }
    @discardableResult func refresh() async -> Bool {
        revision += 1
        let turn = revision
        do {
            let list = try await Task.detached(priority:.utility) {
                let result = SparkDevices()
                if let error = result.error {
                    defer { free(error) }
                    throw LinkError(String(cString:error))
                }
                guard let text = result.value else {throw LinkError("没有收到设备列表。")}
                defer { free(text) }
                return try JSONDecoder().decode([DeviceRow].self,from:Data(String(cString:text).utf8))
            }.value
            guard !Task.isCancelled, turn == revision else { return false }
            if rows != list { rows = list }
            message = ""
            return true
        } catch {
            if turn == revision && !Task.isCancelled {
                // Do not act on a stale request, or hide outstanding permissions.
                message = "暂时无法获取设备状态：" + error.localizedDescription
            }
            return false
        }
    }

    private static nonisolated func send(_ op:String, _ row:DeviceRow?, payload:String? = nil) async throws {
        try await Task.detached(priority:.userInitiated) {
            let raw = op.withCString { action in (row?.id ?? "").withCString { key in (payload ?? row?.request ?? "").withCString { request in
                SparkManageDevice(UnsafeMutablePointer(mutating:action),UnsafeMutablePointer(mutating:key),
                                  UnsafeMutablePointer(mutating:request))
            }}}
            if let raw {defer {free(raw)}; throw LinkError(String(cString:raw))}
        }.value
    }

    func change(_ op:String, _ row:DeviceRow?, payload:String? = nil, completion: ((Bool) -> Void)? = nil) {
        guard !busy else {completion?(false); return}
        busy = true
        revision += 1
        let stamp = generation
        Task {
            defer {busy = false}
            do {
                guard stamp == generation else {return}
                try await Self.send(op,row,payload:payload)
                if stamp == generation {
                    completion?(true)
                    await refresh()
                }
            } catch {
                guard stamp == generation else {return}
                if let completion {
                    completion(false)
                    await refresh()
                } else { message = error.localizedDescription }
            }
        }
    }

    func reset() {
        revision += 1
        generation += 1
        prompt = nil
        let previous = armed
        SparkClearApprovals()
        rows.removeAll()
        for row in previous { Task {try? await Self.send("disconnect",row)} }
    }
}

struct QuickDevices: View {
    @EnvironmentObject private var directory: DeviceDirectory
    let connect: (DeviceRow,String) -> Void
    var body: some View {
        let devices = directory.rows.filter { !$0.localHost }
        if devices.count == 1, let row = devices.first {
            Button("连接「" + row.name + "」" + (row.online ? "" : " · 离线"),systemImage:"desktopcomputer") {
                directory.connect(row) {connect(row,$0)}
            }
            .buttonStyle(.bordered).disabled(!row.online || !row.rights.enabled || !directory.message.isEmpty)
        } else if !devices.isEmpty {
            Menu("连接已绑定电脑") {
                ForEach(devices) { row in
                    Button(row.name + " · " + (row.online ? "在线" : "离线")) {directory.connect(row) {connect(row,$0)}}
                        .disabled(!row.online || !row.rights.enabled || !directory.message.isEmpty)
                }
            }
        }
    }
}

#if os(macOS)
struct DeviceFilter: Equatable {
    var query=""
    var role=""
    var onlineOnly=false

    func apply(_ rows:[DeviceRow]) -> [DeviceRow] {
        let term=query.trimmingCharacters(in:.whitespacesAndNewlines)
        return rows.filter { row in
            row.connected == true || row.request != nil || (
                (!onlineOnly || (row.online && row.rights.enabled)) && (role.isEmpty || role==row.role) &&
                (term.isEmpty || row.name.localizedCaseInsensitiveContains(term) || row.id.localizedCaseInsensitiveContains(term)))
        }
    }
}
#endif

struct DevicesPane: View {
    @EnvironmentObject private var directory: DeviceDirectory
    let compact: Bool
    let locked: Bool
    let connect: (DeviceRow,String) -> Void
    let accept: (DeviceRow,LocalShare) -> Void
    @State private var removal: DeviceRow?
    #if os(macOS)
    @State private var deviceSearch = DeviceFilter()
    #endif

    var body: some View {
        #if os(macOS)
        let visible=deviceSearch.apply(directory.rows)
        #else
        let visible=directory.rows
        #endif
        return ScrollView {
            VStack(alignment:.leading,spacing:16) {
                if !directory.message.isEmpty { Text(directory.message).foregroundStyle(.orange) }
                if directory.rows.isEmpty && directory.message.isEmpty {
                    VStack(spacing:12) {
                        Image(systemName:"desktopcomputer").font(.system(size:32)).accessibilityHidden(true)
                        Text("暂无绑定设备")
                    }
                    .foregroundStyle(SparkStyle.muted)
                    .frame(maxWidth:.infinity).padding(.vertical,64)
                }
                #if os(macOS)
                if !directory.rows.isEmpty {
                    HStack(spacing:12) {
                        TextField("搜索设备名或编号",text:$deviceSearch.query)
                            .textFieldStyle(.roundedBorder).accessibilityLabel("搜索设备名或编号")
                        Picker("连接方向",selection:$deviceSearch.role) {
                            Text("全部方向").tag("")
                            Text("我连接的电脑").tag("viewer")
                            Text("连接本机的设备").tag("host")
                        }.labelsHidden().fixedSize()
                        Toggle("仅在线",isOn:$deviceSearch.onlineOnly).toggleStyle(.checkbox)
                        Button("重置"){deviceSearch=DeviceFilter()}.disabled(deviceSearch==DeviceFilter())
                    }
                    if visible.isEmpty {Text("没有匹配的设备").foregroundStyle(SparkStyle.muted)}
                }
                #endif
                ForEach(visible) { row in
                    Divider()
                    let layout = compact ? AnyLayout(VStackLayout(alignment:.leading,spacing:10)) : AnyLayout(HStackLayout(spacing:14))
                    layout {
                        VStack(alignment:.leading,spacing:5) {
                            Text(row.name).font(.headline)
                            Text(detail(row)).font(.callout).foregroundStyle(row.online && row.rights.enabled ? Color.green : SparkStyle.muted)
                        }
                        if !compact { Spacer() }
                        HStack {
                            if !row.localHost && row.connected != true {
                                Button(row.rights.control ? "连接" : "查看"){
                                    directory.connect(row) {connect(row,$0)}
                                }.disabled(locked || !row.online || !row.rights.enabled)
                            }
                            if row.returning || row.connected == true {
                                Button("断开连接",role:.destructive){directory.change("disconnect",row)}
                            }
                            #if os(macOS)
                            if !row.returning && row.connected != true && row.localHost && row.needsCode == true && row.rights.enabled && row.request == nil {
                                Button("查看验证码"){directory.showCode(row)}.disabled(locked)
                            }
                            #endif
                            Button(role:.destructive){removal = row} label:{Image(systemName:"minus.circle")}.accessibilityLabel("解除绑定")
                        }.buttonStyle(.bordered)
                    }
                    #if os(macOS)
                    if row.localHost && row.rights.enabled && row.request != nil && !row.canAnswer {
                        DeviceInvitation(row:row,accept:accept).disabled(locked).id(row.request)
                    }
                    #endif
                }
            }.padding(compact ? 14 : 30).frame(maxWidth:730).frame(maxWidth:.infinity)
        }.disabled(directory.busy)
        .alert("解除绑定？",isPresented:showing($removal),presenting:removal) { row in
            Button("取消",role:.cancel){}
            Button("解除",role:.destructive){directory.change("forget",row)}
        } message: { row in Text("将断开与「\(row.name)」的连接，再次连接需要重新绑定。") }
    }
    private func showing(_ item: Binding<DeviceRow?>) -> Binding<Bool> {
        Binding(get:{item.wrappedValue != nil},set:{ if !$0 {item.wrappedValue = nil} })
    }
    private func detail(_ row:DeviceRow) -> String {
        guard row.rights.enabled else {return "已停用"}
        let status = row.connected == true ? "已连接" : (row.online ? "在线" : "离线")
        let renewal = row.returning ? (row.localHost && row.renewable != true ? " · 固定期限" : " · 心跳续期") : ""
        return status + (row.rights.control ? "" : " · 仅查看") + renewal
    }
}

#if os(macOS)
private struct DeviceInvitation: View {
    @EnvironmentObject private var directory: DeviceDirectory
    let row: DeviceRow
    let accept: (DeviceRow,LocalShare) -> Void
    @State private var options = LocalShare()
    var body: some View {
        Text(row.rights.control ? "请求查看桌面并控制键鼠" : "请求查看桌面（仅查看）")
        if row.rights.unattended {
            Text("连上后 24 小时免验证码，心跳续期。").font(.callout)
        }
        ShareFields(options:$options,rights:row.rights)
        HStack {
            Button("拒绝"){directory.change("decline",row)}
            Button(row.rights.unattended ? "同意连接" : "同意本次"){accept(row,options)}.buttonStyle(.borderedProminent)
        }
    }
}
#endif
