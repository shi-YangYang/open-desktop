import AppKit
import ApplicationServices
import SwiftUI

@MainActor
final class Host: ObservableObject {
    @Published private(set) var status = "尚未共享"
    @Published private(set) var invite = ""
    var inviteSeconds: Int { link?.inviteSeconds ?? 0 }
    @Published private(set) var active = false
    @Published private(set) var viewing = false
    @Published private(set) var readOnly = false
    @Published private(set) var binding = ""
    @Published private(set) var remoteName = ""
    let clipboard = ClipboardBridge()
    let files = FileBridge()
    private let desktop = MacDesktop()
    private var link: Transport?
    private var worker: Task<Void,Never>?
    private var capture: Task<Void,Never>?
    private var instance = UUID()
    private var frames: [UUID:FrameContext] = [:]
    private var receipts: [UUID:Receipt] = [:]
    private var order: [UUID] = []
    private var picture = PictureSettings()
    @Published private(set) var allowSound = false
    @Published private(set) var sharingSound = false
    private var soundTask: Task<Void,Never>?
    private var audio: SystemSound?
    private var choices: [WindowTarget] = []

    func start(server:String = "", key:String = "", options:LocalShare = LocalShare(), bindName:String = "", device:DeviceRow? = nil, automatic:Bool = false) {
        guard !active else { return }
        guard DeviceDirectory.localDesktop else {
            status = "请先在本机解锁当前用户的桌面。"
            return
        }
        guard CGPreflightScreenCaptureAccess() || (!automatic && CGRequestScreenCaptureAccess()) else {
            status = "请在系统设置中允许屏幕录制后重新打开应用。"
            return
        }
        let permissions = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true]
        guard device?.rights.control == false || (automatic ? AXIsProcessTrusted() : AXIsProcessTrustedWithOptions(permissions as CFDictionary)) else {
            status = "请在系统设置 › 隐私与安全性 › 辅助功能中授权。"
            return
        }
        picture = PictureSettings()
        allowSound = options.sound && !automatic
        remoteName = device?.viewer ?? ""
        binding = ""
        active = true
        status = "正在连接中转服务器…"
        worker = Task {
            do {
                let socket: Transport
                if let device {
                    socket = try await Transport.answer(device,automatic:automatic)
                } else {
                    socket = try await Transport.host(server,key:key)
                }
                var pendingBinding = !bindName.isEmpty || (device?.rights.unattended == true && (!automatic || device?.verified == true))
                guard !Task.isCancelled else { socket.close(); return }
                guard DeviceDirectory.localDesktop else {
                    socket.close();stop("桌面已锁定，已停止共享。");return
                }
                link = socket
                readOnly = !socket.allows("control")
                allowSound = allowSound && socket.allows("sound")
                clipboard.configure(socket,host:true,allowed:options.clipboard && !automatic)
                files.configure(socket,allowed:options.files && !automatic)
                invite = socket.invite
                status = device == nil ? "等待配对" : "正在接入已绑定设备…"
                while !Task.isCancelled, let event = await socket.next() {
                    try Task.checkCancellation()
                    switch event.kind {
                    case "connected":
                        if pendingBinding {
                            pendingBinding = false
                            Task { await finishBinding(socket, name: bindName) }
                        }
                        choices = []
                        invite = ""
                        reset()
                        status = "已配对，等待选择桌面"
                        desktop.prepareDisplays()
                    case "offline":
                        clipboard.reset();files.reset()
                        stopSound()
                        allowSound = false
                        choices = []
                        reset()
                        status = event.body
                    case "ended": stop(event.body); return
                    case "suspend":
                        reset()
                        status = "主控端已暂停画面"
                    case "aux":
                        if let msg = try? event.decode(ClipMessage.self) {
                            if msg.type == "file" { await files.receive(event.body); continue }
                            if clipboard.handle(msg) {continue}
                        }
                        if let message=try? event.decode(SoundRequest.self),message.type=="sound" {
                            handleSound(message.enabled,socket)
                        } else if let wanted = try? event.decode(PictureSettings.self), wanted.valid {
                            picture = wanted
                            try await socket.send("aux",#"{"type":"tuned"}"#)
                        }
                    case "list":
                        if event.body == "spark-desktop/2" {
                            try await socket.send("aux",json:DesktopHello(sound:allowSound,readOnly:readOnly,clipboard:clipboard.available))
                            if files.pipe != nil {try await socket.send("aux",#"{"type":"share","files":true}"#)}
                        }
                        do {
                            choices = try await desktop.windows()
                            // Bound UTF-8 bytes, not just title character counts.
                            while try JSONEncoder().encode(choices).count > 60_000 {
                                choices.removeLast(max(1,choices.count/4))
                            }
                            try await socket.send("targets",json:choices)
                        } catch {
                            guard !Task.isCancelled else { return }
                            choices = []
                            reset()
                            status = "画面已暂停，等待对方重新选择"
                            try? await socket.send("problem", error.localizedDescription)
                        }
                    case "select":
                        guard event.body == "$main-display" || choices.contains(where:{$0.id == event.body}) else {
                            reset()
                            status = "画面已暂停，等待对方重新选择"
                            try? await socket.send("problem","请选择当前列表中的显示器或窗口。")
                            continue
                        }
                        select(event.body, socket)
                    case "action":
                        guard !readOnly, let action = try? event.decode(DesktopAction.self) else { continue }
                        let receipt = await perform(action)
                        try? await socket.send("receipt",json:receipt)
                    default: break
                    }
                }
                if !Task.isCancelled { stop("连接已结束") }
            } catch {
                if !Task.isCancelled { stop(error.localizedDescription) }
            }
        }
    }

    private func finishBinding(_ socket: Transport, name: String) async {
        guard link === socket else { return }
        if !name.isEmpty {
            binding = "等待对方确认绑定…"
            do { try await socket.bind(name) }
            catch {
                if link === socket { binding = "本次未绑定：" + error.localizedDescription }
                return
            }
        }
        guard link === socket, DeviceDirectory.localDesktop, socket.allows("unattended") else { return }
        do {
            try await socket.allowReconnect()
            if link === socket { binding = "" }
        } catch {
            if link === socket { binding = "心跳续期未开启。" }
        }
    }

    private func handleSound(_ on:Bool,_ socket:Transport) {
        guard on && allowSound else {
            stopSound()
            Task {try? await socket.send("aux",json:SoundRequest(enabled:false))}
            return
        }
        guard soundTask == nil else {return}
        let source = SystemSound(socket)
        audio = source
        soundTask = Task {
            do {
                try await source.start()
                guard !Task.isCancelled, audio === source else {source.stop();return}
                sharingSound = true
                try await socket.send("aux",json:SoundRequest(enabled:true))
            } catch {
                guard !Task.isCancelled, audio === source else {return}
                stopSound()
                try? await socket.send("aux",json:SoundRequest(enabled:false,error:"无法获取 Mac 系统声音"))
            }
        }
    }
    private func stopSound() {
        soundTask?.cancel();soundTask=nil
        audio?.stop();audio=nil;sharingSound=false
    }
    func revokeSound() {
        stopSound()
        allowSound=false
        if let link { Task { try? await link.send("aux",json:SoundRequest(enabled:false,revoked:true)) } }
    }
    func stop(_ message:String = "已停止共享") {
        stopSound();allowSound=false
        clipboard.reset();files.reset()
        worker?.cancel()
        worker = nil
        reset()
        link?.close()
        link = nil
        invite = ""
        choices = []
        active = false
        remoteName = ""; binding = ""; readOnly = false
        status = message
    }

    private func reset() {
        instance = UUID()
        capture?.cancel()
        capture = nil
        desktop.stopReading()
        desktop.releaseDrag()
        frames.removeAll()
        receipts.removeAll()
        order.removeAll()
        viewing = false
    }

    private func perform(_ action:DesktopAction) async -> Receipt {
        if let old = receipts[action.id] { return old }
        let age = ProcessInfo.processInfo.systemUptime
        guard action.instance == instance, let frame = frames[action.frame],
              age - frame.captured < 5, viewing, !readOnly, desktop.inputEnabled, DeviceDirectory.localDesktop,
              link?.budget.bitrate ?? 0 > 0 else {
            return Receipt(id:action.id,reason:"画面已过期，请在最新画面上操作。")
        }
        var result = Receipt(id:action.id)
        do {
            try Task.checkCancellation()
            try await desktop.perform(action.gesture,on:frame)
        } catch { result.reason = error.localizedDescription }
        if action.instance == instance {
            receipts[action.id] = result
            order.append(action.id)
            if order.count > 512 { receipts.removeValue(forKey:order.removeFirst()) }
        }
        return result
    }

    private func select(_ target:String, _ socket:Transport) {
        reset()
        status = "正在准备画面…"
        let epoch = instance
        capture = Task {
            do {
                if !readOnly && !target.hasPrefix("$") { try await desktop.reveal(window:target) }
                try Task.checkCancellation()
                viewing = true
                let preset = picture
                try await PeerCapture.$picture.withValue(preset) {
                    try await PeerCapture.$quality.withValue(preset.quality) {
                        try await publish(target,epoch:epoch,socket:socket)
                    }
                }
            } catch {
                guard instance == epoch, !Task.isCancelled else { return }
                status = error.localizedDescription
                reset()
                try? await socket.send("problem",error.localizedDescription)
            }
        }
    }

    private func publish(_ target:String,epoch:UUID,socket:Transport) async throws {
        var cursor = 0.0
        let forceJPEG = PeerCapture.picture.codec == "jpeg"
        let jpegFPS = PeerCapture.picture.fps == 0 ? 30 : min(30, PeerCapture.picture.fps)
        let jpegPeriod = Duration.nanoseconds(1_000_000_000 / jpegFPS)
        var retryVideo = ContinuousClock.now
        var lastPicture = ContinuousClock.now
        var nextSweep = lastPicture + .seconds(1)
        var lastMode: Bool?
        var lastJPEG: Data?
        while !Task.isCancelled, epoch == instance {
            guard readOnly || desktop.inputEnabled, CGPreflightScreenCaptureAccess() else {
                stop("屏幕录制或辅助功能权限已撤销。")
                return
            }
            let budget = socket.budget
            guard budget.bitrate > 0 else { return }
            if budget.wantsFrame == 0 {
                // A full wait already consumed this tick. Only throttle
                // immediate returns (e.g. suspended or closed sessions).
                let retry = ContinuousClock.now + .milliseconds(8)
                if !(await socket.waitForFrame()), ContinuousClock.now < retry {
                    try await Task.sleep(until: retry, clock: .continuous)
                }
                continue
            }
            let direct = budget.direct != 0
            let started = ContinuousClock.now
            // A transient VideoToolbox failure must not leave this session
            // on still images forever. Explicit JPEG stays in that mode.
            var jpeg = forceJPEG || started < retryVideo
            var samples: [(DesktopFrame,FrameContext)] = []
            if !jpeg {
                do {
                    samples = try await PeerCapture.$mediaTrack.withValue(direct) {
                        try await PeerCapture.$relayBitrate.withValue(direct ? nil : PeerCapture.picture.bitrate(Int(budget.bitrate))) {
                            try await PeerCapture.$compactVideo.withValue(!direct) {
                                try await PeerCapture.$refreshVideo.withValue(budget.keyframe != 0) {
                                    try await desktop.readingFrames(window:target,after:cursor,video:true)
                                }
                            }
                        }
                    }
                } catch {
                    try Task.checkCancellation()
                    desktop.stopReading()
                    retryVideo = .now + .seconds(15)
                    jpeg = true
                }
            }
            if jpeg {
                // Never substitute a whole desktop for a closed or protected window.
                let (bytes,context) = try await (target == "$main-display" ? desktop.capture() : desktop.capture(window:target))
                if lastJPEG == bytes, budget.keyframe == 0, ContinuousClock.now - lastPicture < .seconds(2) {
                    try await Task.sleep(for:.milliseconds(200))
                    continue
                }
                lastJPEG = bytes
                samples = [(DesktopFrame(id:UUID(),jpeg:bytes,target:target,sampledAt:context.captured),context)]
            }
            try Task.checkCancellation()
            guard epoch == instance else { return }
            if samples.isEmpty {
                if ContinuousClock.now - lastPicture > .seconds(4) {
                    desktop.stopReading()
                    retryVideo = .now + .seconds(15)
                    lastMode = nil
                }
                try await Task.sleep(for:.milliseconds(8))
                continue
            }
            for (frame,context) in samples {
                guard let stamp = frame.sampledAt, stamp > cursor else { continue }
                try Task.checkCancellation()
                let info = FrameInfo(id:frame.id,instance:epoch,source:target,codec:frame.avcPayload == nil ? "jpeg" : "avc",
                                     sampledAt:stamp,avcParameterSets:frame.avcParameterSets)
                // perform() still checks the exact capture age for every input.
                if ContinuousClock.now >= nextSweep {
                    let cutoff = ProcessInfo.processInfo.systemUptime - 5
                    frames = frames.filter { $0.value.captured >= cutoff }
                    nextSweep = .now + .seconds(1)
                }
                frames[frame.id] = context
                try await socket.send("frame",json:info,data:frame.avcPayload ?? frame.jpeg)
                cursor = stamp
                lastPicture = .now
                if (lastMode != direct || jpeg != status.hasSuffix("JPEG")), epoch == instance {
                    status = "正在共享 · " + (direct ? "直连" : "中转") + (jpeg ? " · JPEG" : " · H.264")
                    lastMode = direct
                }
                if socket.budget.wantsFrame == 0 { break }
            }
            if jpeg {
                try await Task.sleep(until: started + jpegPeriod, clock: .continuous)
            } else {
                lastJPEG = nil
            }
        }
    }
}
