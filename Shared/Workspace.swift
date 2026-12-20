import SwiftUI

private enum Destination: String, CaseIterable {
    case home = "首页"
    case devices = "设备列表"
    case settings = "设置"

    var symbol: String {
        switch self {
        case .home: return "house"
        case .devices: return "rectangle.on.rectangle"
        case .settings: return "gearshape"
        }
    }
}

struct ClientWorkspace: View {
    @EnvironmentObject private var account: AccessModel
    @StateObject private var tabs = ViewerTabs()
    @StateObject private var directory = DeviceDirectory()
    @StateObject private var connection = ConnectionOptions()
    @StateObject private var host = Host()
    @StateObject private var bar = HostBar()
    @State private var page: Destination = .home
    @State private var enteredCode = ""
    private var locked: Bool { host.active || tabs.busy }

    var body: some View {
        HStack(spacing:0) {
            if !tabs.busy { sidebar }
            ZStack {
                // Keep auto-check mounted, without displaying an update button
                // outside Settings or interrupting a remote session.
                PreferencesPane(compact:false)
                    .opacity(page == .settings ? 1 : 0)
                    .accessibilityHidden(page != .settings)
                    .allowsHitTesting(page == .settings)
                    .disabled(page != .settings)
                switch page {
                case .home:
                    ViewerPager(tabs:tabs,compact:false)
                        .environmentObject(host)
                        .environmentObject(tabs)
                case .devices:
                    DevicesPane(compact:false,locked:locked) { row,code in
                        guard !locked, let viewer = tabs.items.first(where: { $0.id == tabs.selected })?.model else { return }
                        page = .home
                        viewer.connect(code,onlyRelay:connection.relayOnly,device:row)
                    } accept: { row, options in
                        guard !locked else {return}
                        page = .home
                        host.start(options:options,device:row)
                    }
                case .settings: EmptyView()
                }
            }
            .frame(maxWidth:.infinity,maxHeight:.infinity)
            .padding(.top,44)
        }
        .environmentObject(directory)
        .environmentObject(connection)
        .alert("设备验证码",isPresented:Binding(
            get: {directory.prompt != nil}, set: {if !$0 {directory.prompt = nil}}
        ),presenting:directory.prompt) { item in
            if let submit = item.submit {
                SecureField("8 位设备验证码",text:$enteredCode)
                Button("连接") { submit(enteredCode) }.disabled(enteredCode.count != 8)
            }
            Button(item.submit == nil ? "关闭" : "取消",role:.cancel) {}
        } message: { item in
            Text(item.submit == nil ? "仅限「\(item.name)」，5 分钟内可用一次。\n\(item.code)" : "请在「\(item.name)」的设备列表中查看验证码。")
        }
        .task(id:directory.prompt?.id) {
            enteredCode = ""
            guard let item = directory.prompt, item.submit == nil else {return}
            do {try await Task.sleep(for:.seconds(300))} catch {return}
            if directory.prompt?.id == item.id {directory.prompt = nil}
        }
        .task {
            await directory.watch {
                guard !locked, !directory.busy, let row = directory.rows.first(where: { $0.canAnswer }) else {return}
                guard DeviceDirectory.localDesktop else {directory.reset();return}
                directory.prompt = nil
                page = .home
                host.start(device:row,automatic:true)
            }
        }
        .foregroundStyle(SparkStyle.ink)
        .background(.white)
        .onAppear { bar.attach(to:host,directory:directory) }
        .onDisappear {
            bar.detach()
            directory.reset()
            tabs.closeAll()
            host.stop()
        }
        // Locking the screen can precede both display sleep and user switching.
        // This must also cover an inactive tab with the capture loop suspended.
        .task(id:host.active || !directory.armed.isEmpty) {
            while !Task.isCancelled && (host.active || !directory.armed.isEmpty) {
                guard DeviceDirectory.localDesktop else {
                    directory.reset()
                    host.stop("桌面已锁定，已停止共享和心跳续期。")
                    return
                }
                do {try await Task.sleep(for:.seconds(1))} catch {return}
            }
        }
        .onReceive(NSWorkspace.shared.notificationCenter.publisher(for:NSWorkspace.sessionDidResignActiveNotification)) { _ in
            directory.reset(); host.stop()
        }
        .onReceive(NSWorkspace.shared.notificationCenter.publisher(for:NSWorkspace.screensDidSleepNotification)) { _ in
            directory.reset(); host.stop()
        }
        .onReceive(NotificationCenter.default.publisher(for:NSApplication.willTerminateNotification)) { _ in
            tabs.closeAll()
            host.stop()
        }
    }

    private var sidebar: some View {
        VStack(spacing:5) {
            Image(systemName:"desktopcomputer")
                .font(.system(size:27,weight:.medium))
                .foregroundStyle(SparkStyle.blue)
                .frame(width:62,height:62)
                .background(.white,in:Circle())
                .overlay(alignment:.bottomTrailing) {
                    Circle().fill(account.state.retrying ? Color.orange : SparkStyle.green)
                        .frame(width:13,height:13).overlay(Circle().stroke(.white,lineWidth:2))
                        .padding(4)
                }
            Text(connection.displayName).lineLimit(1).truncationMode(.middle)
                .font(.system(size:17,weight:.semibold)).padding(.top,6)
            Text(account.state.retrying ? "正在重试" : account.state.authenticated ? "钉钉已登录" : "已连接服务")
                .font(.system(size:13)).foregroundStyle(SparkStyle.muted)
                .padding(.bottom,26)

            ForEach(Destination.allCases,id:\.self) { target in
                let selected = page == target
                Button { page = target } label: {
                    HStack(spacing:13) {
                        Image(systemName:target.symbol).font(.system(size:18,weight:.medium))
                            .symbolVariant(selected ? .fill : .none).frame(width:22)
                        Text(target.rawValue).font(.system(size:16,weight:selected ? .semibold : .medium))
                        Spacer(minLength:0)
                        if target == .devices && directory.pending {
                            Circle().fill(.orange).frame(width:7,height:7).accessibilityLabel("有连接申请")
                        }
                        if target == .home && host.active {
                            Circle().fill(SparkStyle.green).frame(width:7,height:7).accessibilityLabel("共享中")
                        }
                    }
                    .padding(.horizontal,15).frame(height:45)
                    .contentShape(Rectangle())
                }
                .buttonStyle(NavigationStyle(selected:selected))
                .disabled(directory.busy || (host.active && target == .settings))
                .accessibilityAddTraits(selected ? .isSelected : [])
            }
            Spacer(minLength:16)
            SparkBrand(tint:SparkStyle.blue)
        }
        .padding(.horizontal,14).padding(.top,56).padding(.bottom,24)
        .frame(width:206)
        .background(Color(red:0.938,green:0.955,blue:0.977))
    }
}

private struct NavigationStyle: ButtonStyle {
    let selected: Bool
    @Environment(\.isEnabled) var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .foregroundStyle(selected ? SparkStyle.blue : SparkStyle.muted)
            .background(selected || configuration.isPressed ? SparkStyle.blue.opacity(0.08) : .clear,
                        in:RoundedRectangle(cornerRadius:9))
            .opacity(enabled ? 1 : 0.52)
    }
}

struct FeatureSection<Content: View>: View {
    let compact: Bool
    @ViewBuilder var content: () -> Content
    var body: some View {
        VStack(alignment:.leading,spacing:compact ? 15 : 20) {
            content()
        }
        .frame(maxWidth:.infinity,alignment:.leading)
    }
}

struct PanelTitle: View {
    let icon: String
    let title: String
    let detail: String
    var live = false
    var body: some View {
        HStack(spacing:13) {
            Image(systemName:icon).font(.system(size:21,weight:.medium))
                .foregroundStyle(live ? SparkStyle.green : SparkStyle.blue)
                .frame(width:48,height:48)
                .background(live ? SparkStyle.green.opacity(0.1) : SparkStyle.rail,in:RoundedRectangle(cornerRadius:14))
            VStack(alignment:.leading,spacing:5) {
                Text(title).font(.system(size:18,weight:.semibold))
                Text(detail).font(.system(size:13)).foregroundStyle(live ? SparkStyle.green : SparkStyle.muted)
                    .fixedSize(horizontal:false,vertical:true)
            }
        }
    }
}

private struct PreferencesPane: View {
    @EnvironmentObject private var account: AccessModel
    let compact: Bool
    var body: some View {
        ScrollView {
            VStack(spacing:16) {
                FeatureSection(compact:compact) {
                    PanelTitle(icon:"person.badge.shield.checkmark",title:"登录与服务",
                               detail:account.state.authenticated ? "钉钉已登录" : account.state.retrying ? "正在重试" : "已连接服务")
                    if account.state.retrying {
                        Label(account.state.authenticated ? "续期暂未成功，正在重试" : "连接服务中断，正在重试",
                              systemImage:"wifi.exclamationmark").font(.callout).foregroundStyle(.orange)
                    }
                    if account.state.authenticated && account.state.expiresAt > 0 {
                        let date = Date(timeIntervalSince1970:TimeInterval(account.state.expiresAt))
                        Label("登录有效至 " + date.formatted(.dateTime.month().day().hour().minute()),
                              systemImage:"clock").font(.callout).foregroundStyle(SparkStyle.muted)
                    }
                    if account.state.authenticated || !account.fixed {
                        Button(account.state.authenticated ? "退出登录" : "切换服务器") { account.signOut() }
                            .buttonStyle(.bordered).disabled(account.busy)
                    }
                }
                Divider().padding(.vertical,8)
                FeatureSection(compact:compact) {
                    PanelTitle(icon:"arrow.down.circle",title:"客户端更新",detail:"版本 " + (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "—"))
                    UpdateControl(suggested:account.server,fixed:account.fixed)
                }
            }.padding(compact ? 14 : 30).frame(maxWidth:730).frame(maxWidth:.infinity)
        }
    }
}
