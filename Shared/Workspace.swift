import SwiftUI

private enum Destination: String, CaseIterable {
    #if os(macOS)
    case share = "共享本机"
    #endif
    case control = "远程控制"
    case devices = "设备"
    case settings = "设置"

    var symbol: String {
        switch self {
        #if os(macOS)
        case .share: return "display"
        #endif
        case .control: return "cursorarrow.rays"
        case .devices: return "desktopcomputer"
        case .settings: return "gearshape"
        }
    }
}

struct ClientWorkspace: View {
    @EnvironmentObject private var account: AccessModel
    @StateObject private var tabs = ViewerTabs()
    @StateObject private var directory = DeviceDirectory()
    @State private var page: Destination
    @State private var enteredCode = ""
    #if os(macOS)
    @StateObject private var host = Host()
    #else
    @Environment(\.horizontalSizeClass) private var sizeClass
    #endif

    init(hasInvitation: Bool) {
        #if os(macOS)
        _page = State(initialValue:hasInvitation ? .control : .share)
        #else
        _page = State(initialValue:.control)
        #endif
    }

    private var compact: Bool {
        #if os(macOS)
        false
        #else
        sizeClass == .compact
        #endif
    }
    private var locked: Bool {
        #if os(macOS)
        host.active || tabs.busy
        #else
        tabs.busy
        #endif
    }

    var body: some View {
        HStack(spacing:0) {
            if !tabs.busy { sidebar }
            VStack(alignment:.leading,spacing:0) {
                if !tabs.busy && page != .devices {
                    Text(page.rawValue)
                        .font(.system(size:compact ? 21 : 24,weight:.bold))
                        .padding(.horizontal,compact ? 16 : 34).padding(.top,compact ? 20 : 28)
                }
                ZStack {
                    // Keep auto-check mounted, without displaying an update button
                    // outside Settings or interrupting a remote session.
                    PreferencesPane(compact:compact)
                        .opacity(page == .settings ? 1 : 0)
                        .accessibilityHidden(page != .settings)
                        .allowsHitTesting(page == .settings)
                        .disabled(page != .settings)
                    switch page {
                    #if os(macOS)
                    case .share: SharePanel(host:host)
                    #endif
                    case .control:
                        ViewerPager(tabs:tabs,compact:compact)
                            #if os(macOS)
                            .padding(.top,tabs.busy ? 40 : 0)
                            #endif
                    case .devices:
                        DevicesPane(compact:compact,locked:locked) { row,relay,code in
                            guard !locked, let viewer = tabs.items.first(where: { $0.id == tabs.selected })?.model else { return }
                            page = .control
                            viewer.connect(code,onlyRelay:relay,device:row)
                        } accept: { row, options in
                            #if os(macOS)
                            guard !locked else {return}
                            page = .share
                            host.start(options:options,device:row)
                            #endif
                        }
                    case .settings: EmptyView()
                    }
                }.frame(maxWidth:.infinity,maxHeight:.infinity)
            }
        }
        .environmentObject(directory)
        .alert("设备验证码",isPresented:Binding(
            get: {directory.prompt != nil}, set: {if !$0 {directory.prompt = nil}}
        ),presenting:directory.prompt) { item in
            if let submit = item.submit {
                SecureField("8 位设备验证码",text:$enteredCode)
                    #if os(iOS)
                    .keyboardType(.numberPad)
                    #endif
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
                #if os(macOS)
                guard !locked, !directory.busy, let row = directory.rows.first(where: { $0.canAnswer }) else {return}
                guard DeviceDirectory.localDesktop else {directory.reset();return}
                directory.prompt = nil
                page = .share
                host.start(device:row,automatic:true)
                #endif
            }
        }
        .foregroundStyle(SparkStyle.ink)
        .background(SparkStyle.canvas)
        .onDisappear {
            directory.reset()
            tabs.closeAll()
            #if os(macOS)
            host.stop()
            #endif
        }
        #if os(macOS)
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
        #endif
    }

    private func navigationLocked(_ target: Destination) -> Bool {
        #if os(macOS)
        if host.active && (target == .devices || target == .share) {return false}
        #endif
        return locked && page != target
    }

    private var sidebar: some View {
        VStack(spacing:8) {
            HStack {
                if compact { SparkMark() } else { SparkBrand() }
                if !compact { Spacer() }
            }
            .padding(.leading,compact ? 0 : 7)
            .padding(.bottom,compact ? 15 : 32)
            ForEach(Destination.allCases,id:\.self) { target in
                if target == .settings { Spacer(minLength:12) }
                let selected = page == target
                Button { page = target } label: {
                    let layout = compact ? AnyLayout(VStackLayout(spacing:5)) : AnyLayout(HStackLayout(spacing:13))
                    layout {
                        Image(systemName:target.symbol).font(.system(size:18,weight:.medium)).frame(width:22)
                        Text(compact && target == .control ? "控制" : target.rawValue)
                            .font(.system(size:compact ? 12 : 15,weight:selected ? .semibold : .medium))
                        if !compact { Spacer() }
                        if target == .devices && directory.pending {
                            Circle().fill(.orange).frame(width:7,height:7).accessibilityLabel("有连接申请")
                        }
                        #if os(macOS)
                        if target == .share && host.active {
                            Circle().fill(SparkStyle.green).frame(width:7,height:7).accessibilityLabel("共享中")
                        }
                        #endif
                    }
                    .padding(.horizontal,compact ? 0 : 15)
                    .frame(maxWidth:.infinity,minHeight:compact ? 60 : 46)
                    .contentShape(Rectangle())
                }
                .buttonStyle(NavigationStyle(selected:selected))
                .disabled(directory.busy || navigationLocked(target))
                .accessibilityAddTraits(selected ? .isSelected : [])
            }
            if !compact {
                Divider().padding(.vertical,10)
                HStack(spacing:10) {
                    Image(systemName:account.state.retrying ? "wifi.exclamationmark" :
                            account.state.authenticated ? "person.crop.circle.badge.checkmark" : "network")
                        .font(.system(size:18)).foregroundStyle(account.state.retrying ? .orange : SparkStyle.green)
                    VStack(alignment:.leading,spacing:4) {
                        Text(account.state.retrying ? "正在重试" : account.state.authenticated ? "钉钉已登录" : "已连接服务").font(.system(size:13,weight:.semibold))
                        Text(account.server.dropFirst(8)).font(.system(size:12)).foregroundStyle(SparkStyle.muted)
                            .lineLimit(1).truncationMode(.middle)
                    }
                    Spacer(minLength:0)
                }.padding(.horizontal,9)
            }
        }
        .padding(.horizontal,compact ? 6 : 15)
        .padding(.top,compact ? 16 : 24).padding(.bottom,compact ? 14 : 26)
        .frame(width:compact ? 64 : 218)
        .background(.white)
        .overlay(alignment:.trailing) { SparkStyle.line.frame(width:1) }
    }
}

private struct NavigationStyle: ButtonStyle {
    let selected: Bool
    @Environment(\.isEnabled) var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .foregroundStyle(selected ? SparkStyle.blue : SparkStyle.muted)
            .background(selected || configuration.isPressed ? SparkStyle.rail : .clear,in:RoundedRectangle(cornerRadius:12))
            .opacity(enabled ? 1 : 0.52)
    }
}

struct FeatureCard<Content: View>: View {
    let compact: Bool
    @ViewBuilder var content: () -> Content
    var body: some View {
        VStack(alignment:.leading,spacing:compact ? 15 : 20) {
            content()
        }
        .padding(compact ? 16 : 30)
        .frame(maxWidth:.infinity,alignment:.leading)
        .background(.white,in:RoundedRectangle(cornerRadius:20))
        .overlay(RoundedRectangle(cornerRadius:20).stroke(SparkStyle.line.opacity(0.7)).allowsHitTesting(false))
        .shadow(color:SparkStyle.ink.opacity(0.035),radius:16,y:6)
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
                FeatureCard(compact:compact) {
                    PanelTitle(icon:"person.badge.shield.checkmark",title:"登录与服务",
                               detail:account.state.authenticated ? "已通过钉钉验证" : "未要求企业登录")
                    if account.state.retrying {
                        Label(account.state.authenticated ? "续期暂未成功，正在重试" : "连接服务中断，正在重试",
                              systemImage:"wifi.exclamationmark").font(.callout).foregroundStyle(.orange)
                    }
                    if account.state.authenticated && account.state.expiresAt > 0 {
                        let date = Date(timeIntervalSince1970:TimeInterval(account.state.expiresAt))
                        Label("登录有效至 " + date.formatted(.dateTime.month().day().hour().minute()),
                              systemImage:"clock").font(.callout).foregroundStyle(SparkStyle.muted)
                    }
                    Text(account.server).font(.callout.monospaced()).foregroundStyle(SparkStyle.muted)
                        .textSelection(.enabled)
                    if account.state.authenticated || !account.fixed {
                        Button(account.state.authenticated ? "退出登录" : "切换服务器") { account.signOut() }
                            .buttonStyle(.bordered).disabled(account.busy)
                    }
                }
                FeatureCard(compact:compact) {
                    PanelTitle(icon:"arrow.down.circle",title:"客户端更新",detail:"spark-sharkode")
                    UpdateControl(suggested:account.server,fixed:account.fixed)
                }
            }.padding(compact ? 14 : 30).frame(maxWidth:730).frame(maxWidth:.infinity)
        }
    }
}
