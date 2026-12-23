import AppKit
import ApplicationServices
import IOKit.pwr_mgt

// The Go caller is a background goroutine. Copy its arguments before returning
// and reply once, without ever asking the AppKit thread to wait on the network.
@_cdecl("SparkMacDispatch")
public func dispatchMacRequest(_ token: UInt, _ op: UnsafePointer<CChar>, _ value: UnsafePointer<CChar>) {
    let name = String(cString: op), body = String(cString: value)
    Task { @MainActor in
        do {
            let response = try await MacDriver.shared.execute(name, body)
            response.withCString { SparkMacReply(token, UnsafeMutablePointer(mutating:$0), nil) }
        } catch {
            error.localizedDescription.withCString { SparkMacReply(token, nil, UnsafeMutablePointer(mutating:$0)) }
        }
    }
}

@MainActor
private final class MacDriver {
    static let shared = MacDriver()
    private let desktop = MacDesktop()
    private let bar = HostBar()
    private var frames = [UUID:FrameContext]()
    private var readOnly = true
    private var sound: SystemSound?
    private var revision = 0
    private var wakeID: IOPMAssertionID = 0

    // A one-shot remote display request is not a system login. Never
    // synthesize a keystroke or keep the display awake in the background.
    private func wakeRemoteDisplay() {
        guard CGDisplayIsAsleep(CGMainDisplayID()) != 0 else { return }
        _ = IOPMAssertionDeclareUserActivity("Open Desktop" as CFString, kIOPMUserActiveRemote, &wakeID)
    }

    private struct Input: Decodable { let frame:UUID; let gesture:Gesture }
    private struct Selection: Decodable { let target:String; let settings:PictureSettings; let token:UInt }

    private enum DesktopState: String { case ready, locked, unavailable }

    private func desktopState() -> DesktopState {
        guard let state = CGSessionCopyCurrentDictionary() as? [String:Any],
              state[kCGSessionOnConsoleKey] as? Bool == true,
              state[kCGSessionLoginDoneKey] as? Bool == true,
              state[kCGSessionUserIDKey] as? uid_t == geteuid()
        else { return .unavailable }
        if state["CGSSessionScreenIsLocked"] as? Bool == true { return .locked }
        // An ordinary foreground process (for example the Android emulator)
        // may have no bundle identifier. That alone does not mean a locked Mac.
        guard let app = NSWorkspace.shared.frontmostApplication else { return .unavailable }
        if app.bundleIdentifier == "com.apple.loginwindow" ||
           app.bundleIdentifier == "com.apple.ScreenSaver.Engine" { return .locked }
        return .ready
    }

    private func requireDesktop() throws {
        guard desktopState() == .ready else { throw LinkError("请先在本机解锁当前用户的桌面。") }
    }

    private func permissions(input:Bool, prompt:Bool) throws {
        try requireDesktop()
        // Remember only that we asked, never the grant. A denied or stale
        // permission must not open a new system sheet on every retry.
        func askOnce(_ key: String, _ request: () -> Void) {
            guard prompt, !UserDefaults.standard.bool(forKey:key) else { return }
            UserDefaults.standard.set(true, forKey:key)
            request()
        }
        if !CGPreflightScreenCaptureAccess() {
            askOnce("didRequestScreenCapture") { _ = CGRequestScreenCaptureAccess() }
            guard CGPreflightScreenCaptureAccess() else {
                throw LinkError("请在「录屏与系统录音」中允许 Open Desktop。已开启时，请移除旧项，重新添加当前应用并重启应用。")
            }
        }
        if input && !desktop.inputEnabled {
            askOnce("didRequestAccessibility") {
                let options = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String:true]
                _ = AXIsProcessTrustedWithOptions(options as CFDictionary)
            }
            guard desktop.inputEnabled else {
                throw LinkError("请在「辅助功能」中允许 Open Desktop。已开启时，请移除旧项并重新添加当前应用。")
            }
        }
    }

    func execute(_ op:String, _ body:String) async throws -> String {
        switch op {
        case "replaceApp":
            // Authorize only replacing this running application, never a shell command.
            let authorization = try await NSWorkspace.shared.requestAuthorization(to: .replaceFile)
            let manager = FileManager(authorization: authorization)
            _ = try manager.replaceItemAt(Bundle.main.bundleURL, withItemAt: URL(fileURLWithPath: body),
                                          options: .usingNewMetadataOnly)
        case "unlocked": return desktopState().rawValue
        case "permissions": try permissions(input:true, prompt:true)
        case "begin":
            try permissions(input:body == "true", prompt:false)
            readOnly = body != "true"
            desktop.prepareDisplays()
        case "close", "end", "reset":
            revision &+= 1
            frames.removeAll()
            desktop.stopReading()
            desktop.releaseDrag()
            if op != "reset" {
                sound?.stop()
                sound = nil
                readOnly = true
            }
            if op == "close" { bar.detach() }
        case "windows":
            try permissions(input:false, prompt:false)
            let windows = try await desktop.windows()
            return String(decoding:try JSONEncoder().encode(windows), as:UTF8.self)
        case "reveal":
            guard !readOnly else { throw LinkError("当前仅允许查看画面。") }
            try permissions(input:true, prompt:false)
            try await desktop.reveal(window:body)
        case "input":
            let action = try JSONDecoder().decode(Input.self, from:Data(body.utf8))
            guard !readOnly, let frame = frames[action.frame],
                  ProcessInfo.processInfo.systemUptime - frame.captured < 5 else {
                throw LinkError("画面已过期，请在新画面上操作。")
            }
            try permissions(input:true, prompt:false)
            try await desktop.perform(action.gesture, on:frame)
        case "clipSequence": return String(NSPasteboard.general.changeCount)
        case "clipRead":
            try requireDesktop()
            guard let text = NSPasteboard.general.string(forType:.string), text.utf8.count <= 16_384,
                  !text.utf8.contains(0) else { throw LinkError("无可用文本。") }
            return text
        case "clipWrite":
            try requireDesktop()
            let clipboard = NSPasteboard.general
            clipboard.clearContents()
            guard clipboard.setString(body, forType:.string) else { throw LinkError("无法写入剪贴板。") }
        case "soundStart":
            try permissions(input:false, prompt:false)
            guard let id = UInt64(body) else { throw LinkError("声音通道不可用。") }
            sound?.stop()
            let next = SystemSound(id)
            sound = next
            try await next.start()
            if sound !== next { next.stop() }
        case "soundStop":
            if sound?.id == UInt64(body) { sound?.stop(); sound = nil }
        case "bar":
            try bar.update(body)
        case "stream":
            let request = try JSONDecoder().decode(Selection.self, from:Data(body.utf8))
            guard request.settings.valid else { throw LinkError("不支持所选画质。") }
            try await PeerCapture.$picture.withValue(request.settings) {
                try await PeerCapture.$quality.withValue(request.settings.quality) {
                    try await publish(request.target, token:request.token, epoch:revision)
                }
            }
        default: throw LinkError("未知的桌面操作。")
        }
        return ""
    }

    private nonisolated static func send(_ frame:DesktopFrame, token:UInt) async throws -> Bool {
        let payload = frame.avcPayload ?? frame.jpeg
        let codec = frame.avcPayload == nil ? "jpeg" : "avc"
        let headers = try frame.avcParameterSets.map { String(decoding:try JSONEncoder().encode($0), as:UTF8.self) }
        return payload.withUnsafeBytes { bytes in
            frame.id.uuidString.withCString { id in
                codec.withCString { name in
                    func forward(_ parameters:UnsafePointer<CChar>?) -> Bool {
                        SparkMacFrame(token, UnsafeMutablePointer(mutating:id), UnsafeMutablePointer(mutating:name),
                            UnsafeMutablePointer(mutating:parameters), UnsafeMutableRawPointer(mutating:bytes.baseAddress),
                            Int32(bytes.count)) != 0
                    }
                    if let headers {return headers.withCString(forward)}
                    return forward(nil)
                }
            }
        }
    }

    private func publish(_ target:String,token:UInt, epoch:Int) async throws {
        var cursor = 0.0
        let forceJPEG = PeerCapture.picture.codec == "jpeg"
        let jpegFPS = PeerCapture.picture.fps == 0 ? 30 : min(30, PeerCapture.picture.fps)
        let jpegPeriod = Duration.nanoseconds(1_000_000_000 / jpegFPS)
        var retryVideo = ContinuousClock.now
        var lastPicture = ContinuousClock.now
        var nextSweep = lastPicture + .seconds(1)
        var lastJPEG: Data?
        var wakePending = true
        while !Task.isCancelled, epoch == revision {
            try permissions(input:!readOnly, prompt:false)
            if wakePending {
                wakeRemoteDisplay()
                wakePending = false
            }
            let budget = SparkMacBudget(token)
            guard budget.bitrate > 0 else { return }
            if budget.wantsFrame == 0 {
                // A full wait already consumed this tick. Only throttle
                // immediate returns (e.g. suspended or closed sessions).
                let retry = ContinuousClock.now + .milliseconds(8)
                let ready = await Task.detached { SparkMacWait(token) != 0 }.value
                if !ready, ContinuousClock.now < retry {
                    try await Task.sleep(until: retry, clock: .continuous)
                }
                continue
            }
            let started = ContinuousClock.now
            // A transient VideoToolbox failure must not leave this session
            // on still images forever. Explicit JPEG stays in that mode.
            var jpeg = forceJPEG || started < retryVideo
            var samples: [(DesktopFrame,FrameContext)] = []
            if !jpeg {
                do {
                    let rate = PeerCapture.picture.bitrate(Int(budget.bitrate))
                    samples = try await PeerCapture.$relayBitrate.withValue(rate) {
                        try await PeerCapture.$refreshVideo.withValue(budget.keyframe != 0) {
                            try await desktop.readingFrames(window:target,after:cursor,video:true)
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
            guard epoch == revision else { return }
            if samples.isEmpty {
                if ContinuousClock.now - lastPicture > .seconds(4) {
                    desktop.stopReading()
                    retryVideo = .now + .seconds(15)
                }
                try await Task.sleep(for:.milliseconds(8))
                continue
            }
            for (frame,context) in samples {
                guard let stamp = frame.sampledAt, stamp > cursor else { continue }
                try Task.checkCancellation()
                // perform() still checks the exact capture age for every input.
                if ContinuousClock.now >= nextSweep {
                    let cutoff = ProcessInfo.processInfo.systemUptime - 5
                    frames = frames.filter { $0.value.captured >= cutoff }
                    nextSweep = .now + .seconds(1)
                }
                frames[frame.id] = context
                guard try await Self.send(frame, token:token) else { return }
                cursor = stamp
                lastPicture = .now
                if SparkMacBudget(token).wantsFrame == 0 { break }
            }
            if jpeg {
                try await Task.sleep(until: started + jpegPeriod, clock: .continuous)
            } else {
                lastJPEG = nil
            }
        }
    }
}
