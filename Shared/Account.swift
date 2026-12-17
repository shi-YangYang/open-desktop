import SwiftUI

@MainActor
final class AccessModel: ObservableObject {
    struct State: Decodable, Equatable {
        var phase = "server"
        var server = ""
        var authenticated = false
        var retrying = false
        var expiresAt: Int64 = 0
        var confirmExpiresAt: Int64 = 0
        var url = ""
        var error = ""
    }
    @Published private(set) var state = State()
    @Published private(set) var busy = false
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
        ready || (state.phase == "confirm" && Date().timeIntervalSince1970 >= Double(state.confirmExpiresAt))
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
    @Environment(\.openURL) private var openURL
    @State private var code = ""
    @State private var scanning = false
    private var step: String { account.state.phase }
    private var empty: Bool {
        switch step {
        case "server": return !account.fixed && account.address.trimmingCharacters(in:.whitespaces).isEmpty
        case "confirm": return code.count != 8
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
            Text(step == "server" ? "连接服务" : step == "login" ? "钉钉登录" : "确认登录")
                .font(.system(size:26,weight:.bold)).foregroundStyle(SparkStyle.ink)
            Text(step == "server" ? (account.fixed ? "连接内置中转服务" : "输入中转地址，或粘贴电脑端的配对链接。") :
                    step == "login" ? "请使用所属企业的钉钉账号登录。" : "在浏览器完成钉钉授权，输入页面显示的 8 位确认码。")
                .font(.system(size:14)).foregroundStyle(SparkStyle.muted).fixedSize(horizontal:false,vertical:true)
            if step == "server" && !account.fixed {
                TextField("https://desk.example.org",text:$account.address)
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
            } else {
                Label(account.fixed ? account.bundled : account.server,systemImage:"network").font(.callout).foregroundStyle(SparkStyle.muted)
                if step == "confirm" {
                    if account.state.confirmExpiresAt > 0 {
                        let deadline = Date(timeIntervalSince1970: Double(account.state.confirmExpiresAt))
                        Label("请在 \(deadline.formatted(date: .omitted, time: .standard)) 前确认",systemImage:"clock")
                            .font(.callout.monospacedDigit()).foregroundStyle(SparkStyle.muted)
                    }
                    TextField("8 位确认码",text:$code)
                        .textContentType(.oneTimeCode)
                        #if os(iOS)
                        .keyboardType(.numberPad)
                        #endif
                        .sparkInput().onSubmit(submit)
                }
            }
            if !account.message.isEmpty {
                Text(account.message).font(.callout).foregroundStyle(Color.red).fixedSize(horizontal:false,vertical:true)
            }
            Button(action:submit) {
                if account.busy { ProgressView().controlSize(.small).tint(.white) }
                else {
                    Label(step == "server" ? (account.fixed ? "重新连接" : "继续") : step == "login" ? "使用钉钉登录" : "确认登录",
                          systemImage:step == "login" ? "arrow.up.right.square" : "arrow.right")
                        .labelStyle(.titleAndIcon)
                }
            }.buttonStyle(SparkButtonStyle()).disabled(empty || account.busy)
            if step == "confirm" || (step == "login" && !account.fixed) {
                HStack {
                    if step == "confirm" {
                        Button("重新授权") {code = "";Task {await account.run("cancel")}}
                    }
                    if !account.fixed {
                        Spacer()
                        Button("切换服务器") {code = "";account.signOut()}
                    }
                }.buttonStyle(.borderless)
            }
            #if os(iOS)
            if step == "server" && !account.fixed && Scanner.supported {
                Button("扫描配对码",systemImage:"qrcode.viewfinder"){scanning=true}
            }
            #endif
        }.disabled(account.busy)
            .onChange(of: step) { _, _ in code = "" }
    }

    private func submit() {
        guard !empty, !account.busy else {return}
        let action = step == "server" ? "connect" : step
        let input = step == "server" ? account.address : code
        code = ""
        Task {
            if let url = await account.run(action,input) {
                openURL(url) { ok in if !ok {account.message="无法打开浏览器，请重新授权。"} }
            }
        }
    }
}
