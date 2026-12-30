import Combine
import SwiftUI
import UIKit

@MainActor
final class PhoneClient: ObservableObject {
    enum Panel: String, Identifiable {
        case camera = "扫码连接", source = "画面", picture = "画质", clipboard = "剪贴板"
        var id: String { rawValue }
    }
    let account = AccessModel()
    let directory = DeviceDirectory()
    private let defaults = UserDefaults.standard
    private let updateKey = "spark-sharkode.update-server"
    private var autoUpdate: Bool {
        let saved = defaults.string(forKey:updateKey) ?? ""
        return !saved.isEmpty && (account.fixed || saved == account.server)
    }
    private var name: String {
        get { defaults.string(forKey:"spark.mobile.name") ?? "" }
        set {
            let value = newValue.trimmingCharacters(in:.whitespacesAndNewlines)
            if value.unicodeScalars.count <= 32 && !value.contains("\0") {
                defaults.set(value, forKey:"spark.mobile.name")
            }
        }
    }
    private var sessionList: [PhoneSession] = []
    private var serial = 0
    private var tokens = Set<AnyCancellable>()
    private var scheduled = false
    private var mounted = false
    private var message = ""
    private var deviceSave: [String:Any]?
    private var refreshTask: Task<Void,Never>?
    private var versionNote = ""
    private var updateTask: Task<Void,Never>?
    private var store: URL?
    @Published private(set) var ready = false
    weak var surface: UIView?
    private var manualOrientation = false
    @Published private(set) var selected: PhoneSession? {
        didSet {
            toolsOpen = false
            if manualOrientation {
                manualOrientation = false
                surface?.window?.windowScene?.requestGeometryUpdate(.iOS(interfaceOrientations: .all))
            }
        }
    }
    @Published private(set) var toolsOpen = false
    private var landscape = false
    @Published var panel: Panel?
    @Published var verification: DeviceRow?
    @Published var removal: DeviceRow?
    @Published var rename: PhoneSession?
    @Published var importing = false
    @Published var exporting = false
    @Published var document: VerifiedDocument?
    private var importSource: FilePipe?

    init() {
        account.$state.map { $0.phase == "ready" }.removeDuplicates()
            .receive(on:DispatchQueue.main).sink { [weak self] in self?.accountChanged($0) }
            .store(in:&tokens)
        for publisher in [account.objectWillChange, directory.objectWillChange] {
            publisher.sink { [weak self] _ in self?.changed() }.store(in:&tokens)
        }
    }

    private func accountChanged(_ available: Bool) {
        guard ready != available else { return }
        ready = available
        if !available {
            deviceSave = nil
            refreshTask?.cancel()
            refreshTask = nil
            panel = nil
            verification = nil
            removal = nil
            updateTask?.cancel()
            updateTask = nil
            store = nil
            versionNote = ""
            closeSessions()
            directory.reset()
        } else {
            if autoUpdate { checkVersion() }
            if !account.invitation.isEmpty {
                let link = account.invitation
                account.invitation = ""
                connect(link)
            }
        }
        changed()
    }

    func closeSessions() {
        for tab in sessionList { tab.viewer.disconnect() }
        sessionList.removeAll()
        selected = nil
        importSource = nil
        document = nil
        verification = nil
        removal = nil
        importing = false
        exporting = false
        rename = nil
        if panel != .camera { panel = nil }
        changed()
    }

    func orientRemote(landscape: Bool) {
        self.landscape = landscape
        toolsOpen = false
        selected?.fill = true
        selected?.viewer.touch.reset()
        changed()
    }

    // Coalesce the account, directory, tab and file state before crossing to JS.
    func changed() {
        guard mounted, !scheduled else { return }
        scheduled = true
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            scheduled = false
            if let tab = selected, !tab.viewer.active {
                message = tab.viewer.error
                selected = nil
                panel = nil
            }
            sessionList.removeAll { !$0.viewer.active }
            publish()
        }
    }

    private func publish() {
        let phase = account.state.phase
        var data: [String:Any] = [
            "phase":phase, "fixed":account.fixed, "busy":account.busy,
            "offline":false, "signedIn":account.state.authenticated, "retrying":account.state.retrying,
            "viaDingTalk":account.viaDingTalk,
            "error":account.message, "canScan":Scanner.supported
        ]
        if account.ready {
            data["tabs"] = sessionList.map { tab in
                let id = tab.viewer.deviceID
                if let row = directory.rows.first(where: { $0.role == "viewer" && $0.id == id }) {
                    tab.title = row.name
                    tab.group = row.group ?? ""
                    tab.suffix = String((row.number ?? "").suffix(4))
                }
                return ["id":tab.id, "title":tab.label, "device":id, "group":tab.group, "suffix":tab.suffix]
            }
            if let tab = selected {
                var snapshot = tab.describe()
                snapshot["landscape"] = landscape
                snapshot["toolsOpen"] = toolsOpen
                snapshot["fill"] = landscape && tab.fill
                data["session"] = snapshot
            }
            data["devices"] = (selected == nil ? directory.rows.filter { !$0.localHost } : []).map { row -> [String:Any] in
                ["id":row.id, "name":row.host, "number":row.number ?? "", "enabled":row.rights.enabled, "online":row.online,
                 "alias":row.alias ?? "", "group":row.group ?? "", "favorite":row.favorite == true, "lastConnected":row.lastConnected ?? 0,
                 "connected":row.connected == true, "control":row.rights.control, "hostLocked":row.hostLocked == true,
                 "needsCode":row.needsCode == true, "canReturn":row.returning,
                 "sharing":row.sharing == true, "unbound":row.role != "viewer",
                 "bookKey":row.bookKey ?? "", "saved":row.role == "saved", "self":row.role == "self", "canImport":row.canImport == true,
                 "onlineSince":row.onlineSince ?? 0, "accountJoin":row.accountJoin == true, "needsPassword":row.needsPassword == true]
            }
            data["stale"] = !directory.message.isEmpty
            data["deviceSave"] = deviceSave
            data["refreshingDevices"] = refreshTask != nil
            data["message"] = message
            data["name"] = name
            data["version"] = Bundle.main.object(forInfoDictionaryKey:"CFBundleShortVersionString") as? String ?? "—"
            data["updates"] = ["auto":autoUpdate, "checking":updateTask != nil, "available":store != nil,
                               "message":versionNote] as [String:Any]
        }
        guard let bytes = try? JSONSerialization.data(withJSONObject:data),
              let json = String(data:bytes, encoding:.utf8) else { return }
        NotificationCenter.default.post(name:.init("SparkMobileSnapshot"),object:json)
    }

    private func checkVersion() {
        guard updateTask == nil, account.ready else { return }
        if let store { UIApplication.shared.open(store); return }
        versionNote = ""
        updateTask = Task {
            do {
                let info = try await UpdateTransport.check()
                guard !Task.isCancelled, account.ready else { return }
                if let release = info.release, let value = release.store, let url = URL(string:value) {
                    store = url
                    versionNote = "可更新至 v" + release.version
                } else { versionNote = "已是最新版本" }
            } catch {
                guard !Task.isCancelled else { return }
                versionNote = "暂时无法检查"
            }
            updateTask = nil
            changed()
        }
    }

    func receive(_ notification: Notification) {
        guard let op = notification.object as? String,
              let raw = notification.userInfo?["data"] as? String,
              let data = try? JSONSerialization.jsonObject(with: Data(raw.utf8)) as? [String:Any] else { return }
        if op == "ready" { mounted = true; changed(); return }
        guard UIApplication.shared.applicationState == .active else { return }
        defer { changed() }
        let value = data["value"] as? String ?? ""
        let id = data["id"] as? String ?? ""
        let on = data["enabled"] as? Bool == true
        if op == "scan", selected == nil, Scanner.supported { panel = .camera; return }
        if op == "logout", sessionList.isEmpty { account.signOut(); return }
        if !account.ready {
            if op == "login" { login(value) }
            if op == "browserLogin", account.viaDingTalk {
                Task { await account.authorize(inBrowser:true) }
            }
            if op == "cancelLogin" && account.state.phase == "authorizing" {
                Task { await account.run("cancel") }
            }
            return
        }
        if op == "tab" || op == "rename" {
            if let tab = sessionList.first(where: { $0.id == id }) {
                if op == "tab" { select(tab) }
                else { rename = tab }
            }
            return
        }
        if let tab = selected {
            if op == "home" { select(nil) }
            else if op == "remote", id == tab.id { command(tab, data["tool"] as? String ?? "", value) }
            return
        }
        switch op {
        case "refreshDevices":
            guard refreshTask == nil, !directory.busy else { return }
            refreshTask = Task {
                await directory.refresh()
                guard !Task.isCancelled else { return }
                refreshTask = nil
                changed()
            }
        case "name": name = value
        case "dismiss": message = ""
        case "connect":
            name = data["name"] as? String ?? name
            let number = data["number"] as? String ?? ""
            connect(data[number.isEmpty ? "link" : "password"] as? String ?? "", number:number)
        case "update": checkVersion()
        case "autoUpdate": defaults.set(on ? account.server : "", forKey:updateKey)
        case "edit", "group":
            let row = directory.rows.first { $0.id == id && ($0.role == "viewer" || (!$0.localHost && $0.bookKey != nil)) }
            let saveID = data["saveId"] as? String
            guard op == "group" || row != nil else {
                if let saveID { deviceSave = ["id":saveID, "ok":false] }
                return
            }
            if let saveID {
                directory.change(op,row,payload:raw) { [weak self] ok in
                    self?.deviceSave = ["id":saveID, "ok":ok]
                    self?.changed()
                }
            } else { directory.change(op,row,payload:raw) }
        case "join", "disconnect", "forget":
            guard let row = directory.rows.first(where: { $0.id == id && $0.role == "viewer" }) else { return }
            if op == "disconnect" { directory.change("disconnect",row) }
            else if op == "forget" { removal = row }
            else if row.online, row.rights.enabled, row.connected != true, row.hostLocked != true, directory.message.isEmpty {
                if row.needsPassword == true { connect(data["password"] as? String ?? "",device:row) }
                else if row.needsCode == true { verification = row }
                else { connect("",device:row) }
            }
        default: break
        }
    }

    private func login(_ input: String) {
        Task {
            switch account.state.phase {
            case "server":
                if !account.fixed && input.hasPrefix("spark-sharkode://") {
                    account.useInvitation(input)
                } else {
                    account.invitation = ""
                    account.address = account.fixed ? account.bundled : input
                }
                await account.run("connect",account.address)
            case "login": await account.authorize()
            default: return
            }
        }
    }

    func scanned(_ value: String?) {
        panel = nil
        guard let value else {
            if account.ready { message = "相机暂不可用，可粘贴配对链接。" }
            else { account.message = "无法打开相机。" }
            changed()
            return
        }
        if account.ready { connect(value) }
        else if !account.fixed && account.state.phase == "server" { login(value) }
    }

    func verify(_ row: DeviceRow, code: String) {
        guard let latest = directory.rows.first(where: { $0.id == row.id && !$0.localHost }),
              directory.message.isEmpty, latest.online, latest.rights.enabled,
              latest.connected != true, latest.hostLocked != true, latest.needsCode == true else {
            message = "设备状态已变更，请重新连接。"
            changed()
            return
        }
        connect(code, device: latest)
    }

    private func connect(_ input: String, device: DeviceRow? = nil, number: String = "") {
        guard account.ready, selected == nil, UIApplication.shared.applicationState != .background else { return }
        if let device, let tab = sessionList.first(where: { $0.viewer.deviceID == device.id }) {
            select(tab)
            return
        }
        guard sessionList.count < 6 else { message = "最多同时连接 6 台设备。"; changed(); return }
        message = ""
        serial += 1
        let shared = directory.message.isEmpty && !number.isEmpty ?
            directory.rows.first { !$0.localHost && $0.sharing == true && $0.number == number } : nil
        let source = device ?? shared
        let title = source?.name ?? (number.isEmpty ? "桌面 \(serial)" : number)
        let tab = PhoneSession(title:title) { [weak self] in self?.changed() }
        tab.group = source?.group ?? ""
        tab.suffix = String((source?.number ?? number).suffix(4))
        sessionList.append(tab)
        selected = tab
        tab.viewer.connect(input,
                           name:device == nil ? (name.isEmpty ? "iOS 设备" : name) : "", device:device, number:number)
        changed()
    }

    private func select(_ tab: PhoneSession?) {
        guard selected !== tab else { return }
        selected?.hardware = false
        selected?.viewer.activateTab(false)
        selected = tab
        tab?.viewer.activateTab(true)
    }

    private func command(_ tab: PhoneSession, _ tool: String, _ value: String) {
        let viewer = tab.viewer
        let files = viewer.files
        if tool == "tools" {
            toolsOpen = landscape && value == "open"
            return
        }
        if tool != "rightClick", viewer.touch.rightClick { viewer.touch.reset() }
        switch tool {
        case "end": viewer.disconnect()
        case "focus": tab.hardware = false; tab.focused.toggle()
        case "orientation":
            guard let scene = surface?.window?.windowScene else { return }
            tab.hardware = false
            manualOrientation = true
            let target: UIInterfaceOrientationMask = value == "landscape" ? .landscape : .portrait
            scene.requestGeometryUpdate(.iOS(interfaceOrientations: target)) { [weak self, weak tab] _ in
                guard let self, let tab, self.selected === tab else { return }
                self.manualOrientation = false
                tab.viewer.error = "当前窗口无法旋转，请在全屏下重试。"
            }
        case "fit": tab.fill = value == "fill"
        case "pause": tab.hardware = false; viewer.toggleInputPause()
        case "source": panel = .source
        case "quality": if viewer.canTune { panel = .picture }
        case "sound": viewer.toggleSound()
        case "clipboard": if viewer.clipboard.available { panel = .clipboard }
        case "hardware":
            if !viewer.inputPaused, !viewer.readOnly, viewer.image != nil { tab.hardware.toggle() }
        case "rightClick":
            viewer.touch.arm(value == "on" && viewer.online && viewer.image != nil && !viewer.readOnly && !viewer.inputPaused)
        case "key": viewer.send(.manualKey(value))
        case "text": if !value.isEmpty, value.utf8.count <= 4096 { viewer.send(.manualText(value)) }
        case "file":
            if let pipe = files.pipe, files.state.id.isEmpty {
                importSource = pipe
                importing = true
            }
        case "accept", "cancel":
            if !value.isEmpty && files.state.id == value { files.command(tool,id:value) }
        case "save":
            if let pipe = files.pipe, files.state.state == "verified", files.state.id == value {
                document = VerifiedDocument(files.state,pipe)
                exporting = true
            }
        default: break
        }
    }

    func picked(_ result: Result<URL,Error>) {
        defer { importSource = nil }
        guard let pipe = importSource, let files = selected?.viewer.files, pipe === files.pipe else { return }
        if case .success(let url) = result { files.send(url, through:pipe) }
        if case .failure(let error) = result { files.error = error.localizedDescription }
    }
    func saved(_ result: Result<URL,Error>) {
        defer { document = nil }
        guard let doc = document, let files = selected?.viewer.files, doc.owner === files.pipe else { return }
        if case .success = result { files.command("save",id:doc.file.id) }
        if case .failure(let error) = result { files.error = error.localizedDescription }
    }
}
