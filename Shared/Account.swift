import SwiftUI

@MainActor
final class AccessModel: ObservableObject {
    struct State: Decodable, Equatable {
        var phase = "server"
        var server = ""
        var authenticated = false
        var retrying = false
        var expiresAt: Int64 = 0
        var url = ""
        var dingTalkURL = ""
        var error = ""
    }
    @Published private(set) var state = State()
    @Published private(set) var busy = false
    @Published private(set) var viaDingTalk = false
    @Published var address = ""
    @Published var invitation = ""
    @Published var message = ""
    let bundled: String = {
        guard let raw = SparkRelay() else { return "" }
        defer { free(raw) }
        return String(cString:raw)
    }()
    var fixed: Bool { !bundled.isEmpty }
    private let key = "spark-sharkode.server"
    private var started = false

    var ready: Bool { state.phase == "ready" }
    var server: String { state.server }
    var needsRefresh: Bool {
        ready || state.phase == "authorizing"
    }

    func start() async {
        if !started {
            started = true
            let saved = fixed ? bundled : (UserDefaults.standard.string(forKey:key) ?? "")
            if saved.hasPrefix("https://") && !saved.contains("?") && !saved.contains("#") {
                address = saved
                await run("connect", saved)
            }
        }
        while !Task.isCancelled {
            do { try await Task.sleep(for:.seconds(2)) } catch { return }
            if needsRefresh { await run("status") }
        }
    }

    func useInvitation(_ text: String) {
        let link = text.trimmingCharacters(in:.whitespacesAndNewlines)
        guard link.hasPrefix("spark-sharkode://"), let query = link.firstIndex(of:"?") else { return }
        invitation = link
        address = "https://" + link[link.index(link.startIndex,offsetBy:"spark-sharkode://".count)..<query]
    }

    @discardableResult
    func run(_ op: String, _ input: String = "") async -> URL? {
        guard !busy else { return nil }
        if op != "status" { busy = true; message = "" }
        defer { if op != "status" { busy = false } }
        let previous = state
        let result: State? = await Task.detached(priority:.userInitiated) {
            let raw = op.withCString { name in
                input.withCString { value in
                    SparkAccount(UnsafeMutablePointer(mutating:name),UnsafeMutablePointer(mutating:value))
                }
            }
            guard let raw else { return nil }
            defer { free(raw) }
            return try? JSONDecoder().decode(State.self,from:Data(String(cString:raw).utf8))
        }.value
        if op == "status", busy || previous != state { return nil }
        guard let result else {
            state = State()
            message = "登录服务没有响应，请重新打开客户端。"
            return nil
        }
        if result.phase != "authorizing" || op == "browser" { viaDingTalk = false }
        if result != state { state = result }
        if op == "logout" {
            UserDefaults.standard.removeObject(forKey:key)
            invitation = ""
            address = bundled
        } else if op == "connect", result.error.isEmpty {
            address = result.server
            if !fixed { UserDefaults.standard.set(result.server,forKey:key) }
        }
        if !result.error.isEmpty { message = result.error }
        if result.phase == "server", op == "status" { invitation = "" }
        return result.url.isEmpty ? nil : URL(string:result.url)
    }

    func authorize(inBrowser: Bool = false) async {
        guard let browser = await run(inBrowser ? "browser" : "login") else { return }
        if !state.dingTalkURL.isEmpty, let app = URL(string:state.dingTalkURL), await launch(app) {
            viaDingTalk = state.phase == "authorizing"
            return
        }
        if state.phase == "authorizing", !(await launch(browser)) {
            await run("cancel")
            message = "无法打开钉钉或浏览器，请重新登录。"
        }
    }

    private func launch(_ url: URL) async -> Bool {
        #if os(iOS)
        return await UIApplication.shared.open(url)
        #else
        return NSWorkspace.shared.open(url)
        #endif
    }

    func signOut() {
        Task { await run("logout") }
    }
}

struct AccessGate<Content: View>: View {
    @StateObject private var account = AccessModel()
    @Environment(\.scenePhase) private var scene
    @ViewBuilder let content: (AccessModel) -> Content

    var body: some View {
        Group {
            if account.ready {
                content(account).environmentObject(account)
            } else {
                LoginPage(account:account)
            }
        }
        .task { await account.start() }
        .onChange(of:scene) { _, phase in
            if phase == .active && account.needsRefresh { Task { await account.run("status") } }
        }
        .tint(SparkStyle.blue)
        .preferredColorScheme(.light)
    }
}

private struct LoginPage: View {
    @ObservedObject var account: AccessModel
    @State private var scanning = false
    private var step: String { account.state.phase }
    private var empty: Bool {
        switch step {
        case "server": return !account.fixed && account.address.trimmingCharacters(in:.whitespaces).isEmpty
        default: return false
        }
    }

    var body: some View {
        #if os(macOS)
        HStack(spacing:0) {
            ZStack(alignment:.topLeading) {
                SparkStyle.rail
                VStack(alignment:.leading,spacing:0) {
                    SparkBrand()
                    Spacer()
                    LinkIllustration().frame(height:186).accessibilityHidden(true)
                    Text("远程桌面").font(.system(size:28,weight:.bold)).padding(.top,16)
                    Text("安全连接你的设备").font(.system(size:15)).foregroundStyle(SparkStyle.muted).padding(.top,9)
                    Spacer()
                }.padding(.horizontal,34).padding(.vertical,38)
            }.frame(width:302)
            VStack { form.frame(maxWidth:354) }.padding(.horizontal,36).frame(maxWidth:.infinity,maxHeight:.infinity)
        }.background(.white)
        #else
        ScrollView {
            VStack(alignment:.leading,spacing:38) {
                SparkBrand()
                form
            }.padding(.horizontal,24).padding(.vertical,40).frame(maxWidth:484)
                .frame(maxWidth:.infinity)
        }
        .background(SparkStyle.canvas.ignoresSafeArea())
        .sheet(isPresented:$scanning) {
            Scanner { value in
                scanning = false
                if let value { account.useInvitation(value) }
                else { account.message = "无法打开相机，请粘贴配对链接。" }
            }
        }
        #endif
    }

    private var form: some View {
        VStack(alignment:.leading,spacing:16) {
            Text(step == "server" ? "连接服务" : step == "login" ? "钉钉登录" : "等待钉钉授权")
                .font(.system(size:26,weight:.bold)).foregroundStyle(SparkStyle.ink)
            Text(step == "server" ? (account.fixed ? "连接远程桌面服务" : "输入中转地址，或粘贴电脑端的配对链接。") :
                    step == "login" ? "请使用所属企业的钉钉账号登录。" : "授权成功后将自动登录。")
                .font(.system(size:14)).foregroundStyle(SparkStyle.muted).fixedSize(horizontal:false,vertical:true)
            if step == "server" && !account.fixed {
                TextField("HTTPS 中转地址",text:$account.address)
                    .textContentType(.URL)
                    #if os(iOS)
                    .keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled()
                    #endif
                    .sparkInput()
                    .onSubmit(submit)
                    .onChange(of:account.address) { _, value in
                        if value.hasPrefix("spark-sharkode://") { account.useInvitation(value) }
                    }
                if !account.invitation.isEmpty {
                    Label("已读取配对链接",systemImage:"checkmark.circle.fill").foregroundStyle(SparkStyle.green)
                }
            } else if step == "authorizing" {
                ProgressView().accessibilityLabel("等待授权")
            }
            if !account.message.isEmpty {
                Text(account.message).font(.callout).foregroundStyle(Color.red).fixedSize(horizontal:false,vertical:true)
            }
            if step == "authorizing" {
                if account.viaDingTalk {
                    Button("改用浏览器登录") { Task { await account.authorize(inBrowser:true) } }
                        .buttonStyle(.borderless)
                }
                Button("取消登录") { Task { await account.run("cancel") } }
                    .buttonStyle(.borderless)
            } else {
                Button(action:submit) {
                    if account.busy { ProgressView().controlSize(.small).tint(.white) }
                    else {
                        Label(step == "server" ? (account.fixed ? "重新连接" : "继续") : "使用钉钉登录",
                              systemImage:step == "login" ? "arrow.up.right.square" : "arrow.right")
                            .labelStyle(.titleAndIcon)
                    }
                }.buttonStyle(SparkButtonStyle()).disabled(empty || account.busy)
            }
            if step != "server" && !account.fixed {
                Button("切换服务器") { account.signOut() }.buttonStyle(.borderless)
            }
            #if os(iOS)
            if step == "server" && !account.fixed && Scanner.supported {
                Button("扫描配对码",systemImage:"qrcode.viewfinder"){scanning=true}
            }
            #endif
        }.disabled(account.busy)
    }

    private func submit() {
        guard !empty, !account.busy, step != "authorizing" else {return}
        Task {
            if step == "server" { await account.run("connect",account.address) }
            else { await account.authorize() }
        }
    }
}
