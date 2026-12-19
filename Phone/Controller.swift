import SwiftUI
import ImageIO

@MainActor
final class Viewer: ObservableObject {
    static let main = WindowTarget(id:"$main-display",app:"主显示器",title:"")
    @Published private(set) var targets = [main]
    @Published private(set) var selected = main
    @Published private(set) var pictureIssue = ""
    @Published var settings = PictureSettings()
    @Published private(set) var statistics = ""
    #if os(macOS)
    @Published private(set) var trend = SessionTrend()
    let tabLabel = DesktopTabLabel()
    #endif
    @Published private(set) var supportsSound = false
    @Published private(set) var listening = false
    @Published private(set) var readOnly = false
    @Published private(set) var inputPaused = false
    @Published private(set) var binding = ""
    let clipboard = ClipboardBridge()
    let files = FileBridge()
    private let player = RemoteAudioPlayer()
    @Published private(set) var canTune = false
    private var resumeAfterList = false
    private var canSuspend = false
    @Published private(set) var visibleTab = true
    private var suspended = false

    // Window identifiers can be reused. Never switch to a different window
    // or to the whole desktop if a previous source is no longer listed.
    var canRetry: Bool {
        online && targets.contains { $0.id == selected.id && $0.app == selected.app && $0.title == selected.title }
    }
    @Published private(set) var image: CGImage?
    @Published private(set) var active = false
    @Published private(set) var online = false
    @Published private(set) var status = ""
    @Published var error = ""
    private var socket: Transport?
    private var task: Task<Void,Never>?
    private var sender: Task<Void,Never>?
    private var decoder = WindowVideoDecoder()
    private var current: FrameInfo?
    private var queue:[DesktopAction] = []
    private var selection = UUID()
    private var inputEpoch = UUID()

    func connect(_ text:String, onlyRelay:Bool, name:String = "", device:DeviceRow? = nil) {
        guard !active else { return }
        #if os(macOS)
        tabLabel.begin(device?.name ?? "")
        #endif
        active = true
        status = device == nil ? "正在配对…" : "正在等待电脑响应，最多 45 秒…"
        error = ""
        task = Task {
            do {
                let link:Transport
                if let device { link = try await Transport.request(device.id,onlyRelay:onlyRelay,code:text) }
                else { link = try await Transport.viewer(text,onlyRelay:onlyRelay) }
                var pendingName = name
                guard !Task.isCancelled else {link.close();return}
                socket = link
                readOnly = !link.allows("control")
                while !Task.isCancelled, let event = await link.next() {
                    try Task.checkCancellation()
                    switch event.kind {
                    case "connected":
                        if !pendingName.isEmpty {
                            let request = pendingName
                            pendingName = ""
                            binding = "等待对方确认绑定…"
                            Task {
                                do {
                                    try await link.bind(request)
                                    if socket === link { binding = "已绑定" }
                                } catch {
                                    if socket === link { binding = ""; self.error = "本次未绑定：" + error.localizedDescription }
                                }
                            }
                        }
                        canSuspend=false;suspended=false
                        online = true
                        error = ""
                        resumeAfterList = selected.id != Self.main.id
                        status = resumeAfterList ? "正在确认原画面…" : "正在获取画面…"
                        if !resumeAfterList { try? await link.send("select", selected.id) }
                        try? await link.send("list","spark-desktop/2")
                    case "stats":
                        if let stats = try? event.decode([String:Int].self), let rtt=stats["rtt"],let fps=stats["fps"],let kbps=stats["kbps"] {
                            #if os(macOS)
                            if visibleTab,online,!suspended,current != nil {
                                trend.add(rtt:rtt,fps:fps,kbps:kbps,
                                          elapsedSec:stats["elapsedSec"],receivedBytes:stats["receivedBytes"])
                            }
                            #else
                            statistics=(rtt<0 ? "—" : "\(rtt) ms")+" · \(fps) FPS · ↓ \(kbps) kbps"
                            #endif
                        }
                    case "aux":
                        if let msg = try? JSONSerialization.jsonObject(with:Data(event.body.utf8)) as? [String:Any] {
                            switch msg["type"] as? String {
                            case "share": files.configure(link,allowed:msg["files"] as? Bool == true)
                            case "file": await files.receive(event.body)
                            case "clipState","clipText":
                                if let clip = try? event.decode(ClipMessage.self) { _ = clipboard.handle(clip) }
                            case "hello":
                                clipboard.configure(link,host:false,allowed:msg["clipboard"] as? Bool == true)
                                canSuspend = msg["suspend"] as? Bool == true
                                if !visibleTab {activateTab(false)}
                                supportsSound = link.allows("sound") && msg["sound"] as? Bool == true
                                canTune = msg["tune"] as? Bool == true
                                if canTune && settings != PictureSettings() {try? await link.send("aux",json:settings)}
                            case "sound":
                                if msg["enabled"] as? Bool != true {player.stop();listening=false}
                                if msg["revoked"] as? Bool == true {supportsSound=false}
                                if let reason = msg["error"] as? String {error=reason}
                            case "audio":
                                if listening,let text = msg["data"] as? String,text.count<=900,let block=Data(base64Encoded:text) {player.play(block)}
                            case "tuned": select(selected)
                            default: break
                            }
                        }
                    case "offline":
                        clipboard.reset();files.reset()
                        player.stop();listening=false;supportsSound=false
                        statistics = ""
                        canTune = false
                        clearFrame()
                        online = false
                        resumeAfterList = false
                        pictureIssue = ""
                        targets = [Self.main]
                        status = event.body
                    case "ended": disconnect(event.body);return
                    case "targets":
                        updateTargets(try event.decode([WindowTarget].self))
                    case "receipt":
                        if let reason = try event.decode(Receipt.self).reason {error = reason}
                    case "problem": pausePicture(event.body)
                    case "frame","directFrame":
                        await display(event,from:link)
                    default: break
                    }
                }
                if !Task.isCancelled {disconnect("连接已结束")}
            } catch {
                if !Task.isCancelled {disconnect(error.localizedDescription)}
            }
        }
    }

    private func updateTargets(_ fresh:[WindowTarget]) {
        var ids: Set<String> = [Self.main.id]
        targets = [Self.main] + fresh.filter { !$0.id.isEmpty && ids.insert($0.id).inserted }
        #if os(macOS)
        // The window may have changed while the local picker was open.
        if online && !canRetry {
            pausePicture("原窗口已关闭或发生变化，请从“画面”重新选择。")
            return
        }
        #endif
        if resumeAfterList {
            if canRetry { select(selected) }
            else { pausePicture("原窗口已关闭或发生变化，请从“画面”重新选择。") }
        }
    }

    private func display(_ event:NetworkEvent,from link:Transport) async {
        let epoch = selection
        do {
            let info = try event.decode(FrameInfo.self)
            guard online, visibleTab, !suspended, pictureIssue.isEmpty, !resumeAfterList, info.source == selected.id else {
                try await link.send("seen",info.id.uuidString)
                return
            }
            let picture:CGImage?
            if info.codec == "avc" {
                let sample = DesktopFrame(id:info.id,jpeg:Data(),target:info.source,
                                          avcParameterSets:info.avcParameterSets,avcPayload:event.data,sampledAt:info.sampledAt)
                picture = try await decoder.decode(sample,render:true)
            } else {
                picture = await Task.detached(priority:.userInitiated) {
                    guard let image = CGImageSourceCreateWithData(event.data as CFData,nil) else {return nil as CGImage?}
                    return CGImageSourceCreateThumbnailAtIndex(image,0,[
                        kCGImageSourceCreateThumbnailFromImageAlways:true,
                        kCGImageSourceThumbnailMaxPixelSize:4096,
                        kCGImageSourceShouldCacheImmediately:true
                    ] as CFDictionary)
                }.value
            }
            guard let picture else {throw LinkError("无法解码当前画面。")}
            if epoch == selection, socket === link, !Task.isCancelled {
                image = picture
                current = info
                let route = event.kind == "directFrame" ? "直连" : "中转"
                let label = "\(route) · \(picture.width) × \(picture.height)"
                if status != label {status = label}
                try await link.send("shown",info.id.uuidString)
            } else {
                try await link.send("seen",info.id.uuidString)
            }
        } catch {
            guard socket === link, epoch == selection, !Task.isCancelled else {return}
            clearFrame()
            status = "正在恢复画面…"
            try? await link.send("refresh")
        }
    }

    private func pausePicture(_ reason: String) {
        clearFrame()
        resumeAfterList = false
        pictureIssue = reason.isEmpty ? "请选择可用的显示器或窗口。" : reason
        status = "画面已暂停"
    }
    func activateTab(_ visible:Bool) {
        visibleTab=visible
        if !visible { clipboard.stop(); clearFrame() }
        if !visible && listening {toggleSound()}
        guard online,canSuspend,let socket else {return}
        if visible && suspended {
            suspended=false;resumeAfterList=true
            Task {try? await socket.send("list")}
        } else if !visible && !suspended {
            suspended=true
            Task {try? await socket.send("suspend")}
        }
    }

    func toggleSound() {
        guard supportsSound,online,let socket else {return}
        if listening {player.stop()} else {
            do {try player.start()} catch {self.error="无法播放远程声音";return}
        }
        listening.toggle()
        let on=listening
        Task {try? await socket.send("aux",json:SoundRequest(enabled:on))}
    }
    func applyPictureSettings() {
        guard let socket, online, canTune, settings.valid else {return}
        Task {try? await socket.send("aux",json:settings)}
    }
    func refresh() {
        guard online,let socket else {return}
        Task {try? await socket.send("list")}
    }
    func select(_ target: WindowTarget) {
        guard online, !suspended, let socket, targets.contains(where: {
            $0.id == target.id && $0.app == target.app && $0.title == target.title
        }) else { return }
        clearFrame()
        resumeAfterList = false
        pictureIssue = ""
        selected = target
        status = "正在切换画面…"
        error = ""
        let epoch = selection
        Task {
            guard epoch == selection, self.socket === socket else { return }
            try? await socket.send("select",target.id)
        }
    }
    // Pausing input never suspends the decoder or changes the host grant.
    func toggleInputPause() {
        guard online, visibleTab, !readOnly, !suspended else {return}
        inputPaused.toggle()
        if inputPaused {cancelInput()}
    }

    private func cancelInput() {
        inputEpoch = UUID()
        sender?.cancel()
        sender = nil
        queue.removeAll()
    }

    func send(_ gesture:Gesture) {
        guard visibleTab, !suspended, !readOnly, !inputPaused,
              let frame = current, let link = socket, online else {return}
        let action = DesktopAction(id:UUID(),instance:frame.instance,frame:frame.id,gesture:gesture)
        if case .pointerMove = gesture, case .pointerMove = queue.last?.gesture { _ = queue.popLast() }
        guard queue.count < 24 else {error = "网络繁忙，请稍后操作。";return}
        queue.append(action)
        guard sender == nil else { return }
        let epoch = inputEpoch
        sender = Task {
            defer {if inputEpoch == epoch {sender = nil}}
            while !Task.isCancelled, epoch == inputEpoch, !queue.isEmpty {
                let next = queue.removeFirst()
                do {try await link.send("action",json:next)}
                catch {
                    if !Task.isCancelled {
                        queue.removeAll()
                        self.error = "未确认操作结果，请查看画面后再试。"
                    }
                    return
                }
            }
        }
    }

    private func clearFrame() {
        selection = UUID()
        #if os(macOS)
        trend = SessionTrend()
        #endif
        cancelInput()
        image = nil
        current = nil
        decoder = WindowVideoDecoder()
    }
    func disconnect(_ reason:String = "") {
        clearFrame()
        task?.cancel()
        task = nil
        clipboard.reset();files.reset()
        socket?.close()
        socket = nil
        player.stop();listening=false;supportsSound=false
        #if os(macOS)
        tabLabel.end()
        #endif
        active = false
        binding = ""; readOnly = false; inputPaused = false
        statistics = ""
        canTune = false
        online = false
        status = ""
        error = reason
        selected = Self.main
        resumeAfterList = false
        pictureIssue = ""
        targets = [Self.main]
    }
}

#if os(macOS)
enum DesktopPreset: String, CaseIterable {
    case automatic = "自动"
    case economy = "省流 · 1280 / 30"
    case balanced = "平衡 · 1920 / 60"
    case reading = "阅读 · 2560 / 24"

    func applying(to settings:PictureSettings) -> PictureSettings {
        var next=settings
        switch self {
        case .automatic: (next.quality,next.edge,next.fps) = (.auto,0,0)
        case .economy: (next.quality,next.edge,next.fps) = (.smooth,1280,30)
        case .balanced: (next.quality,next.edge,next.fps) = (.auto,1920,60)
        case .reading: (next.quality,next.edge,next.fps) = (.hd,2560,24)
        }
        return next
    }
}
#endif

struct Controller: View {
    @ObservedObject var model: Viewer
    let compact: Bool
    @EnvironmentObject private var account: AccessModel
    @State private var link = ""
    @State private var relayOnly = false
    @State private var binding = BindChoice()
    @State private var text = ""
    @State private var scanning = false
    @State private var mode = Mode.click
    #if os(macOS)
    @State private var viewport = LocalViewport()
    @State private var focusPicture = false
    @State private var findingSource = false
    #endif
    @Environment(\.scenePhase) private var scene

    private enum Mode: String, CaseIterable {
        case click = "点按", secondary = "右键", double = "双击", drag = "拖动", scroll = "滚动", move = "指针"
    }
    var body: some View {
        VStack(spacing:10) {
            if model.active {
                HStack {
                    Menu {
                        #if os(macOS)
                        if model.targets.count>1 {
                            Button("查找画面…",systemImage:"magnifyingglass"){findingSource=true}
                            Divider()
                        }
                        #endif
                        ForEach(model.targets) { target in
                            Button { model.select(target) } label: {
                                Label(target.title.isEmpty ? target.app : "\(target.app) · \(target.title)",
                                      systemImage:target.isDisplay ? "display" : "macwindow")
                            }
                        }
                        Divider()
                        Button("刷新列表") {model.refresh()}
                    } label: {Label("画面",systemImage:"display")}
                    .disabled(!model.online)
                    if model.canTune {pictureMenu}
                    ClipboardTools(bridge:model.clipboard)
                    if model.supportsSound {
                        Button {model.toggleSound()} label:{Image(systemName:model.listening ? "speaker.wave.2" : "speaker.slash")}
                            .accessibilityLabel(model.listening ? "停止收听" : "收听系统声音")
                    }
                    Spacer()
                    VStack(spacing:2) {
                        Text(model.status)
                        if !model.binding.isEmpty { Text(model.binding) }
                        #if os(macOS)
                        if !model.trend.samples.isEmpty {
                            DesktopTrendButton(trend:model.trend).equatable()
                        }
                        #else
                        if !model.statistics.isEmpty { Text(model.statistics) }
                        #endif
                    }.font(.caption.monospacedDigit()).foregroundStyle(.secondary).minimumScaleFactor(0.7)
                    Spacer()
                    Button("结束本次", role:.destructive) {text="";model.disconnect()}
                }
                FileTools(bridge:model.files)
                ZStack {
                    Color.black
                    if !model.pictureIssue.isEmpty {
                        VStack(spacing:12) {
                            Image(systemName:"display.trianglebadge.exclamationmark").font(.title2)
                            Text(model.pictureIssue).font(.callout).multilineTextAlignment(.center).lineLimit(4)
                            HStack {
                                if model.canRetry {
                                    Button("重试画面") { model.select(model.selected) }.buttonStyle(.borderedProminent)
                                }
                                Button("刷新列表") { model.refresh() }.buttonStyle(.bordered)
                            }
                        }.foregroundStyle(.white).tint(.blue).padding()
                    } else if let image = model.image { canvas(image) }
                    else { ProgressView().tint(.white) }
                }.frame(maxWidth:.infinity,maxHeight:.infinity).clipShape(RoundedRectangle(cornerRadius:10))
                #if os(macOS)
                HStack {
                    DesktopZoomTools(viewport:$viewport,browsing:model.readOnly || model.inputPaused)
                        .disabled(model.image == nil)
                    Spacer()
                    if model.readOnly {
                        Label("仅查看 · 已禁用键鼠", systemImage:"eye")
                    } else {
                        if model.inputPaused {
                            Label("键鼠已暂停", systemImage:"pause.circle").foregroundStyle(.secondary)
                        } else {
                            if focusPicture {
                                Picker("鼠标",selection:$mode) {
                                    ForEach(Mode.allCases,id:\.self) {Text($0.rawValue).tag($0)}
                                }.pickerStyle(.menu).labelsHidden().fixedSize()
                                hardwareKeyboard.disabled(model.image == nil)
                            }
                            Button(focusPicture ? "还原" : "专注",
                                   systemImage:focusPicture ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right") {
                                focusPicture.toggle()
                            }.help("收起快捷键和文字输入栏，保留鼠标模式和外接键盘开关")
                        }
                        Button(model.inputPaused ? "恢复键鼠" : "暂停键鼠",
                               systemImage:model.inputPaused ? "play" : "pause") {
                            text = ""
                            model.toggleInputPause()
                        }
                        .help("只暂停本标签的键鼠和文字输入，不中断画面")
                        .disabled(!model.online)
                    }
                }
                if !model.readOnly && !model.inputPaused && !focusPicture {inputBar.disabled(model.image == nil)}
                #else
                if model.readOnly { Label("仅查看 · 已禁用键鼠",systemImage:"eye") }
                else { inputBar.disabled(model.image == nil) }
                #endif
            } else {
                ScrollView {
                    FeatureCard(compact:compact) {
                        PanelTitle(icon:"rectangle.connected.to.line.below",title:"连接电脑",detail:"使用被控电脑生成的一次性配对链接。")
                        Divider()
                        VStack(alignment:.leading,spacing:10) {
                            Text("配对链接").font(.headline)
                            SecureField("spark-sharkode://…",text:$link).sparkInput()
                                .onSubmit { if !link.isEmpty {connect()} }
                        }
                        BindingFields(choice:$binding)
                        Toggle("仅使用中转",isOn:$relayOnly).toggleStyle(.switch)
                        Text(relayOnly ? "画面和操作通过中转服务传输。" : "优先尝试 P2P 直连，无法直连时自动使用中转。")
                            .foregroundStyle(SparkStyle.muted).font(.callout).fixedSize(horizontal:false,vertical:true)
                        Button(binding.enabled ? "连接并绑定" : "仅连接本次") { connect() }.disabled(link.isEmpty || !binding.valid).buttonStyle(SparkButtonStyle())
                        QuickDevices { row,code in
                            binding = BindChoice()
                            model.connect(code,onlyRelay:relayOnly,device:row)
                        }
                        #if os(iOS)
                        if Scanner.supported {
                            Button("扫描二维码",systemImage:"qrcode.viewfinder"){scanning=true}
                                .frame(maxWidth:.infinity)
                                .sheet(isPresented:$scanning) {
                                    Scanner { value in
                                        scanning = false
                                        if let value {link = value}
                                        else {model.error = "未能打开相机，请粘贴配对链接。"}
                                    }
                                }
                        }
                        #endif
                    }.padding(compact ? 14 : 30).frame(maxWidth:730).frame(maxWidth:.infinity)
                }
            }
            if !model.error.isEmpty {
                HStack {
                    Text(model.error).font(.callout).foregroundStyle(.orange)
                    Button("关闭") {model.error=""}
                }
            }
        }
        .padding(model.active ? 14 : 0)
        .onAppear {
            if !account.invitation.isEmpty {
                link = account.invitation
                account.invitation = ""
            }
        }
        .onDisappear { if model.active {model.disconnect()} }
        #if os(macOS)
        .sheet(isPresented:$findingSource) {
            DesktopSourcePicker(targets:model.targets,selected:model.selected) { target in
                guard model.active,model.online,model.visibleTab else{return}
                model.select(target)
            }
        }
        .onChange(of:model.targets) {_,_ in findingSource=false}
        .onChange(of:model.online) {_,online in if !online {findingSource=false;text=""}}
        .onChange(of:model.pictureIssue) {_,issue in if !issue.isEmpty {text=""}}
        .onChange(of:model.selected) {_,_ in viewport=LocalViewport();text=""}
        .onChange(of:model.active) {_,active in
            if !active {viewport=LocalViewport();focusPicture=false;findingSource=false;text=""}
        }
        .onChange(of:model.visibleTab) {_,visible in if !visible {focusPicture=false;findingSource=false;text=""} }
        #endif
        #if os(iOS)
        .onChange(of:scene) { _,phase in
            if phase == .background,model.active {text="";model.disconnect("已在后台结束本次远控。")}
        }
        #endif
    }

    private func connect() {
        guard binding.valid else {return}
        model.connect(link,onlyRelay:relayOnly,name:binding.value)
        binding = BindChoice()
        link = ""
    }

    private var pictureMenu: some View {
        Menu {
            #if os(macOS)
            Section("快捷应用 · 长边 / 帧率上限 · 保留编码") {
                ForEach(DesktopPreset.allCases,id:\.self){preset in
                    let next=preset.applying(to:model.settings)
                    Button {model.settings=next} label: {
                        if next==model.settings {Label(preset.rawValue,systemImage:"checkmark")}
                        else {Text(preset.rawValue)}
                    }
                }
            }
            Divider()
            #endif
            Picker("画质",selection:$model.settings.quality){
                ForEach(RemoteQuality.allCases,id:\.self) {q in Text(q.label).tag(q)}
            }
            Picker("帧率上限",selection:$model.settings.fps){
                ForEach(PictureSettings.rates,id:\.self){n in Text(n == 0 ? "自动帧率" : "\(n) FPS").tag(n)}
            }
            Picker("分辨率",selection:$model.settings.edge){
                ForEach(PictureSettings.edges,id:\.self){n in Text(n == 0 ? "自动分辨率" : "长边 \(n)").tag(n)}
            }
            Picker("编码",selection:$model.settings.codec) {
                Text("自动编码").tag("auto")
                Text("兼容 JPEG").tag("jpeg")
            }
        } label: { Image(systemName:"slider.horizontal.3").accessibilityLabel("画质") }
        .onChange(of:model.settings){_,_ in model.applyPictureSettings()}
    }

    private var hardwareKeyboard: some View {
        HardwareKeyboard(available:model.visibleTab && model.image != nil && scene == .active) {
            model.send(.manualKey($0))
        }
    }

    private var inputBar: some View {
        VStack(spacing:8) {
            Picker("鼠标",selection:$mode) {
                ForEach(Mode.allCases,id:\.self) {Text($0.rawValue).tag($0)}
            }.pickerStyle(.segmented).labelsHidden()
            ScrollView(.horizontal, showsIndicators:false) {
                HStack {
                    hardwareKeyboard
                    ForEach(["Esc","Tab","←","↑","↓","→","⌫","↩","space","⌘|c","⌘|v","⌘|z","⌘|a","⌘|x","⌘|s","⌘|f","⌘|⇧|z","Home","End","PageUp","PageDown","Del","Insert","⌥|Tab","⌃|⇧|Esc","inputSource","⌥|F4","Win|d"] + (1...24).map { "F\($0)" },id:\.self) {key in
                        Button(key == "space" ? "空格" : key.replacingOccurrences(of:"|",with:"+")) {
                            model.send(.manualKey(key))
                        }
                    }
                }.buttonStyle(.bordered)
            }.fixedSize(horizontal:false,vertical:true)
            HStack {
                TextField("在当前焦点输入文字",text:$text).textFieldStyle(.roundedBorder)
                    .onSubmit {sendText()}
                Button("输入") {sendText()}.disabled(text.isEmpty).buttonStyle(.borderedProminent)
            }
        }
    }

    private func sendText(){
        guard !text.isEmpty else {return}
        guard text.utf8.count <= 4096 else {model.error="请将文字分段输入。";return}
        model.send(.manualText(text))
        text = ""
    }

    private func finishDrag(_ x:CGFloat,_ y:CGFloat,_ endX:CGFloat,_ endY:CGFloat) {
        switch mode {
        case .click: model.send(.click(x,y))
        case .secondary: model.send(.secondaryClick(x,y))
        case .double: model.send(.padDouble(x,y))
        case .drag: model.send(.padDrag(x,y,endX,endY))
        case .scroll: model.send(.scrollPixels(x,y,Int((endY-y)*10_000)))
        case .move: break
        }
    }

    private func canvas(_ picture:CGImage)->some View {
        #if os(macOS)
        let browsing = model.inputPaused || model.readOnly
        return DesktopCanvas(picture:picture,viewport:$viewport,browsing:browsing,moving:mode == .move,
                      move:{model.send(.pointerMove($0.x,$0.y))},
                      finish:{finishDrag($0.x,$0.y,$1.x,$1.y)})
            .id(browsing).id(focusPicture)
        #else
        GeometryReader { proxy in
            let size = proxy.size
            let scale = min(size.width/CGFloat(picture.width),size.height/CGFloat(picture.height))
            let w = CGFloat(picture.width)*scale, h = CGFloat(picture.height)*scale
            Image(decorative:picture,scale:1).resizable()
                .frame(width:w,height:h).contentShape(Rectangle())
                .gesture(DragGesture(minimumDistance:0).onChanged { drag in
                    if mode == .move, w>0,h>0 {
                        model.send(.pointerMove(min(1,max(0,drag.location.x/w)),min(1,max(0,drag.location.y/h))))
                    }
                }.onEnded {drag in
                    guard w>0,h>0 else {return}
                    let x=min(1,max(0,drag.startLocation.x/w)), y=min(1,max(0,drag.startLocation.y/h))
                    let endX=min(1,max(0,drag.location.x/w)),endY=min(1,max(0,drag.location.y/h))
                    finishDrag(x,y,endX,endY)
                }).position(x:size.width/2,y:size.height/2)
        }
        #endif
    }
}
