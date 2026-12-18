import SwiftUI
#if os(macOS)
import LocalAuthentication
#endif

struct BindChoice {
    var enabled = false
    var name = ""
    var value: String { enabled ? name.trimmingCharacters(in:.whitespacesAndNewlines) : "" }
    var valid: Bool { !enabled || (!value.isEmpty && value.unicodeScalars.count <= 32 && !value.contains("\0")) }
}

struct BindingFields: View {
    @Binding var choice: BindChoice
    var body: some View {
        Toggle("双方同意后绑定此设备",isOn:$choice.enabled).toggleStyle(.switch)
        if choice.enabled {
            TextField("本机名称，最多 32 个字符",text:$choice.name).sparkInput()
            Text("两端都要在连接前勾选。绑定不会自动授权控制。")
                .font(.caption).foregroundStyle(SparkStyle.muted)
        }
    }
}

struct DeviceRow: Identifiable, Decodable, Equatable, Sendable {
    struct Rights: Decodable, Equatable, Sendable {
        let enabled, control, sound, clipboard, files, unattended: Bool
    }
    let id, role, host, viewer: String
    let hostOnline, viewerOnline: Bool
    let rights: Rights
    let request: String?
    let trustedUntil: Int64?
    var localHost: Bool { role == "host" }
    var name: String { localHost ? viewer : host }
    var online: Bool { localHost ? viewerOnline : hostOnline }
    var expiry: Date { Date(timeIntervalSince1970:TimeInterval(trustedUntil ?? 0)) }
    var trusted: Bool { localHost && expiry > Date() && rights.enabled && rights.unattended }
}

@MainActor
final class DeviceDirectory: ObservableObject {
    @Published private(set) var rows: [DeviceRow] = []
    @Published private(set) var busy = false
    @Published private(set) var message = ""
    private var revision = 0
    private var generation = 0
    var armed: [DeviceRow] { rows.filter(\.trusted) }
    var pending: Bool { rows.contains(where: { $0.localHost && $0.request != nil }) }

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

    private static nonisolated func send(_ op:String, _ row:DeviceRow, hours:Int) async throws {
        try await Task.detached(priority:.userInitiated) {
            let raw = op.withCString { action in row.id.withCString { key in (row.request ?? "").withCString { request in
                SparkManageDevice(UnsafeMutablePointer(mutating:action),UnsafeMutablePointer(mutating:key),
                                  UnsafeMutablePointer(mutating:request),Int32(hours))
            }}}
            if let raw {defer {free(raw)}; throw LinkError(String(cString:raw))}
        }.value
    }

    func change(_ op:String, _ row:DeviceRow, hours:Int = 0) {
        guard !busy else {return}
        busy = true
        revision += 1
        let stamp = generation
        Task {
            defer {busy = false}
            do {
                #if os(macOS)
                if op == "arm" && hours > 0 {
                    let reason = "允许「\(row.name)」在 \(hours) 小时内无需逐次确认访问此 Mac。"
                    guard try await LAContext().evaluatePolicy(.deviceOwnerAuthentication,localizedReason:reason),
                          stamp == generation, Self.localDesktop else {throw LinkError("本机确认已失效。")}
                }
                #endif
                guard stamp == generation else {return}
                try await Self.send(op,row,hours:hours)
                if stamp != generation && op == "arm" && hours > 0 {
                    try? await Self.send("arm",row,hours:0)
                    return
                }
                await refresh()
            } catch { message = error.localizedDescription }
        }
    }

    func reset() {
        revision += 1
        generation += 1
        let previous = armed
        SparkClearApprovals()
        rows.removeAll()
        for row in previous { Task {try? await Self.send("arm",row,hours:0)} }
    }
}

struct QuickDevices: View {
    @EnvironmentObject private var directory: DeviceDirectory
    let connect: (String) -> Void
    var body: some View {
        let devices = directory.rows.filter { !$0.localHost }
        if !devices.isEmpty {
            Menu("连接已绑定电脑") {
                ForEach(devices) { row in
                    Button(row.name + " · " + (row.online ? "在线" : "离线")) {connect(row.id)}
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

    func apply(_ rows:[DeviceRow]) -> (rows:[DeviceRow],summary:String) {
        let term=query.trimmingCharacters(in:.whitespacesAndNewlines)
        var priority=[DeviceRow](),others=[DeviceRow](),online=0
        var extra=false
        for row in rows {
            let available=row.online && row.rights.enabled
            if available {online+=1}
            let matches=(!onlineOnly || available) && (role.isEmpty || role==row.role) &&
                (term.isEmpty || row.name.localizedCaseInsensitiveContains(term) || row.id.localizedCaseInsensitiveContains(term))
            // Filters must not conceal pending decisions or the revoke button.
            if row.localHost && (row.request != nil || row.trusted) {
                priority.append(row)
                if !matches {extra=true}
            } else if matches {others.append(row)}
        }
        let visible=priority+others
        let count=visible.isEmpty ? "没有匹配的设备" : "显示 \(visible.count) 台"
        return (visible,"在线 \(online) / \(rows.count) · "+count+(extra ? " · 连接请求和有效授权始终显示" : ""))
    }
}
#endif

struct DevicesPane: View {
    @EnvironmentObject private var directory: DeviceDirectory
    let compact: Bool
    let connect: (DeviceRow,Bool) -> Void
    let accept: (DeviceRow,LocalShare) -> Void
    @State private var relay = false
    @State private var removal: DeviceRow?
    @State private var approval: DeviceRow?
    @State private var hours = 1
    #if os(macOS)
    @State private var deviceSearch = DeviceFilter()
    #endif

    var body: some View {
        #if os(macOS)
        let result=deviceSearch.apply(directory.rows)
        let visible=result.rows
        #else
        let visible=directory.rows
        #endif
        return ScrollView {
            VStack(alignment:.leading,spacing:16) {
                HStack {
                    Toggle("仅使用中转",isOn:$relay).toggleStyle(.switch)
                    Spacer()
                    Button { Task {await directory.refresh()} } label: {Image(systemName:"arrow.clockwise")}
                        .accessibilityLabel("刷新设备")
                }
                if !directory.message.isEmpty { Text(directory.message).foregroundStyle(.orange) }
                if directory.rows.isEmpty && directory.message.isEmpty {
                    Text("暂无绑定设备。连接前，双方都要勾选绑定并填写本机名称。").foregroundStyle(SparkStyle.muted)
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
                    Text(result.summary).font(.callout.monospacedDigit()).foregroundStyle(SparkStyle.muted)
                }
                #endif
                ForEach(visible) { row in
                    FeatureCard(compact:compact) {
                        PanelTitle(icon:row.localHost ? "person.crop.circle" : "desktopcomputer",
                                   title:row.name,detail:detail(row),live:row.online && row.rights.enabled)
                        if row.rights.enabled {
                            if row.localHost {
                                #if os(macOS)
                                if row.request != nil {
                                    DeviceInvitation(row:row,accept:accept).id(row.request)
                                }
                                if row.trusted {
                                    Text("无人值守至 \(row.expiry.formatted())").foregroundStyle(.orange)
                                    Button("撤销授权",role:.destructive){directory.change("arm",row)}
                                } else if row.rights.unattended {
                                    HStack {
                                        Picker("授权时长",selection:$hours) {
                                            ForEach([1,8,24],id:\.self) { Text("\($0) 小时").tag($0) }
                                        }
                                        Button("授权无人值守"){approval = row}
                                    }
                                }
                                #endif
                            } else {
                                Button(row.rights.control ? "请求连接" : "请求查看"){connect(row,relay)}
                                    .disabled(!row.online).buttonStyle(SparkButtonStyle())
                            }
                        }
                        Button("解除绑定",role:.destructive){removal = row}
                    }.disabled(!directory.message.isEmpty && !row.trusted)
                }
            }.padding(compact ? 14 : 30).frame(maxWidth:730).frame(maxWidth:.infinity)
        }.disabled(directory.busy)
        .alert("解除绑定？",isPresented:showing($removal),presenting:removal) { row in
            Button("取消",role:.cancel){}
            Button("解除",role:.destructive){directory.change("forget",row)}
        } message: { row in Text("将断开与「\(row.name)」的连接，再次连接需要重新绑定。") }
        .alert("允许无人值守访问？",isPresented:showing($approval),presenting:approval) { row in
            Button("取消",role:.cancel){}
            Button("本机验证并授权"){directory.change("arm",row,hours:hours)}
        } message: { row in
            Text("仅限「\(row.name)」(\(row.id.prefix(8)))，有效期 \(hours) 小时。已登录且未锁屏时可直接连接。不会自动共享文件、剪贴板或声音。")
        }
    }
    private func showing(_ item: Binding<DeviceRow?>) -> Binding<Bool> {
        Binding(get:{item.wrappedValue != nil},set:{ if !$0 {item.wrappedValue = nil} })
    }
    private func detail(_ row:DeviceRow) -> String {
        let status = row.rights.enabled ? (row.online ? "在线" : "离线") : "已停用"
        return "\(status) · \(row.localHost ? "主控端" : "被控端") · \(row.id.prefix(8))"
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
        ShareFields(options:$options,rights:row.rights)
        HStack {
            Button("拒绝"){directory.change("decline",row)}
            Button("同意本次"){accept(row,options)}.buttonStyle(.borderedProminent)
        }
    }
}
#endif
