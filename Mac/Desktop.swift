import AppKit
import ScreenCaptureKit
import CoreImage
import VideoToolbox
import ApplicationServices

struct FrameContext {
    let display: CGDirectDisplayID
    let bounds: CGRect
    let pid: pid_t
    let window: CGWindowID?
    let target: String
    let captured: Double
    var pinned: String?
    var windowTitle: String?
}

@MainActor
protocol DesktopIO: AnyObject {
    var inputEnabled: Bool { get }
    func capture() async throws -> (Data, FrameContext)
    func windows() async throws -> [WindowTarget]
    func reveal(window: String) async throws
    func capture(window: String) async throws -> (Data, FrameContext)
    func readingFrames(window: String, after: Double, video: Bool) async throws -> [(DesktopFrame, FrameContext)]
    func stopReading()
    func perform(_ gesture: Gesture, on frame: FrameContext) async throws
}

extension DesktopIO {
    func stopReading() {}
    func readingFrames(window: String, after: Double, video: Bool) async throws -> [(DesktopFrame, FrameContext)] {
        let (jpeg, context) = try await capture(window: window)
        return [(DesktopFrame(id: UUID(), jpeg: jpeg, target: context.target, sampledAt: context.captured), context)]
    }
    func reveal(window: String) async throws { throw LinkError("设备无法切换桌面空间。") }
}

@MainActor
final class MacDesktop: DesktopIO {
    var inputEnabled: Bool { AXIsProcessTrusted() }
    private var dragTimeout:Task<Void,Never>?
    func releaseDrag() {
        guard let timeout=dragTimeout else{return}
        timeout.cancel()
        dragTimeout=nil
        if let point=CGEvent(source:nil)?.location {
            CGEvent(mouseEventSource:nil,mouseType:.leftMouseUp,mouseCursorPosition:point,mouseButton:.left)?.post(tap:.cghidEventTap)
        }
    }
    private func renewDrag() {
        dragTimeout?.cancel()
        dragTimeout=Task { [weak self] in
            do {try await Task.sleep(for:.seconds(3))} catch {return}
            self?.releaseDrag()
        }
    }

    private func displayFilter(_ display: SCDisplay, _ content: SCShareableContent) -> SCContentFilter {
        SCContentFilter(display:display, excludingWindows:[])
    }
    private var listedDisplays = [SCDisplay]()
    private var displayExpiry = ContinuousClock.now
    private var displayLookup: Task<Void, Never>?

    // Called only for a paired, accepted offer. Keep display objects briefly,
    // never the list of windows or a filter. No screen or audio sample is read.
    func prepareDisplays() {
        guard displayLookup == nil, openingStream == nil, readingStream == nil,
              listedDisplays.isEmpty || .now >= displayExpiry else { return }
        let revision = sharingRevision
        displayLookup = Task { [weak self] in
            defer { if self?.sharingRevision == revision { self?.displayLookup = nil } }
            guard !Task.isCancelled, self?.sharingRevision == revision,
                  let content = try? await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly:true),
                  !Task.isCancelled, let self, self.sharingRevision == revision,
                  self.listedDisplays.isEmpty || .now >= self.displayExpiry else { return }
            self.rememberDisplays(content.displays)
        }
    }

    private func rememberDisplays(_ displays: [SCDisplay]) {
        listedDisplays = displays
        displayExpiry = .now + .seconds(3)
    }

    private func recentDisplay(_ id: CGDirectDisplayID, bounds: CGRect) -> SCDisplay? {
        guard .now < displayExpiry, CGDisplayIsActive(id) != 0,
              CGDisplayMirrorsDisplay(id) == kCGNullDirectDisplay, CGDisplayBounds(id) == bounds else { return nil }
        return listedDisplays.first { $0.displayID == id && $0.frame == bounds }
    }

    private func displayID(_ key: String) throws -> CGDirectDisplayID {
        if key == "$main-display" { return CGMainDisplayID() }
        guard key.hasPrefix("$display-"), let id = UInt32(key.dropFirst(9)),
              CGDisplayIsActive(id) != 0, CGDisplayMirrorsDisplay(id) == kCGNullDirectDisplay else {
            throw LinkError("显示器已断开，请刷新窗口列表。")
        }
        return id
    }

    private func context(display id: CGDirectDisplayID = CGMainDisplayID()) -> FrameContext {
        let app = NSWorkspace.shared.frontmostApplication
        let pid = app?.processIdentifier ?? 0
        let info = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]]
        let visible = (info ?? []).filter { ($0[kCGWindowOwnerPID as String] as? Int32) == pid && ($0[kCGWindowLayer as String] as? Int) == 0 && ($0[kCGWindowAlpha as String] as? Double ?? 1) > 0 }
        var front = visible.first
        if visible.count > 1, inputEnabled,
           let value = attribute(AXUIElementCreateApplication(pid), kAXFocusedWindowAttribute), CFGetTypeID(value) == AXUIElementGetTypeID() {
            let window = value as! AXUIElement
            if let id=number(window),let row=visible.first(where:{ $0[kCGWindowNumber as String] as? UInt32 == id }) {front=row}
            else if let bounds = axBounds(window) {
                let matches = visible.filter { row in
                    guard let data = row[kCGWindowBounds as String] as? NSDictionary else { return false }
                    return CGRect(dictionaryRepresentation: data) == bounds
                }
                let title = attribute(window, kAXTitleAttribute) as? String
                let exact = matches.count == 1 ? matches : matches.filter { ($0[kCGWindowName as String] as? String) == title }
                front = exact.count == 1 ? exact[0] : nil
            }
        }
        return FrameContext(display: id, bounds: CGDisplayBounds(id), pid: pid, window: front?[kCGWindowNumber as String] as? UInt32,
                            target: app?.localizedName ?? "桌面", captured: ProcessInfo.processInfo.systemUptime)
    }

    private var listed = [String: SCWindow]()
    func windows() async throws -> [WindowTarget] {
        let revision = sharingRevision
        let content = try await SCShareableContent.excludingDesktopWindows(true, onScreenWindowsOnly: false)
        guard revision == sharingRevision, !Task.isCancelled else { throw CancellationError() }
        rememberDisplays(content.displays)
        var choices: [WindowTarget] = []
        let ordered = Set((NSWindow.windowNumbers(options: [.allApplications, .allSpaces]) ?? []).map(\.uint32Value))
        var appWindows: [pid_t: [AXUIElement]] = [:]
        var next: [String: SCWindow] = [:]
        for window in content.windows {
            guard window.windowLayer == 0, window.frame.width >= 60, window.frame.height >= 40,
                  let app = window.owningApplication, !app.applicationName.isEmpty else { continue }
            let id = "\(app.processID)/\(window.windowID)"
            guard let process = NSRunningApplication(processIdentifier: app.processID),
                  process.activationPolicy != .prohibited, process.processIdentifier != ProcessInfo.processInfo.processIdentifier else { continue }
            if appWindows[app.processID] == nil {
                let owner = AXUIElementCreateApplication(app.processID)
                AXUIElementSetMessagingTimeout(owner, 0.15)
                appWindows[app.processID] = attribute(owner, kAXWindowsAttribute) as? [AXUIElement] ?? []
            }
            let matches = matchingWindows(window, in: appWindows[app.processID] ?? [])
            // AX can omit windows on another Space. AppKit's ordered list spans all Spaces
            // and excludes ordered-out backing surfaces still returned by ScreenCaptureKit.
            let switchable = matches.contains(where: isDocumentWindow)
            let orderedDocument = matches.isEmpty && process.activationPolicy == .regular &&
                ordered.contains(window.windowID) && !(window.title ?? "").isEmpty
            guard switchable || orderedDocument else { continue }
            next[id] = window

            choices.append(WindowTarget(id: id, app: app.applicationName, title: String((window.title ?? "").prefix(160)), outsideCurrentSpace: !window.isOnScreen))
        }
        listed = next
        let displays = content.displays.compactMap { screen -> WindowTarget? in
            let id = screen.displayID
            guard id != CGMainDisplayID(), CGDisplayIsActive(id) != 0, CGDisplayMirrorsDisplay(id) == kCGNullDirectDisplay else { return nil }
            let name = NSScreen.screens.first { ($0.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber)?.uint32Value == id }?.localizedName
            return WindowTarget(id: "$display-\(id)", app: name ?? "副屏", title: "\(screen.width) × \(screen.height)")
        }
        return displays + choices.sorted { ($0.app, $0.title) < ($1.app, $1.title) }
    }

    // Some AX providers expose a window number directly; the system AX bridge
    // can also resolve a window reference. Older systems may lack that bridge.
    private static let axWindowNumber: (@convention(c) (AXUIElement, UnsafeMutablePointer<CGWindowID>) -> AXError)? = {
        guard let symbol=dlsym(UnsafeMutableRawPointer(bitPattern:-2), "_AXUIElementGetWindow") else {return nil}
        return unsafeBitCast(symbol,to:(@convention(c) (AXUIElement, UnsafeMutablePointer<CGWindowID>) -> AXError).self)
    }()
    private func number(_ window:AXUIElement)->CGWindowID? {
        if let n=attribute(window,"AXWindowNumber") as? NSNumber,n.uint32Value != 0 {return n.uint32Value}
        var n:CGWindowID=0
        guard Self.axWindowNumber?(window,&n) == .success,n != 0 else{return nil}
        return n
    }
    private struct WindowMatchUnavailable:LocalizedError {
        var errorDescription:String? {"暂时无法确认要操作的窗口，请重新选择窗口。"}
    }
    private func matchingWindows(_ window: SCWindow, in elements: [AXUIElement]) -> [AXUIElement] {
        let numbered=elements.filter { number($0)==window.windowID }
        if !numbered.isEmpty {return numbered}
        return elements.filter {
            guard number($0)==nil,axBounds($0) == window.frame else { return false }
            let title = attribute($0, kAXTitleAttribute) as? String ?? ""
            return title.isEmpty || (window.title ?? "").isEmpty || title == window.title
        }
    }

    private func isDocumentWindow(_ element: AXUIElement) -> Bool {
        guard attribute(element, kAXRoleAttribute) as? String == kAXWindowRole,
              let role = attribute(element, kAXSubroleAttribute) as? String else { return false }
        return [kAXStandardWindowSubrole, kAXDialogSubrole, kAXSystemDialogSubrole].contains(role)
    }

    private func info(_ window: CGWindowID) -> [String: Any]? {
        (CGWindowListCopyWindowInfo(.optionIncludingWindow, window) as? [[String: Any]])?.first { $0[kCGWindowNumber as String] as? UInt32 == window }
    }

    private func geometry(_ window: CGWindowID, pid: pid_t) throws -> (CGRect, String) {
        guard NSRunningApplication(processIdentifier: pid)?.isTerminated == false else { throw LinkError("应用已退出，请重新选择窗口。") }
        guard let row = info(window), row[kCGWindowOwnerPID as String] as? pid_t == pid,
              let rect = row[kCGWindowBounds as String] as? NSDictionary,
              let bounds = CGRect(dictionaryRepresentation: rect), !bounds.isEmpty else {
            throw LinkError("窗口已离开桌面。请重新打开窗口列表，点选后可恢复最小化的窗口。")
        }
        return (bounds, row[kCGWindowName as String] as? String ?? "")
    }

    func reveal(window id: String) async throws {
        if listed[id] == nil { _ = try await windows() }
        guard let window = listed[id], let app = window.owningApplication else { throw LinkError("窗口已关闭，请重新选择。") }
        guard inputEnabled else { throw LinkError("请在 Mac 的辅助功能中允许 spark-sharkode 控制电脑。") }
        // The exact visible front window is already raised. Avoid enumerating
        // every AX document (and reactivating the app) on a normal switch.
        if window.isOnScreen, NSWorkspace.shared.frontmostApplication?.processIdentifier == app.processID,
           context().window == window.windowID, info(window.windowID)?[kCGWindowIsOnscreen as String] as? Bool == true {
            return
        }
        let owner = AXUIElementCreateApplication(app.processID)
        let elements = attribute(owner, kAXWindowsAttribute) as? [AXUIElement] ?? []
        let minimized = matchingWindows(window, in: elements).filter {
            isDocumentWindow($0) && attribute($0, kAXMinimizedAttribute) as? Bool == true
        }
        if !minimized.isEmpty {
            guard minimized.count == 1,
                  AXUIElementSetAttributeValue(minimized[0], kAXMinimizedAttribute as CFString, kCFBooleanFalse) == .success
            else { throw LinkError("应用未能恢复这个最小化窗口，请在 Mac 上打开它。") }
            for _ in 0..<35 {
                if let (bounds, _) = try? geometry(window.windowID, pid: app.processID),
                   let restored = axBounds(minimized[0]), bounds == restored, bounds.size == window.frame.size,
                   attribute(minimized[0], kAXMinimizedAttribute) as? Bool == false { break }
                try await Task.sleep(for: .milliseconds(35))
            }
        }
        let (bounds, title) = try geometry(window.windowID, pid: app.processID)
        let frame = FrameContext(display: CGMainDisplayID(), bounds: bounds, pid: app.processID, window: window.windowID,
            target: title.isEmpty ? app.applicationName : title, captured: ProcessInfo.processInfo.systemUptime, pinned: id, windowTitle: title)
        do { _ = try await prepare(frame, needsCoordinates:false,forceRaise:window.isOnScreen) }
        catch is WindowMatchUnavailable {
            // Selection only authorizes capture. Never inject input on this fallback.
            guard info(window.windowID)?[kCGWindowIsOnscreen as String] as? Bool == true else {throw WindowMatchUnavailable()}
            return
        }
        if !window.isOnScreen { listed.removeValue(forKey:id) }
    }

    func capture(window id: String) async throws -> (Data, FrameContext) {
        if id.hasPrefix("$display-") { return try await captureDisplay(displayID(id)) }
        if let active=readingStream, active.id != id {retireCapture()}
        await stoppingReading?.value
        if listed[id] == nil { _ = try await windows() }
        guard let window = listed[id], let app = window.owningApplication else { throw LinkError("窗口已关闭，请重新选择。") }
        func sample(_ target: SCWindow) async throws -> (Data, FrameContext) {
            let (bounds, title) = try geometry(target.windowID, pid: app.processID)
            let frame = FrameContext(display: CGMainDisplayID(), bounds: bounds, pid: app.processID, window: target.windowID,
                                     target: title.isEmpty ? app.applicationName : title, captured: ProcessInfo.processInfo.systemUptime,
                                     pinned: id, windowTitle: title)
            return try await render(SCContentFilter(desktopIndependentWindow: target), frame: frame)
        }
        do { return try await sample(window) }
        catch {
            let cause=error as NSError
            if (cause.domain==SCStreamErrorDomain && cause.code == -3802) || cause.domain=="AVFoundationErrorDomain" {retireCapture();await stoppingReading?.value}
            try await Task.sleep(for: .milliseconds(120))
            _ = try await windows()
            guard let refreshed = listed[id] else { throw LinkError("这个窗口已关闭，请重新选择。") }
            guard refreshed.isOnScreen else { throw LinkError("请在窗口列表中再点选一次，以恢复窗口或切换桌面。") }
            do { return try await sample(refreshed) }
            catch {
                // The one-shot screenshot API can refuse a valid window during a stream transition.
                // Use a new window-scoped JPEG frame, retaining its own input context.
                let original=error
                let images=try await readingFrames(window:id,after:0,video:false)
                guard let (frame,context)=images.last,!frame.jpeg.isEmpty else {throw original}
                return (frame.jpeg,context)
            }
        }
    }

    private var sharingRevision: UInt64 = 0
    private var captureRevision: UInt64 = 0
    private var stoppingReading: Task<Void,Never>?
    private var streamDisplay: CGDirectDisplayID?
    private var readingStream: ReadingStream?
    private var openingStream: ReadingStream?
    private var releaseReading: Task<Void, Never>?
    private var releaseDeadline = ContinuousClock.now
    private var cachedDisplay: SCDisplay? // Last single-image capture, independent of video.

    func stopReading() {
        sharingRevision &+= 1
        displayLookup?.cancel()
        displayLookup = nil
        listedDisplays.removeAll()
        cachedDisplay = nil
        retireCapture()
    }

    private func retireCapture() {
        captureRevision &+= 1
        openingStream?.cancelOpening()
        openingStream = nil
        releaseReading?.cancel()
        releaseReading = nil
        streamDisplay = nil
        if let old = readingStream {
            old.cancelOpening()
            let prior = stoppingReading
            stoppingReading = Task { await prior?.value; await old.stop() }
            readingStream = nil
        }
    }

    // Renew one deadline per capture. A 120 Hz viewer used to cancel and
    // allocate a sleeping task on every single read.
    private func keepReading() {
        releaseDeadline = .now + .seconds(2)
        guard releaseReading == nil else { return }
        releaseReading = Task { [weak self] in
            while let until = self?.releaseDeadline {
                do { try await Task.sleep(until: until, clock: .continuous) } catch { return }
                guard !Task.isCancelled, let self else { return }
                if self.releaseDeadline <= .now { self.retireCapture(); return }
            }
        }
    }

    private func checkCapture(_ revision: UInt64) throws {
        guard revision == captureRevision, !Task.isCancelled else { throw CancellationError() }
    }

    private func beginCapture() async throws -> UInt64 {
        retireCapture()
        let revision = captureRevision
        await stoppingReading?.value
        try checkCapture(revision)
        return revision
    }

    private func startCapture(_ stream: ReadingStream, revision: UInt64, display: CGDirectDisplayID? = nil) async throws {
        try checkCapture(revision)
        openingStream = stream
        defer { if openingStream === stream { openingStream = nil } }
        do {
            try await stream.start()
            try checkCapture(revision)
        } catch {
            await stream.stop()
            throw error
        }
        readingStream = stream
        streamDisplay = display
    }

    private func openDisplay(_ id: String, _ frame: FrameContext) async throws {
        let revision = try await beginCapture()
        func validate() throws {
            try checkCapture(revision)
            guard try displayID(id) == frame.display, CGDisplayBounds(frame.display) == frame.bounds else {
                throw LinkError("显示器已更改，请刷新窗口列表。")
            }
        }
        func start(_ filter: SCContentFilter) async throws {
            try validate()
            let stream = try ReadingStream(id:id, filter:filter, bounds:frame.bounds, title:"", video:true)
            try await startCapture(stream, revision:revision, display:frame.display)
        }
        if let pending = displayLookup, recentDisplay(frame.display, bounds:frame.bounds) == nil {
            await pending.value
            try validate()
        }
        if let display = recentDisplay(frame.display, bounds:frame.bounds) {
            do {
                try await start(SCContentFilter(display:display, excludingWindows:[]))
                return
            } catch {
                try validate()
                listedDisplays.removeAll()
            }
        }
        let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly:true)
        try validate()
        guard let display = content.displays.first(where: { $0.displayID == frame.display }) else {
            throw LinkError("显示器暂不可用。")
        }
        try await start(displayFilter(display, content))
        rememberDisplays(content.displays)
    }


    func readingFrames(window id: String, after: Double, video: Bool) async throws -> [(DesktopFrame, FrameContext)] {
        try Task.checkCancellation()
        if video && (id == "$main-display" || id.hasPrefix("$display-")) {
            let current = context(display: try displayID(id))
            if streamDisplay != current.display || readingStream?.bounds != current.bounds || readingStream?.matches(id, video:video) != true {
                try await openDisplay(id, current)
            }
            guard let stream = readingStream, streamDisplay == current.display else { throw CancellationError() }
            keepReading()
            let samples = await stream.nextSamples(after:after)
            guard readingStream === stream, !Task.isCancelled else { throw CancellationError() }
            guard try displayID(id) == current.display, CGDisplayBounds(current.display) == current.bounds else {
                listedDisplays.removeAll()
                retireCapture()
                return []
            }
            if let error = stream.activationError { retireCapture(); throw error }
            if samples.isEmpty, after > 0, stream.expired(after:after) {
                retireCapture()
                return []
            }
            return samples.map { sample in
                (DesktopFrame(id:sample.id,jpeg:Data(),target:current.target,avcParameterSets:sample.headers,avcPayload:sample.bytes,sampledAt:sample.time),FrameContext(display:current.display,bounds:current.bounds,pid:current.pid,window:current.window,target:current.target,captured:sample.time))
            }
        }
        if listed[id] == nil { _ = try await windows() }
        guard let window = listed[id], let app = window.owningApplication else { throw LinkError("窗口已关闭，请重新选择。") }
        if readingStream?.matches(id, video:video) != true {
            let revision = try await beginCapture()
            let (bounds, title) = try geometry(window.windowID, pid: app.processID)
            let stream = try ReadingStream(id: id, filter: SCContentFilter(desktopIndependentWindow:window), bounds: bounds, title: title, video: video)
            try await startCapture(stream, revision:revision)
        }
        guard let stream = readingStream, stream.id == id else { throw CancellationError() }
        keepReading()
        let samples = await stream.nextSamples(after:after)
        guard readingStream === stream, !Task.isCancelled else { throw CancellationError() }
        if let error = stream.activationError { retireCapture(); throw error }
        let (bounds, title) = try stream.windowMetadata {
            try geometry(window.windowID, pid: app.processID)
        }
        // Window capture follows the window as it moves. Only a size change
        // invalidates the encoder dimensions. Input uses the current bounds.
        if bounds.size != stream.bounds.size {
            retireCapture()
            return []
        }
        if samples.isEmpty {
            if video {
                // A static single-window stream may stop producing complete buffers.
                // Request a new capture rather than extending an old input token.
                if after > 0, stream.expired(after:after) { retireCapture() }
                return []
            }
            let (jpeg, context) = try await capture(window: id)
            return [(DesktopFrame(id: UUID(), jpeg: jpeg, target: context.target, sampledAt: context.captured), context)]
        }
        let target = title.isEmpty ? app.applicationName : title
        return samples.map { sample in
            let context = FrameContext(display: CGMainDisplayID(), bounds: bounds, pid: app.processID, window: window.windowID,
                                       target: target, captured: sample.time, pinned: id, windowTitle: title)
            let frame = DesktopFrame(id: sample.id, jpeg: video ? Data() : sample.bytes, target: target,
                                     avcParameterSets: sample.headers, avcPayload: video ? sample.bytes : nil, sampledAt: sample.time)
            return (frame, context)
        }
    }

    func capture() async throws -> (Data, FrameContext) {
        try await captureDisplay(CGMainDisplayID())
    }

    private func captureDisplay(_ id: CGDirectDisplayID) async throws -> (Data, FrameContext) {
        guard CGPreflightScreenCaptureAccess() else { throw LinkError("请在 Mac 系统设置中允许 spark-sharkode 录制屏幕，然后重新开启共享。") }
        let frame = context(display: id)
        if cachedDisplay?.displayID != frame.display || cachedDisplay?.frame != frame.bounds {
            let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
            cachedDisplay = content.displays.first { $0.displayID == frame.display }
        }
        guard let display = cachedDisplay else { throw LinkError("显示器暂不可用。") }
        let filter = SCContentFilter(display: display, excludingWindows: [])
        return try await render(filter, frame: frame)
    }

    private func render(_ filter: SCContentFilter, frame: FrameContext) async throws -> (Data, FrameContext) {
        let config = SCStreamConfiguration()
        config.ignoreShadowsSingleWindow = true
        config.ignoreGlobalClipSingleWindow = true
        let pinned = frame.pinned != nil
        let size = CaptureFrameBudget.dimensions(frame.bounds.size, density: CGFloat(filter.pointPixelScale),
            settings: PeerCapture.picture, normal: pinned ? 2560 : 1920)
        config.width = size.width
        config.height = size.height
        config.showsCursor = true
        let image = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config)
        let bitmap = NSBitmapImageRep(cgImage: image)
        let initial: Double = PeerCapture.quality == .smooth ? 0.48 : PeerCapture.quality == .original ? 0.9 :
            PeerCapture.quality == .hd || pinned ? 0.84 : 0.66
        for quality in [initial, min(initial,0.58), 0.4] {
            if let jpeg = bitmap.representation(using: .jpeg, properties: [.compressionFactor: quality]), jpeg.count <= CaptureFrameBudget.jpegLimit {
                return (jpeg, frame)
            }
        }
        throw LinkError("画面编码失败。")
    }

    private func location(_ x: Double, _ y: Double, _ bounds: CGRect) throws -> CGPoint {
        guard (0...1).contains(x), (0...1).contains(y) else { throw LinkError("点按位置无效。") }
        return CGPoint(x: bounds.minX + x * (bounds.width - 1), y: bounds.minY + y * (bounds.height - 1))
    }
    private func key(_ code: CGKeyCode, flags: CGEventFlags, pid: pid_t, systemInput:Bool=false) throws {
        try Task.checkCancellation()
        for down in [true, false] {
            guard let event = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: down) else { throw LinkError("无法生成键盘事件。") }
            // A virtual shortcut carries its own modifiers. With no separate
            // modifier-up event, retaining them on key-up leaks into mouse events.
            event.flags = down ? flags : []
            if systemInput {event.post(tap:.cghidEventTap)} else {event.postToPid(pid)}
        }
    }
    private func attribute(_ element: AXUIElement, _ key: String) -> CFTypeRef? {
        var value: CFTypeRef?
        return AXUIElementCopyAttributeValue(element, key as CFString, &value) == .success ? value : nil
    }

    private func axBounds(_ item: AXUIElement) -> CGRect? {
        guard let pos = attribute(item, kAXPositionAttribute), CFGetTypeID(pos) == AXValueGetTypeID(),
              let size = attribute(item, kAXSizeAttribute), CFGetTypeID(size) == AXValueGetTypeID() else { return nil }
        var p = CGPoint.zero, s = CGSize.zero
        guard AXValueGetValue(pos as! AXValue, .cgPoint, &p), AXValueGetValue(size as! AXValue, .cgSize, &s) else { return nil }
        return CGRect(origin: p, size: s)
    }

    private func prepare(_ frame: FrameContext, needsCoordinates: Bool = true, forceRaise: Bool = false) async throws -> CGRect {
        guard let id = frame.window else { throw LinkError("窗口已关闭。") }
        let (bounds, _) = try geometry(id, pid: frame.pid)
        guard !needsCoordinates || bounds.size == frame.bounds.size else { throw LinkError("窗口尺寸已改变，请在新画面上重新点按。") }
        if forceRaise || context().window != id {
            let app = AXUIElementCreateApplication(frame.pid)
            // Raising the document behind an active sheet can hide the very dialog the user needs.
            if let active = attribute(app,kAXFocusedWindowAttribute), CFGetTypeID(active) == AXUIElementGetTypeID() {
                let element=active as! AXUIElement
                if attribute(element,"AXModal") as? Bool == true || attribute(element,kAXRoleAttribute) as? String == kAXSheetRole {
                    throw LinkError("请在主屏幕查看并操作弹窗。")
                }
            }
            // AX may omit another Space's windows until that application is active.
            if info(id)?[kCGWindowIsOnscreen as String] as? Bool != true {
                NSRunningApplication(processIdentifier: frame.pid)?.activate()
                AXUIElementSetAttributeValue(app,kAXFrontmostAttribute as CFString,kCFBooleanTrue)
                for _ in 0..<45 {
                    if context().window == id { break }
                    if let list=attribute(app,kAXWindowsAttribute) as? [AXUIElement], list.contains(where:{axBounds($0)==bounds}) { break }
                    try await Task.sleep(for:.milliseconds(35))
                }
            }
            if forceRaise || context().window != id {
                let windows = attribute(app, kAXWindowsAttribute) as? [AXUIElement] ?? []
                let numbered=windows.filter { number($0)==id }
                let matches = numbered.isEmpty ? windows.filter { number($0)==nil && axBounds($0)==bounds } : numbered
                let exact = matches.count == 1 ? matches : matches.filter { attribute($0, kAXTitleAttribute) as? String == frame.target }
                guard exact.count == 1 else { throw WindowMatchUnavailable() }
                if attribute(exact[0], kAXMinimizedAttribute) as? Bool == true {
                    AXUIElementSetAttributeValue(exact[0], kAXMinimizedAttribute as CFString, kCFBooleanFalse)
                }
                NSRunningApplication(processIdentifier: frame.pid)?.activate()
                AXUIElementSetAttributeValue(app, kAXFrontmostAttribute as CFString, kCFBooleanTrue)
                AXUIElementSetAttributeValue(exact[0], kAXMainAttribute as CFString, kCFBooleanTrue)
                AXUIElementPerformAction(exact[0], kAXRaiseAction as CFString)
            }
            // Space switches may finish after the application becomes active.
            for _ in 0..<40 {
                if context().window == id { break }
                try await Task.sleep(for: .milliseconds(30))
            }
        }
        guard context().window == id else { throw LinkError("系统尚未将目标窗口置前，请在整屏视图确认。") }
        let (current, title) = try geometry(id, pid: frame.pid)
        guard title == frame.windowTitle else { throw LinkError("窗口标题已改变，请确认新画面后再操作。") }
        guard !needsCoordinates || current.size == bounds.size else { throw LinkError("窗口大小已改变，请重新点按。") }
        return current
    }

    private var dockSurfaces: [CGWindowID: SCWindow] = [:]

    private func dockSurface(_ id: CGWindowID, pid: pid_t, display: CGRect) async throws -> SCWindow {
        if let surface = dockSurfaces[id], surface.frame == display, surface.owningApplication?.processID == pid { return surface }
        let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
        dockSurfaces = Dictionary(uniqueKeysWithValues: content.windows.filter {
            $0.owningApplication?.processID == pid
        }.map { ($0.windowID, $0) })
        guard let surface = dockSurfaces[id], surface.frame == display else {
            throw LinkError("目标位置被程序坞或系统界面遮挡。")
        }
        return surface
    }

    // During capture, WindowServer can publish the pointer sprite as an on-screen
    // window. Its painted rectangle follows the last event but cannot receive input.
    static func isSystemPointer(_ row: [String: Any]) -> Bool {
        row[kCGWindowLayer as String] as? Int32 == CGWindowLevelForKey(.cursorWindow)
            && row[kCGWindowOwnerName as String] as? String == "Window Server"
            && row[kCGWindowName as String] as? String == "Cursor"
    }

    private func windows(at point: CGPoint) -> [[String: Any]] {
        let rows = CGWindowListCopyWindowInfo([.optionOnScreenOnly,.excludeDesktopElements],kCGNullWindowID) as? [[String:Any]] ?? []
        return rows.filter { row in
            guard let data = row[kCGWindowBounds as String] as? NSDictionary,
                  let bounds = CGRect(dictionaryRepresentation:data),
                  (row[kCGWindowAlpha as String] as? Double ?? 1) > 0 else { return false }
            return bounds.contains(point) && !Self.isSystemPointer(row)
        }
    }

    // Post only a wheel, directly to the hit window. HID posting also moves the
    // system pointer and restoring it later produces a visible oscillation.
    private func postScroll(at point: CGPoint, frame: FrameContext, bounds: CGRect, amount: Int, pixels: Bool) throws {
        let number: CGWindowID, pid: pid_t, rect: CGRect
        if frame.pinned != nil, let id = frame.window {
            number = id; pid = frame.pid; rect = bounds
        } else {
            let screenPoint = CGPoint(x:point.x,y:CGDisplayBounds(CGMainDisplayID()).maxY-point.y)
            let hit = NSWindow.windowNumber(at:screenPoint,belowWindowWithWindowNumber:0)
            guard hit > 0, let row=info(CGWindowID(hit)),
                  let owner=row[kCGWindowOwnerPID as String] as? pid_t,
                  let raw=row[kCGWindowBounds as String] as? NSDictionary,
                  let area=CGRect(dictionaryRepresentation:raw) else {throw LinkError("未找到可滚动的窗口。")}
            number=CGWindowID(hit); pid=owner; rect=area
        }
        // NSEvent supplies the window number. For a foreign window its CGEvent
        // carries top-left, window-relative coordinates. Setting location after
        // construction would remove the local position used by AppKit hit tests.
        let local = CGPoint(x:point.x-rect.minX, y:CGDisplayBounds(CGMainDisplayID()).maxY-(point.y-rect.minY))
        guard pid > 0, rect.contains(point),
              let wheel = NSEvent.mouseEvent(with:.mouseMoved,location:local,modifierFlags:[],
                timestamp:ProcessInfo.processInfo.systemUptime,windowNumber:Int(number),context:nil,
                eventNumber:0,clickCount:0,pressure:0)?.cgEvent?.copy() else {throw LinkError("无法滚动此区域。")}
        wheel.type = .scrollWheel
        wheel.setIntegerValueField(.scrollWheelEventIsContinuous,value:pixels ? 1 : 0)
        wheel.setIntegerValueField(pixels ? .scrollWheelEventPointDeltaAxis1 : .scrollWheelEventDeltaAxis1,value:Int64(amount))
        wheel.postToPid(pid)
    }

    private func verifyPoint(_ point: CGPoint, frame: FrameContext) async throws {
        guard frame.pinned != nil, let id = frame.window else { return }
        let hits = windows(at: point)
        guard let index = hits.firstIndex(where:{ $0[kCGWindowNumber as String] as? UInt32 == id }) else {
            throw LinkError("目标窗口已移开，请在新画面中点选。")
        }
        if index == 0 { return }
        let covers = hits[..<index]
        let dockPID = NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.dock").first?.processIdentifier
        let top = CGDisplayBounds(CGMainDisplayID()).height
        let appKitPoint = CGPoint(x: point.x, y: top - point.y)
        // Screen capture and Dock can both publish a display-sized surface.
        // Verify the exact receiving window, not just its owning application.
        if let capturePID = NSRunningApplication.runningApplications(withBundleIdentifier:"com.apple.screencaptureui").first?.processIdentifier,
           covers.contains(where: { $0[kCGWindowOwnerPID as String] as? pid_t == capturePID }),
           let screen = NSScreen.screens.first(where: { $0.visibleFrame.insetBy(dx:3,dy:3).contains(appKitPoint) }),
           let display = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber,
           covers.allSatisfy({ row in
               guard let owner = row[kCGWindowOwnerPID as String] as? pid_t,
                     let raw = row[kCGWindowBounds as String] as? NSDictionary else { return false }
               return (owner == capturePID || owner == dockPID) &&
                   CGRect(dictionaryRepresentation:raw) == CGDisplayBounds(display.uint32Value)
           }) {
            guard hits[index][kCGWindowOwnerPID as String] as? pid_t == frame.pid,
                  context().window == id,
                  NSWindow.windowNumber(at:appKitPoint, belowWindowWithWindowNumber:0) == Int(id)
            else { throw LinkError("目标位置被其他窗口遮挡，请关闭遮挡后再点选。") }
            return
        }
        if let dockPID, covers.allSatisfy({ $0[kCGWindowOwnerPID as String] as? pid_t == dockPID }) {
            guard let screen = NSScreen.screens.first(where: { $0.visibleFrame.insetBy(dx: 3, dy: 3).contains(appKitPoint) }),
                  let number = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else {
                throw LinkError("目标位置被系统界面遮挡，请在窗口内容区域操作。")
            }
            let displayBounds = CGDisplayBounds(number.uint32Value)
            let overlayIDs = covers.compactMap { row -> CGWindowID? in
                guard let rawBounds = row[kCGWindowBounds as String] as? NSDictionary,
                      CGRect(dictionaryRepresentation: rawBounds) == displayBounds else { return nil }
                return row[kCGWindowNumber as String] as? CGWindowID
            }
            let bounds = try geometry(id, pid: frame.pid).0
            // A full-display Dock surface can be transparent over both still text and moving rows.
            // Inspect the covering surface itself. Never infer transparency from matching pixels.
            if overlayIDs.count == covers.count {
                for overlayID in overlayIDs {
                    let overlay = try await dockSurface(overlayID, pid: dockPID, display: displayBounds)
                    guard try await WindowPixels.isTransparent(overlay, at: point) else {
                        throw LinkError("目标位置被程序坞或系统界面遮挡。")
                    }
                }
                let currentStack = windows(at: point).prefix(index + 1).compactMap { $0[kCGWindowNumber as String] as? CGWindowID }
                if currentStack == overlayIDs + [id], context().window == id,
                   try geometry(id, pid: frame.pid).0 == bounds { return }
            }
        } else {
            let front = AXUIElementCreateApplication(frame.pid)
            var element: AXUIElement?
            if AXUIElementCopyElementAtPosition(AXUIElementCreateSystemWide(),Float(point.x),Float(point.y),&element) == .success,
               let element, let focused = attribute(front,kAXFocusedWindowAttribute),
               CFEqual(element,focused) || attribute(element,kAXWindowAttribute).map({CFEqual($0,focused)}) == true,
               context().window == id { return }
        }
        throw LinkError("目标位置被其他窗口遮挡，请关闭遮挡后再点选。")
    }

    private static func pointerFlags(_ flags:CGEventFlags)->CGEventFlags {
        var result=flags
        for (mask,left,right) in [(CGEventFlags.maskCommand,55,54),(.maskShift,56,60),(.maskAlternate,58,61),(.maskControl,59,62)] where flags.contains(mask) {
            if !CGEventSource.keyState(.hidSystemState,key:CGKeyCode(left)) &&
               !CGEventSource.keyState(.hidSystemState,key:CGKeyCode(right)) {result.remove(mask)}
        }
        return result
    }

    private func postPadWheel(_ point: CGPoint, dx: Int, dy: Int) throws {
        try Task.checkCancellation()
        guard (-2048...2048).contains(dx),(-2048...2048).contains(dy),let event=CGEvent(scrollWheelEvent2Source:nil,units:.pixel,wheelCount:2,wheel1:Int32(dy),wheel2:Int32(dx),wheel3:0) else {throw LinkError("滚动参数无效。")}
        event.setIntegerValueField(.scrollWheelEventIsContinuous,value:1)
        event.location=point;event.post(tap:.cghidEventTap)
    }

    private func click(_ point: CGPoint, in frame: FrameContext) async throws {
        try await verifyPoint(point,frame:frame)
        try Task.checkCancellation()
        for kind in [CGEventType.leftMouseDown,.leftMouseUp] {
            let event = CGEvent(mouseEventSource:nil,mouseType:kind,mouseCursorPosition:point,mouseButton:.left)
            guard let event else { throw LinkError("无法生成点按事件。") }
            // A plain tap is independent of the last keyboard shortcut. Preserve
            // only modifiers that are actually held on a physical keyboard.
            event.flags = Self.pointerFlags(event.flags)
            event.setIntegerValueField(.mouseEventClickState,value:1)
            event.post(tap:.cghidEventTap)
        }
    }

    private func moveWindowPointer(_ x:Double,_ y:Double,bounds:CGRect,window:CGWindowID) throws {
        let point=try location(x,y,bounds)
        try Task.checkCancellation()
        // AppKit hit-tests in desktop coordinates measured from the main screen's bottom.
        let appKitPoint = CGPoint(x: point.x, y: CGDisplayBounds(CGMainDisplayID()).height - point.y)
        if NSWindow.windowNumber(at: appKitPoint, belowWindowWithWindowNumber: 0) == Int(window) {
            guard let event = CGEvent(mouseEventSource: nil, mouseType: .mouseMoved,
                                      mouseCursorPosition: point, mouseButton: .left) else {
                throw LinkError("无法生成指针事件。")
            }
            event.post(tap: .cghidEventTap)
            return
        }
        // A covering window must not receive hover events for the selected window.
        guard CGWarpMouseCursorPosition(point) == .success else {throw LinkError("无法生成指针事件。")}
    }

    private func movePointer(_ x:Double,_ y:Double,bounds:CGRect,frame:FrameContext) async throws {
        let point=try location(x,y,bounds)
        do {try await verifyPoint(point,frame:frame)} catch is LinkError { return }
        try Task.checkCancellation()
        guard let event=CGEvent(mouseEventSource:nil,mouseType:.mouseMoved,mouseCursorPosition:point,mouseButton:.left) else {throw LinkError("无法生成指针事件。")}
        event.post(tap:.cghidEventTap)
    }
    func perform(_ gesture: Gesture, on frame: FrameContext) async throws {
        guard inputEnabled else { throw LinkError("请在 Mac 的辅助功能中允许 spark-sharkode 控制电脑。") }
        if frame.pinned == nil, CGDisplayIsActive(frame.display) == 0 || frame.bounds != CGDisplayBounds(frame.display) {
            releaseDrag()
            throw LinkError("显示器已变化，请刷新画面。")
        }
        if case .padRelative(let kind,let dx,let dy)=gesture {
            guard dx.isFinite,dy.isFinite,abs(dx)<=2048,abs(dy)<=2048,
                  let pointer=CGEvent(source:nil)?.location else {throw LinkError("触摸板参数无效。")}
            if kind=="dragUp" {releaseDrag();return}
            let bounds:CGRect
            if let window=frame.window,frame.pinned != nil {
                let live=try geometry(window,pid:frame.pid)
                guard live.0.size==frame.bounds.size,live.1==frame.windowTitle else {throw LinkError("窗口已变化，请刷新画面。")}
                bounds=live.0
            } else {bounds=frame.bounds}
            let x=(pointer.x-bounds.minX)/max(1,bounds.width-1), y=(pointer.y-bounds.minY)/max(1,bounds.height-1)
            let ex=min(1,max(0,x+dx)),ey=min(1,max(0,y+dy))
            if kind=="dragDown" {
                releaseDrag()
                guard bounds.contains(pointer) else {throw LinkError("请先将指针移入目标窗口。")}
                try await verifyPoint(pointer,frame:frame)
                guard let down=CGEvent(mouseEventSource:nil,mouseType:.leftMouseDown,mouseCursorPosition:pointer,mouseButton:.left) else {throw LinkError("无法按下鼠标。")}
                down.post(tap:.cghidEventTap)
                renewDrag()
                return
            }
            if kind=="dragMove" {
                guard dragTimeout != nil else{return}
                if dx != 0 || dy != 0 {
                    let point=try location(ex,ey,bounds)
                    CGEvent(mouseEventSource:nil,mouseType:.leftMouseDragged,mouseCursorPosition:point,mouseButton:.left)?.post(tap:.cghidEventTap)
                }
                renewDrag()
                return
            }
            if kind == "wheel", let id = frame.window, frame.pinned != nil,
               bounds.contains(pointer), NSWorkspace.shared.frontmostApplication?.processIdentifier == frame.pid,
               NSWindow.windowNumber(at: NSPoint(x: pointer.x, y: CGDisplayBounds(CGMainDisplayID()).maxY - pointer.y),
                                     belowWindowWithWindowNumber: 0) == Int(id) {
                // Already verified the live geometry, title and recipient above.
                try postPadWheel(pointer, dx: Int(dx), dy: Int(dy))
                return
            }
            let resolved:Gesture
            if kind=="move", frame.pinned != nil, let window=frame.window {
                try moveWindowPointer(ex,ey,bounds:bounds,window:window)
                return
            }
            if kind=="move" {resolved = .pointerMove(ex,ey)}
            else {
                guard bounds.contains(pointer) else {throw LinkError("请先将指针移入目标窗口。")}
                switch kind {
                case "click":resolved = .click(x,y)
                case "secondary":resolved = .secondaryClick(x,y)
                case "double":resolved = .padDouble(x,y)
                case "drag":resolved = .padDrag(x,y,ex,ey)
                case "wheel":resolved = .padWheel(x,y,Int(dx),Int(dy))
                default:throw LinkError("无效手势。")
                }
            }
            try await perform(resolved,on:frame)
            return
        }
        if case .pointerMove(let x,let y) = gesture, frame.pinned != nil, let id=frame.window {
            guard let live=try? geometry(id,pid:frame.pid),live.0.size==frame.bounds.size,
                  live.1==frame.windowTitle else{return}
            try moveWindowPointer(x,y,bounds:live.0,window:id)
            return
        }
        if case .pointerMove(let x,let y) = gesture, frame.pinned == nil {
            try await movePointer(x,y,bounds:frame.bounds,frame:frame)
            return
        }
        // A Space gesture operates the visible desktop. Do not raise a pinned
        // app first: doing so during Mission Control can undo the previous swipe.
        let pointing: Bool
        switch gesture { case .manualKey, .manualText: pointing = false; default: pointing = true }
        var hitBounds:CGRect?
        if frame.pinned != nil,let id=frame.window {
            let xy:(Double,Double)?
            switch gesture {
            case .click(let x,let y),.secondaryClick(let x,let y),.padDouble(let x,let y),.padWheel(let x,let y,_,_),.scrollPixels(let x,let y,_),.scroll(let x,let y,_):xy=(x,y)
            default:xy=nil
            }
            if let xy {
                let (b,title)=try geometry(id,pid:frame.pid)
                guard b.size==frame.bounds.size,title==frame.windowTitle else {throw LinkError("窗口已变化，请刷新画面。")}
                let point=try location(xy.0,xy.1,b)
                let appKitPoint = NSPoint(x: point.x, y: CGDisplayBounds(CGMainDisplayID()).maxY - point.y)
                let isWheel: Bool
                switch gesture {
                case .scrollPixels, .padWheel: isWheel = true
                default: isWheel = false
                }
                if isWheel,
                   NSWorkspace.shared.frontmostApplication?.processIdentifier == frame.pid,
                   NSWindow.windowNumber(at: appKitPoint, belowWindowWithWindowNumber: 0) == Int(id) {
                    hitBounds = b
                } else if !isWheel,let top=windows(at:point).first,top[kCGWindowNumber as String] as? UInt32 == id,
                   top[kCGWindowOwnerPID as String] as? pid_t == frame.pid {hitBounds=b}
            }
        }
        let bounds:CGRect
        if let hitBounds {bounds=hitBounds}
        else {bounds = frame.pinned == nil ? frame.bounds : try await prepare(frame, needsCoordinates: pointing)}
        if frame.pinned == nil {
            guard bounds == CGDisplayBounds(frame.display) else {throw LinkError("显示器已变化，请重新点按。")}
        }
        switch gesture {
        case .padRelative: throw LinkError("无效手势。")
        case .pointerMove(let x, let y):
            try await movePointer(x,y,bounds:bounds,frame:frame)
        case .manualKey, .manualText:
            let now=context()
            guard frame.pid > 0, now.pid == frame.pid, now.window == frame.window else { throw LinkError("前台窗口已切换，请确认画面后再发送。") }
            if case .manualKey(let name) = gesture {
                let keys:[String:CGKeyCode]=["a":0,"b":11,"c":8,"d":2,"e":14,"f":3,"g":5,"h":4,"i":34,"j":38,"k":40,"l":37,"m":46,"n":45,"o":31,"p":35,"q":12,"r":15,"s":1,"t":17,"u":32,"v":9,"w":13,"x":7,"y":16,"z":6,"1":18,"2":19,"3":20,"4":21,"5":23,"6":22,"7":26,"8":28,"9":25,"0":29,"-":27,"=":24,"[":33,"]":30,"\\":42,";":41,"'":39,",":43,".":47,"/":44,"`":50,"F1":122,"F2":120,"F3":99,"F4":118,"F5":96,"F6":97,"F7":98,"F8":100,"F9":101,"F10":109,"F11":103,"F12":111,"←":123,"→":124,"↑":126,"↓":125,"⌫":51,"↩":36,"Esc":53,"Tab":48,"space":49,"Home":115,"End":119,"PageUp":116,"PageDown":121,"Del":117,"Insert":114,"CapsLock":57,"NumLock":71,
                    "F13":105,"F14":107,"F15":113,"F16":106,"F17":64,"F18":79,"F19":80,"F20":90,
                    "Numpad0":82,"Numpad1":83,"Numpad2":84,"Numpad3":85,"Numpad4":86,"Numpad5":87,"Numpad6":88,"Numpad7":89,
                    "Numpad8":91,"Numpad9":92,"NumpadEnter":76,"NumpadDecimal":65,"NumpadAdd":69,"NumpadSubtract":78,"NumpadMultiply":67,"NumpadDivide":75,"NumpadEqual":81]
                let parts=(name == "inputSource" ? "⌃|space" : name).components(separatedBy:"|")
                let modifiers:[String:CGEventFlags]=["⌘":.maskCommand,"Win":.maskCommand,"⌥":.maskAlternate,"⌃":.maskControl,"⇧":.maskShift]
                guard let last=parts.last,let code=keys[last],parts.dropLast().allSatisfy({modifiers[$0] != nil}) else {throw LinkError("无效手势。")}
                try key(code,flags:parts.dropLast().reduce(CGEventFlags()){ $0.union(modifiers[$1]!) },pid:frame.pid,systemInput:true)
            } else if case .manualText(let text) = gesture {
                guard !text.isEmpty, text.utf8.count <= 4096, !text.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else {throw LinkError("文字长度无效。")}
                for scalar in text.unicodeScalars {
                    let units = Array(String(scalar).utf16)
                    for down in [true,false] {
                        guard let event = CGEvent(keyboardEventSource:nil,virtualKey:0,keyDown:down) else {throw LinkError("无法生成键盘事件。")}
                        event.keyboardSetUnicodeString(stringLength:units.count,unicodeString:units)
                        event.postToPid(frame.pid)
                    }
                }
            }
        case .padDrag(let x,let y,let ex,let ey):
            let start=try location(x,y,bounds), end=try location(ex,ey,bounds)
            var last=start
            try await verifyPoint(start,frame:frame)
            guard let down=CGEvent(mouseEventSource:nil,mouseType:.leftMouseDown,mouseCursorPosition:start,mouseButton:.left),
                  let up=CGEvent(mouseEventSource:nil,mouseType:.leftMouseUp,mouseCursorPosition:start,mouseButton:.left) else {throw LinkError("无法生成点按事件。")}
            down.post(tap:.cghidEventTap)
            defer {up.location=last;up.post(tap:.cghidEventTap)}
            for i in 1...12 {
                try await Task.sleep(for:.milliseconds(8))
                let t=CGFloat(i)/12, p=CGPoint(x:start.x+(end.x-start.x)*t,y:start.y+(end.y-start.y)*t)
                try await verifyPoint(p,frame:frame)
                last=p;CGEvent(mouseEventSource:nil,mouseType:.leftMouseDragged,mouseCursorPosition:p,mouseButton:.left)?.post(tap:.cghidEventTap)
            }
        case .padDouble(let x,let y):
            let point=try location(x,y,bounds)
            for n in 1...2 {
                try await verifyPoint(point,frame:frame)
                for k in [CGEventType.leftMouseDown,.leftMouseUp] {
                    let e=CGEvent(mouseEventSource:nil,mouseType:k,mouseCursorPosition:point,mouseButton:.left)
                    e?.setIntegerValueField(.mouseEventClickState,value:Int64(n));e?.post(tap:.cghidEventTap)
                }
            }
        case .secondaryClick(let x,let y):
            let point=try location(x,y,bounds)
            try await verifyPoint(point,frame:frame)
            for kind in [CGEventType.rightMouseDown,.rightMouseUp] {
                CGEvent(mouseEventSource:nil,mouseType:kind,mouseCursorPosition:point,mouseButton:.right)?.post(tap:.cghidEventTap)
            }
        case .padWheel(let x,let y,let dx,let dy):
            let point=try location(x,y,bounds)
            if hitBounds == nil {try await verifyPoint(point,frame:frame)}
            try postPadWheel(point, dx: dx, dy: dy)
        case .click(let x, let y):
            let point = try location(x, y, bounds)
            // The focused AX window may already be correct while an ordinary
            // document is still physically in front during app activation.
            if hitBounds == nil, let id = frame.window, frame.pinned != nil {
                let stack = windows(at: point)
                if let index = stack.firstIndex(where: { $0[kCGWindowNumber as String] as? UInt32 == id }), index > 0,
                   stack[..<index].allSatisfy({ $0[kCGWindowLayer as String] as? Int == 0 }) {
                    let raised = try await prepare(frame, forceRaise:true)
                    guard raised == bounds else {throw LinkError("窗口已移动，请在新画面中点选。")}
                    for _ in 0..<6 {
                        if windows(at:point).first?[kCGWindowNumber as String] as? UInt32 == id {break}
                        try await Task.sleep(for:.milliseconds(20))
                    }
                }
            }
            try await click(point,in:frame)
        case .scroll(let x, let y, let delta):
            guard (-10...10).contains(delta) else { throw LinkError("滚动参数无效。") }
            let point = try location(x,y,bounds)
            try await verifyPoint(point,frame:frame)
            try Task.checkCancellation()
            try postScroll(at:point,frame:frame,bounds:bounds,amount:delta,pixels:false)
        case .scrollPixels(let x, let y, let fraction):
            guard (-12_000...12_000).contains(fraction) else { throw LinkError("滚动距离无效。") }
            let point = try location(x, y, bounds)
            // The compositor already identified the recipient at this point.
            // Only the fallback may have raised a window or suspended for an overlay.
            if hitBounds == nil {
                try await verifyPoint(point, frame: frame)
            }
            let distance = Int((Double(fraction) * bounds.height / 10_000).rounded())
            try Task.checkCancellation()
            guard frame.pinned == nil || (hitBounds != nil && NSWorkspace.shared.frontmostApplication?.processIdentifier == frame.pid) || context().window == frame.window else {throw LinkError("当前窗口已切换。")}
            guard distance != 0 else {return}
            try postScroll(at:point,frame:frame,bounds:bounds,amount:distance,pixels:true)
        }
    }
}

// Bound encoded bytes independently of the number of captured frames.
struct CaptureFrameBudget {
    // Leave capture headroom for 60 Hz sources. No synthetic refreshes.
    static let relayFPS = 72
    static let relayGOP = 6
    static let relayHistorySeconds = relayGOP + 1
    static let maxUnit = WindowVideoSample.maxUnitBytes
    static let jpegLimit = 1_400_000
    static func history(video: Bool, mediaTrack: Bool) -> Int {
        guard video else { return jpegLimit }
        return mediaTrack ? 2_500_000 : 1_800_000
    }

    static func dimensions(_ bounds: CGSize, density: CGFloat, settings: PictureSettings,
                           normal: CGFloat) -> (width: Int, height: Int) {
        let long = max(bounds.width, bounds.height)
        let short = min(bounds.width, bounds.height)
        guard short > 0 else { return (2, 2) }
        var scale = settings.maxEdge(normal) / long
        // Keep all 1080 lines on wide displays. Never enlarge a small source
        // or override a lower resolution selected by the viewer.
        if settings.quality == .auto && settings.edge == 0 {
            scale = min(3840 / long, max(scale, 1080 / short))
        }
        scale = min(density, scale)
        func even(_ side: CGFloat) -> Int { max(2, Int(side * scale + 1e-7) / 2 * 2) }
        return (even(bounds.width), even(bounds.height))
    }
}

// Only the serial producer calls this. A picture-loss request may follow
// joining a stream, so a single request must not lower text quality.
struct DirectVideoBudget {
    private var lastRefresh = -Double.infinity
    private var changed = -Double.infinity
    private var current: Int?
    mutating func rate(compact: Bool, refresh: Bool, now: Double, manualRate:Int?=nil, oversized:Bool=false) -> Int? {
        let maximum = manualRate ?? (compact ? 4_200_000 : 6_000_000)
        let minimum = manualRate == nil ? (compact ? 700_000 : 1_800_000) : 4_000_000
        if oversized {
            current=max(minimum,(current ?? maximum)/2)
            lastRefresh=now
            changed=now
        } else if refresh {
            if now - lastRefresh < 2 && now - changed >= 1 {
                current = max(minimum, (current ?? maximum) * 3 / 4)
                changed = now
            }
            lastRefresh = now
        } else if let rate = current, rate < maximum, now - lastRefresh >= 4, now - changed >= 2 {
            current = min(maximum, rate + maximum / 8)
            changed = now
        }
        return current
    }
}

// Direct and relay streams keep at most one raw source buffer per active capture.
// Keep a short refresh interval on direct paths for input, handover and loss detection.
// Compare NV12 before encoding. Dropping an encoded reference would break the next P-frame.
struct VideoPictureGate {
    // One second at 150% of the target bit rate, expressed in bytes.
    static func burstBytes(_ bitsPerSecond: Int) -> Int { bitsPerSecond * 3 / 16 }

    static func needsKeyframe(economy: Bool, gap: Double, age: Double, refresh: Bool,
                              relay: Bool = false, repeated: Bool = false) -> Bool {
        let interval = economy ? (relay ? Double(CaptureFrameBudget.relayGOP) : 1.5) : 0.45
        // A deliberate idle renewal isn't a capture interruption. Still
        // honor every explicit decoder reset and the periodic sync limit.
        let interrupted = !(relay && economy && repeated) && gap > (economy ? 1.5 : 0.25)
        return refresh || interrupted || age >= interval
    }

    private var previous: CVPixelBuffer?
    private var sentAt = -Double.infinity
    private(set) var repeated = false

    // Only used when the native stream falls silent. Manual quality modes
    // don't normally keep a reference, so remember one just for this gap.
    mutating func unchangedDuringGap(_ buffer: CVPixelBuffer, automatic: Bool) -> Bool {
        defer { if !automatic { previous = buffer } }
        return previous.map { Self.equal($0, buffer) } ?? false
    }

    mutating func accepts(_ buffer: CVPixelBuffer, now: Double, refresh: Bool, direct: Bool = false) -> Bool {
        repeated = false
        if !refresh, now >= sentAt, let previous {
            let elapsed = now - sentAt
            // Keep the relay's original idle renewal. A direct receiver also
            // needs regular fresh samples while a link is being handed over.
            if Self.equal(previous, buffer) {
                guard elapsed >= (direct ? 0.1 : 1.5) else { return false }
                repeated = true
            }
        }
        previous = buffer
        sentAt = now
        return true
    }

    private static func equal(_ a: CVPixelBuffer, _ b: CVPixelBuffer) -> Bool {
        guard a !== b, CVPixelBufferGetPlaneCount(a)==2, CVPixelBufferGetPlaneCount(b)==2,
              CVPixelBufferGetPixelFormatType(a)==kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange,
              CVPixelBufferGetPixelFormatType(a)==CVPixelBufferGetPixelFormatType(b),
              CVPixelBufferLockBaseAddress(a,.readOnly)==kCVReturnSuccess else {return false}
        defer {CVPixelBufferUnlockBaseAddress(a,.readOnly)}
        guard CVPixelBufferLockBaseAddress(b,.readOnly)==kCVReturnSuccess else {return false}
        defer {CVPixelBufferUnlockBaseAddress(b,.readOnly)}
        for plane in 0..<2 {
            let height=CVPixelBufferGetHeightOfPlane(a,plane)
            let width=CVPixelBufferGetWidthOfPlane(a,plane)
            let bytes=width*(plane==0 ? 1 : 2)
            let strideA=CVPixelBufferGetBytesPerRowOfPlane(a,plane)
            let strideB=CVPixelBufferGetBytesPerRowOfPlane(b,plane)
            guard width==CVPixelBufferGetWidthOfPlane(b,plane),height==CVPixelBufferGetHeightOfPlane(b,plane),
                  bytes>0,height>0,bytes<=strideA,bytes<=strideB,
                  let left=CVPixelBufferGetBaseAddressOfPlane(a,plane),
                  let right=CVPixelBufferGetBaseAddressOfPlane(b,plane) else {return false}
            if strideA == bytes, strideB == bytes {
                if memcmp(left, right, bytes * height) != 0 { return false }
            } else {
                for row in 0..<height {
                    if memcmp(left.advanced(by:row*strideA),right.advanced(by:row*strideB),bytes) != 0 {return false}
                }
            }
        }
        return true
    }
}

// Capture queue only. A viewer waiting for new video supplies the clock.
// No extra polling while the screen is quiet or nobody is reading.
struct VideoGapRecovery {
    private(set) var generation: UInt64 = 0
    private var lastLive = -Double.infinity
    private var lastChange = -Double.infinity
    private var consecutive = 0
    private var openingActive = false
    private var attempts = 0
    private var recent = [Double]()

    mutating func live(at now: Double) {
        generation &+= 1
        openingActive = false
        lastLive = now
        attempts = 0
    }

    mutating func changed(at now: Double) {
        consecutive = now - lastChange < 0.095 ? min(3, consecutive + 1) : 1
        lastChange = now
    }

    mutating func supplemental() {
        openingActive = generation == 0
    }

    mutating func quiet() {
        openingActive = false
        consecutive = 0
        lastChange = -.infinity
    }

    mutating func reserve(at now: Double, needsFirst: Bool, refresh: Bool) -> UInt64? {
        let moving = consecutive >= 3 && now - lastChange < 1.65
        // A supplementary picture can arrive before the very first stream
        // callback. Continue only until a still repeats or the stream resumes.
        let bridging = openingActive && !needsFirst
        guard now - lastLive >= 0.125, attempts < 5,
              moving || bridging || (attempts < 2 && (needsFirst || refresh)),
              now - (recent.last ?? -.infinity) >= 0.125 else { return nil }
        recent.removeAll { now - $0 >= 6 }
        guard recent.count < 8 else { return nil }
        recent.append(now)
        attempts += 1
        return generation
    }
}

private final class ReadingStream: NSObject, SCStreamOutput {
    struct Sample {
        let id = UUID()
        let bytes: Data
        var headers: [Data]? = nil
        let time: Double
    }
    let id: String
    let bounds: CGRect
    // Preview metadata is sampled independently of input hit-testing.
    @MainActor private var metadata: (time: Double, bounds: CGRect, title: String)?
    @MainActor func windowMetadata(_ read: () throws -> (CGRect, String)) rethrows -> (CGRect, String) {
        let now = ProcessInfo.processInfo.systemUptime
        if let metadata, now - metadata.time < 0.1 {
            return (metadata.bounds, metadata.title)
        }
        let (bounds, title) = try read()
        metadata = (now, bounds, title)
        return (bounds, title)
    }
    let title: String
    let settings = PeerCapture.picture
    let quality = PeerCapture.quality
    let prioritizeFrames = PeerCapture.prioritizeFrames
    let compactVideo = PeerCapture.compactVideo
    let mediaTrack = PeerCapture.mediaTrack
    let relayed = PeerCapture.relayBitrate != nil
    private var pictureGate = VideoPictureGate()
    private let idleDirect: Bool
    let detailed = PeerCapture.detailed
    let video: Bool
    func matches(_ id: String, video: Bool) -> Bool {
        self.id == id && self.video == video && detailed == PeerCapture.detailed &&
        relayed == (PeerCapture.relayBitrate != nil) && mediaTrack == PeerCapture.mediaTrack &&
        prioritizeFrames == PeerCapture.prioritizeFrames &&
        compactVideo == PeerCapture.compactVideo && quality == PeerCapture.quality && settings == PeerCapture.picture
    }
    private let codec: VTCompressionSession?
    private let stream: SCStream
    private let captureQueue = DispatchQueue(label:"spark-sharkode.reading.frames", qos:.userInitiated)
    private let sourceFilter: SCContentFilter
    private let captureConfig: SCStreamConfiguration
    @MainActor private var activating: Task<Void, Never>?
    @MainActor private var stillRequest: Task<Void, Never>?
    @MainActor private var takingPicture = false
    private var recoveryState = VideoGapRecovery() // captureQueue only
    private var activation: AsyncThrowingStream<Void, Error>.Continuation? // lock
    @MainActor private(set) var activationError: Error?
    private var openingCancelled = false // lock
    private var firstStillPTS: Double? // captureQueue only
    private lazy var context = CIContext(options: [.cacheIntermediates: false])
    private let colorSpace = CGColorSpace(name: CGColorSpace.sRGB)!
    private let lock = NSLock()
    private var history: [Sample] = []
    private var historyBytes=0
    private var needsIndependentFrame=false
    private var oversizedUnit=false
    private let historyLimit:Int
    private var listeners=[UUID:AsyncStream<Void>.Continuation]()
    private var joiners=[UUID:AsyncStream<Void>.Continuation]()
    private let targetFPS: Int32
    private var lastVideoPTS = -Double.infinity
    private var hostOffset: Double?
    private var lastSubmitted = -Double.infinity // accessed only on the sample handler queue

    private var refreshRequested=false
    private var lastBacklogRepair = -Double.infinity // protected by lock
    private var lastKeyframe = -Double.infinity
    private var appliedRate: Int?
    private var directBudget = DirectVideoBudget()

    init(id: String, filter: SCContentFilter, bounds: CGRect, title: String, video: Bool) throws {
        self.video = video
        self.id = id
        self.bounds = bounds
        self.title = title
        // WindowServer bounds use a top-left origin. Match the display by the
        // largest overlap, including windows straddling two monitors.
        let displays = NSScreen.screens.compactMap { screen -> (CGFloat, Int)? in
            guard let id = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else { return nil }
            let overlap = CGDisplayBounds(id.uint32Value).intersection(bounds)
            guard !overlap.isNull else { return nil }
            return (overlap.width * overlap.height, screen.maximumFramesPerSecond)
        }
        let compactVideo = PeerCapture.compactVideo
        // Capture at display cadence. A 30 Hz request can slip to 20 Hz when
        // ScreenCaptureKit coalesces slightly early callbacks.
        let fast = video && PeerCapture.prioritizeFrames
        let automaticRelay = video && compactVideo && PeerCapture.relayBitrate != nil && PeerCapture.quality == .auto && !fast
        let displayFPS = min(120, max(60, displays.max(by: { $0.0 < $1.0 })?.1 ?? 60))
        let defaultFPS = automaticRelay ? CaptureFrameBudget.relayFPS : (fast || compactVideo ? 60 : displayFPS)
        let fps = settings.fps == 0 ? defaultFPS : settings.fps
        targetFPS = Int32(fps)
        let config = SCStreamConfiguration()
        let mode = PeerCapture.quality
        historyLimit = CaptureFrameBudget.history(video: video, mediaTrack: PeerCapture.mediaTrack)
        let size = CaptureFrameBudget.dimensions(bounds.size, density: CGFloat(filter.pointPixelScale),
            settings: settings, normal: PeerCapture.detailed ? 2560 : 1920)
        config.width = size.width
        config.height = size.height
        config.ignoreShadowsSingleWindow = true
        config.ignoreGlobalClipSingleWindow = true
        config.minimumFrameInterval = CMTime(value: 1, timescale: video ? targetFPS : min(30, targetFPS))
        config.pixelFormat = video ? kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange : kCVPixelFormatType_32BGRA
        // Keep SDR conversion stable when WindowServer adds/removes the opaque panels.
        let displayVideo = video && (id == "$main-display" || id.hasPrefix("$display-"))
        if displayVideo {
            config.colorSpaceName = CGColorSpace.sRGB
            config.colorMatrix = CGDisplayStream.yCbCrMatrix_ITU_R_709_2
        }
        config.queueDepth = video ? 5 : 3
        if video {
            // Deduplicate only ordinary automatic direct video. Other modes
            // have independent limits, especially manual original quality.
            let allowIdle = PeerCapture.mediaTrack && PeerCapture.relayBitrate == nil &&
                mode == .auto && !compactVideo && !fast && !PeerCapture.detailed
            let directRate = PeerCapture.detailed ? 8_000_000 : 6_000_000
            let initialRate = PeerCapture.relayBitrate ?? settings.bitrate(directRate)
            var capped = false
            func makeEncoder(lowLatency: Bool) -> VTCompressionSession? {
                var session: VTCompressionSession?
                let options = lowLatency ? [kVTVideoEncoderSpecification_EnableLowLatencyRateControl: true] as CFDictionary : nil
                let status = VTCompressionSessionCreate(allocator: nil, width: Int32(config.width), height: Int32(config.height),
                    codecType: kCMVideoCodecType_H264, encoderSpecification: options, imageBufferAttributes: nil,
                    compressedDataAllocator: nil, outputCallback: nil, refcon: nil, compressionSessionOut: &session)
                guard status == noErr, let session else { return nil }
                if displayVideo {
                    VTSessionSetProperty(session, key:kVTCompressionPropertyKey_YCbCrMatrix, value:kCMFormatDescriptionYCbCrMatrix_ITU_R_709_2)
                }
                var properties: [CFString: Any] = [kVTCompressionPropertyKey_RealTime: true, kVTCompressionPropertyKey_AllowFrameReordering: false,
                    kVTCompressionPropertyKey_ProfileLevel: lowLatency && !PeerCapture.mediaTrack ? kVTProfileLevel_H264_ConstrainedHigh_AutoLevel : kVTProfileLevel_H264_Main_AutoLevel,
                    kVTCompressionPropertyKey_ExpectedFrameRate: fps,
                    kVTCompressionPropertyKey_AverageBitRate: initialRate]
                if compactVideo {
                    properties[kVTCompressionPropertyKey_DataRateLimits] = [initialRate / 5, 1]
                }
                guard VTSessionSetProperties(session, propertyDictionary: properties as CFDictionary) == noErr else {
                    VTCompressionSessionInvalidate(session)
                    return nil
                }
                if compactVideo && PeerCapture.relayBitrate != nil && mode == .auto {
                    // We request IDRs on the capture clock. An encoder with a
                    // shorter default GOP can insert a redundant keyframe
                    // between requests. Leave one second of headroom. These
                    // hints are optional on drivers with a fixed cadence.
                    VTSessionSetProperty(session, key: kVTCompressionPropertyKey_MaxKeyFrameInterval,
                                         value: NSNumber(value: fps * CaptureFrameBudget.relayHistorySeconds))
                    VTSessionSetProperty(session, key: kVTCompressionPropertyKey_MaxKeyFrameIntervalDuration,
                                         value: NSNumber(value: CaptureFrameBudget.relayHistorySeconds))
                }
                // Without a short rate window the encoder can spend all the
                // idle credit in the first scroll. Keep the real capture PTS.
                if allowIdle {
                    let limits = [VideoPictureGate.burstBytes(initialRate), 1] as CFArray
                    capped = VTSessionSetProperty(session,key:kVTCompressionPropertyKey_DataRateLimits,value:limits) == noErr
                }
                guard VTCompressionSessionPrepareToEncodeFrames(session) == noErr else {
                    VTCompressionSessionInvalidate(session)
                    return nil
                }
                return session
            }
            guard let session = makeEncoder(lowLatency: false) ?? makeEncoder(lowLatency: true) else { throw LinkError("视频编码器未就绪。") }
            codec = session
            appliedRate = initialRate
            idleDirect = capped
        } else { codec = nil; idleDirect = false }
        sourceFilter = filter
        captureConfig = config
        stream = SCStream(filter: filter, configuration: config, delegate: nil)
        super.init()
        try stream.addStreamOutput(self, type: .screen, sampleHandlerQueue:captureQueue)
    }

    deinit { if let codec { VTCompressionSessionInvalidate(codec) } }

    @MainActor func expired(after time:Double) -> Bool {
        hasVideo && ProcessInfo.processInfo.systemUptime - time > (activating == nil ? 2 : 6)
    }

    @MainActor func cancelOpening() {
        let signal = lock.withLock {
            openingCancelled = true
            defer { activation = nil }
            return activation
        }
        stillRequest?.cancel()
        activating?.cancel()
        signal?.finish(throwing:CancellationError())
    }

    // ScreenCaptureKit can take seconds to activate under pressure. Race its
    // completion against a bounded sequence of pictures of the exact same source.
    // Never reuse a video stream across selections.
    @MainActor func start() async throws {
        try Task.checkCancellation()
        guard video, mediaTrack, !relayed else { try await stream.startCapture(); return }
        let (ready, signal) = AsyncThrowingStream<Void, Error>.makeStream()
        try lock.withLock {
            guard !openingCancelled else { throw CancellationError() }
            activation = signal
        }
        activating = Task { [weak self, stream] in
            defer {
                self?.stillRequest?.cancel()
                self?.stillRequest = nil
                self?.activating = nil
            }
            do {
                try Task.checkCancellation()
                try await stream.startCapture()
                signal.finish()
            } catch {
                self?.activationError = error
                signal.finish(throwing:error)
            }
        }
        stillRequest = Task { [weak self] in
            do {
                try await Task.sleep(for:.milliseconds(350))
                // A single still leaves controls frozen on a slow launch.
                // Serialize samples, stop at the first live frame and bound
                // both their number and the time spent on them.
                let deadline = ContinuousClock.now + .seconds(5)
                for n in 0..<20 {
                    guard ContinuousClock.now < deadline else { return }
                    guard let self, self.activating != nil else { return }
                    if n == 0 && self.hasVideo { return }
                    switch try await self.requestPicture() {
                    case .finished: return
                    // Expired requests already spent at least 500 ms in
                    // flight. Don't add a second delay to the next retry.
                    case .expired: continue
                    case .submitted: try await Task.sleep(for:.milliseconds(210))
                    }
                }
            } catch { /* The live capture is authoritative. */ }
        }
        defer { lock.withLock { activation = nil } }
        for try await _ in ready {}
        try Task.checkCancellation()
        guard !lock.withLock({ openingCancelled }) else { throw CancellationError() }
        if let activationError { throw activationError }
    }

    private enum OpeningPicture { case finished, expired, submitted }

    // Never make video reads (or a new selection) wait for a still request.
    // The same capture queue validates the generation before and after capture.
    @MainActor private func repairSilence() {
        guard !Task.isCancelled, activating == nil, stillRequest == nil, !takingPicture,
              activationError == nil, !lock.withLock({ openingCancelled }) else { return }
        stillRequest = Task { [weak self] in
            guard let self else { return }
            defer { self.stillRequest = nil }
            let token: UInt64? = await withCheckedContinuation { result in
                self.captureQueue.async(execute: DispatchWorkItem {
                    let state = self.lock.withLock {
                        (cancelled: self.openingCancelled, needsFirst: self.history.isEmpty, refresh: self.refreshRequested)
                    }
                    let reservation = state.cancelled ? nil : self.recoveryState.reserve(
                        at: ProcessInfo.processInfo.systemUptime, needsFirst: state.needsFirst, refresh: state.refresh)
                    result.resume(returning: reservation)
                })
            }
            guard let token, !Task.isCancelled else { return }
            _ = try? await self.requestPicture(recovery: token)
        }
    }

    @MainActor private func requestPicture(recovery: UInt64? = nil) async throws -> OpeningPicture {
        try Task.checkCancellation()
        guard !takingPicture, !lock.withLock({ openingCancelled }) else { return .finished }
        takingPicture = true
        defer { takingPicture = false }
        let requested = ProcessInfo.processInfo.systemUptime
        let image = try await SCScreenshotManager.captureSampleBuffer(
            contentFilter:sourceFilter, configuration:captureConfig)
        guard !Task.isCancelled, image.isValid, let pixels = image.imageBuffer,
              recovery != nil || activating != nil,
              CVPixelBufferGetWidth(pixels) == captureConfig.width,
              CVPixelBufferGetHeight(pixels) == captureConfig.height,
              CVPixelBufferGetPixelFormatType(pixels) == captureConfig.pixelFormat,
              image.presentationTimeStamp.isNumeric else { return .finished }
        // Queue confinement gives the first live sample priority, even when a
        // still was already in flight. Never feed older pixels to the encoder.
        return await withCheckedContinuation { result in
            captureQueue.async(execute: DispatchWorkItem { [weak self] in
                guard let self, !self.lock.withLock({ self.openingCancelled }),
                      recovery != nil || !self.lastSubmitted.isFinite || self.firstStillPTS != nil,
                      image.presentationTimeStamp.seconds > self.lastVideoPTS else {
                    result.resume(returning:.finished)
                    return
                }
                // An expired screenshot does not make subsequent screenshots
                // unusable. Discard the pixels and allow the next bounded try.
                if ProcessInfo.processInfo.systemUptime - requested >= (recovery == nil ? 0.5 : 0.25) {
                    result.resume(returning:.expired)
                    return
                }
                if let recovery {
                    guard self.recoveryState.generation == recovery else {
                        result.resume(returning:.finished)
                        return
                    }
                    if self.pictureGate.unchangedDuringGap(pixels, automatic:self.idleDirect),
                       !self.lock.withLock({ self.refreshRequested || self.history.isEmpty }) {
                        self.recoveryState.quiet()
                        result.resume(returning:.finished)
                        return
                    }
                }
                self.firstStillPTS = image.presentationTimeStamp.seconds
                self.recoveryState.supplemental()
                self.consume(image, pixels)
                result.resume(returning:.submitted)
            })
        }
    }

    @MainActor func stop() async {
        cancelOpening()
        await activating?.value
        try? stream.removeStreamOutput(self, type: .screen)
        try? await stream.stopCapture()
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sample: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .screen, sample.isValid, let buffer = sample.imageBuffer,
              let info = (CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]])?.first,
              info[.status] as? Int == SCFrameStatus.complete.rawValue else { return }
        if let firstStillPTS {
            // A queued sample from before the still must never replace it.
            guard sample.presentationTimeStamp.isNumeric,
                  sample.presentationTimeStamp.seconds > firstStillPTS else { return }
            self.firstStillPTS = nil
            if !idleDirect { pictureGate = VideoPictureGate() }
            // The first live picture must be independently decodable even
            // when its pixels match the opening still and the viewer missed it.
            lock.withLock { refreshRequested = true }
        }
        if mediaTrack && video && !relayed {
            recoveryState.live(at: ProcessInfo.processInfo.systemUptime)
        }
        consume(sample, buffer)
    }

    private func consume(_ sample: CMSampleBuffer, _ buffer: CVPixelBuffer) {
        let now = ProcessInfo.processInfo.systemUptime
        if let codec {
            // A nominal 60 Hz display can deliver just before the 1/60 boundary.
            // Sample with headroom, then cap by capture PTS (not callback arrival).
            let pts=sample.presentationTimeStamp.seconds
            let captured:Double
            if pts.isFinite {
                if pts>lastVideoPTS && pts-lastVideoPTS < 0.75/Double(targetFPS) { return }
                if hostOffset == nil || pts < lastVideoPTS || abs(pts + (hostOffset ?? 0) - now)>0.5 { hostOffset=now-pts }
                captured=min(now,pts+(hostOffset ?? 0));lastVideoPTS=pts
            } else { captured=now }
            let refresh = lock.withLock {
                guard refreshRequested, now-lastKeyframe >= 0.12 else {return false}
                refreshRequested=false
                return true
            }
            if (idleDirect || relayed) && !pictureGate.accepts(buffer, now:now, refresh:refresh, direct:idleDirect) {
                return
            }
            // An idle renewal can use a P-frame. Restore the active GOP as
            // soon as even one visible pixel changes, including chroma.
            let heartbeat = idleDirect && pictureGate.repeated
            if mediaTrack && !relayed && firstStillPTS == nil && !heartbeat {
                recoveryState.changed(at: now)
            }
            let needsKeyframe = (prioritizeFrames && compactVideo && now-lastKeyframe >= 0.20) || VideoPictureGate.needsKeyframe(
                economy: heartbeat || (relayed && compactVideo && quality == .auto),
                gap: now - lastSubmitted, age: now - lastKeyframe, refresh: refresh,
                relay: relayed, repeated: pictureGate.repeated)
            if needsKeyframe { lastKeyframe = now }
            lastSubmitted = now
            let options = needsKeyframe ? [kVTEncodeFrameOptionKey_ForceKeyFrame: true] as CFDictionary : nil
            VTCompressionSessionEncodeFrame(codec, imageBuffer: buffer, presentationTimeStamp: sample.presentationTimeStamp,
                duration: CMTime(value: 1, timescale: targetFPS), frameProperties: options, infoFlagsOut: nil) { [weak self] status, _, output in
                guard status == noErr, let output, let block = output.dataBuffer,
                      let bytes = try? block.dataBytes(), !bytes.isEmpty, let format = output.formatDescription else { return }
                let sync = (CMSampleBufferGetSampleAttachmentsArray(output, createIfNecessary: false) as? [[String: Any]])?.first?[kCMSampleAttachmentKey_NotSync as String] as? Bool != true
                var headers: [Data]?
                if sync {
                    var sets: [Data] = []
                    for index in 0..<2 {
                        var pointer: UnsafePointer<UInt8>?
                        var size = 0
                        guard CMVideoFormatDescriptionGetH264ParameterSetAtIndex(format, parameterSetIndex: index, parameterSetPointerOut: &pointer,
                            parameterSetSizeOut: &size, parameterSetCountOut: nil, nalUnitHeaderLengthOut: nil) == noErr, let pointer else { return }
                        sets.append(Data(bytes: pointer, count: size))
                    }
                    headers = sets
                }
                self?.append(Sample(bytes: bytes, headers: headers, time: captured))
            }
            return
        }
        let quality = CIImageRepresentationOption(rawValue: kCGImageDestinationLossyCompressionQuality as String)
        guard let jpeg = context.jpegRepresentation(of: CIImage(cvPixelBuffer: buffer), colorSpace: colorSpace,
                                                     options: [quality: 0.5]), jpeg.count <= CaptureFrameBudget.jpegLimit else { return }
        append(Sample(bytes: jpeg, time: now))
    }

    private func append(_ sample: Sample) {
        var firstPicture: AsyncThrowingStream<Void, Error>.Continuation?
        let pending=lock.withLock { () -> [AsyncStream<Void>.Continuation] in
            if video {
                let headerBytes=sample.headers?.reduce(0){$0+4+$1.count} ?? 0
                if sample.bytes.count+headerBytes>CaptureFrameBudget.maxUnit {
                    // A P-frame after a rejected access unit is not decodable.
                    needsIndependentFrame=true
                    oversizedUnit=true
                    refreshRequested=true
                    history.removeAll(keepingCapacity:true);historyBytes=0
                    return []
                }
                if needsIndependentFrame && sample.headers == nil {return []}
                needsIndependentFrame=false
            }
            historyBytes += sample.bytes.count
            history.append(sample)
            // Retain a complete GOP for ordered relay batches, including a missed poll.
            let capacity = relayed && compactVideo && quality == .auto
                ? Int(targetFPS) * CaptureFrameBudget.relayHistorySeconds : max(48, Int(targetFPS) * 3 / 4)
            while history.count > (video ? capacity : 6) || historyBytes > historyLimit { historyBytes -= history.removeFirst().bytes.count }
            // A real frame can precede the SCStream start callback. Only a
            // complete, accepted IDR may release the opener early. A stale
            // still, a P-frame or an oversized frame cannot race the callback.
            if sample.headers != nil, !openingCancelled, let signal = activation {
                firstPicture = signal
                activation = nil
            }
            var pending=Array(listeners.values)
            listeners.removeAll()
            if sample.headers != nil && !joiners.isEmpty {
                pending.append(contentsOf:joiners.values)
                joiners.removeAll()
            }
            return pending
        }
        firstPicture?.finish()
        for c in pending { c.finish() }
    }

    // A viewer awaiting an opening repair already waited for a picture.
    // Hand the unchanged state back immediately if feedback can use it.
    // A fresh buffer always wins, and the next normal read still sleeps.
    func emptyBufferWait(after time: Double) -> Duration? {
        if mediaTrack, video, !relayed, PeerCapture.refreshVideo, time > 0,
           ProcessInfo.processInfo.systemUptime - time >= 0.12 {
            return nil
        }
        return .milliseconds(140)
    }

    func nextSamples(after time:Double) async -> [Sample] {
        var budget = PeerCapture.relayBitrate
        let oversized=lock.withLock {let was=oversizedUnit;oversizedUnit=false;return was}
        if !relayed && ((mediaTrack && !detailed) || quality == .original || quality == .hd) {
            let target:Int? = quality == .original ? 16_000_000 : quality == .hd ? 8_000_000 : nil
            budget = directBudget.rate(compact:compactVideo, refresh:PeerCapture.refreshVideo || oversized,
                                       now:ProcessInfo.processInfo.systemUptime,manualRate:target,oversized:oversized)
        }
        if let codec, let rate = budget, appliedRate != rate {
            if VTSessionSetProperty(codec,key:kVTCompressionPropertyKey_AverageBitRate,value:NSNumber(value:rate)) == noErr {
                appliedRate = rate
                let limits = [idleDirect ? VideoPictureGate.burstBytes(rate) : rate/5, 1] as CFArray
                VTSessionSetProperty(codec,key:kVTCompressionPropertyKey_DataRateLimits,value:limits)
            }
        }
        if PeerCapture.refreshVideo { lock.withLock { refreshRequested=true } }
        let existing=samples(after:time)
        // Do not repay a relay stall by replaying hundreds of milliseconds
        // of stale input contexts. For a still-active desktop ask for a sync
        // picture. If no sync arrives, keep the contiguous chain instead.
        if relayed, video, let first = existing.first, let last = existing.last,
           last.time - first.time > 0.18, ProcessInfo.processInfo.systemUptime - last.time < 0.06 {
            return await joinMovingWindow(after: last.time, resumeFrom: time)
        }
        // Joining a moving, already encoded window can otherwise send up to
        // a GOP of history in one burst. Prefer a fresh, independent picture
        // within two or three capture ticks. Keep the complete chain if the
        // desktop went quiet. Never drop a reference from a running viewer.
        if mediaTrack, video, !relayed, time == 0, let first=existing.first,
           let last=existing.last, last.time-first.time >= 0.15,
           (ProcessInfo.processInfo.systemUptime-last.time < 0.06 ||
            ProcessInfo.processInfo.systemUptime-first.time > 0.45) {
            return await joinMovingWindow(after:last.time)
        }
        if !existing.isEmpty {return existing}
        guard let wait = emptyBufferWait(after: time) else {return []}
        let id=UUID(), (events,signal)=AsyncStream<Void>.makeStream()
        lock.withLock {listeners[id]=signal}
        defer {_ = lock.withLock {listeners.removeValue(forKey:id)};signal.finish()}
        let raced=samples(after:time)
        if !raced.isEmpty {return raced}
        let deadline=Task {do {try await Task.sleep(for:wait);signal.finish()} catch {}}
        defer {deadline.cancel()}
        for await _ in events {}
        if Task.isCancelled { return [] }
        let result = samples(after:time)
        if result.isEmpty && video && mediaTrack && !relayed { await repairSilence() }
        return result
    }

    private func joinMovingWindow(after cursor:Double, resumeFrom:Double = 0) async -> [Sample] {
        let id=UUID(), (events,signal)=AsyncStream<Void>.makeStream()
        let shouldWait=lock.withLock {
            guard !history.contains(where:{$0.time>cursor && $0.headers != nil}) else {return false}
            if relayed {
                // A congested relay must not request an expensive new IDR
                // on every read. Decoder-requested recovery is independent.
                let now = ProcessInfo.processInfo.systemUptime
                guard now - lastBacklogRepair >= 1 else { return false }
                lastBacklogRepair = now
            }
            joiners[id]=signal
            refreshRequested=true
            return true
        }
        if shouldWait {
            defer {_ = lock.withLock {joiners.removeValue(forKey:id)};signal.finish()}
            let timeout=Task {
                do {try await Task.sleep(for:.milliseconds(45));signal.finish()} catch {}
            }
            defer {timeout.cancel()}
            for await _ in events {}
        }
        return Task.isCancelled ? [] : samples(after:resumeFrom)
    }

    var hasVideo: Bool { lock.withLock { history.contains { $0.headers != nil } } }

    func samples(after time: Double) -> [Sample] {
        let threshold = max(time, ProcessInfo.processInfo.systemUptime - (video ? 0.65 : 0.3))
        return lock.withLock {
            guard let first = history.firstIndex(where: { $0.time > threshold }) else { return [] }
            guard video else { return Array(history[first...]) }
            if let latestKey = history[first...].lastIndex(where: { $0.headers != nil }) {
                return Array(history[latestKey...])
            }
            // Both push paths retain decoder state. Do not rebuild and map an
            // entire GOP for every new P-frame when the cursor is contiguous.
            if (mediaTrack || relayed), first > 0, history[first-1].time == time {
                return Array(history[first...])
            }
            if relayed {
                // The cursor fell behind retained history. Host.publish drops
                // old timestamps, so replaying a stale IDR cannot repair this.
                refreshRequested = true
                return []
            }
            // Each reply starts at a keyframe so loss or skipped replies never break decoding.
            guard let start = history[...first].lastIndex(where: { $0.headers != nil }) ??
                    history[first...].firstIndex(where: { $0.headers != nil }) else { return [] }
            return Array(history[start...])
        }
    }
}
enum WindowPixels {
    @MainActor
    static func isTransparent(_ window: SCWindow, at point: CGPoint) async throws -> Bool {
        let side = 5
        let local = CGRect(x: floor(point.x - window.frame.minX) - 2,
                           y: floor(point.y - window.frame.minY) - 2, width: CGFloat(side), height: CGFloat(side))
        guard CGRect(origin: .zero, size: window.frame.size).contains(local) else { return false }
        let config = SCStreamConfiguration()
        config.ignoreShadowsSingleWindow = true
        config.ignoreGlobalClipSingleWindow = true
        config.showsCursor = false
        config.shouldBeOpaque = false
        config.backgroundColor = CGColor.clear
        config.sourceRect = local
        config.width = side
        config.height = side
        let image = try await SCScreenshotManager.captureImage(contentFilter: SCContentFilter(desktopIndependentWindow: window),
                                                               configuration: config)
        guard image.width == side, image.height == side else { return false }
        var rgba = [UInt8](repeating: 0, count: side * side * 4)
        let drawn = rgba.withUnsafeMutableBytes { bytes in
            guard let ctx = CGContext(data: bytes.baseAddress, width: side, height: side, bitsPerComponent: 8,
                                      bytesPerRow: side * 4, space: CGColorSpaceCreateDeviceRGB(),
                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue) else { return false }
            ctx.draw(image, in: CGRect(x: 0, y: 0, width: side, height: side))
            return true
        }
        return drawn && stride(from: 3, to: rgba.count, by: 4).allSatisfy { rgba[$0] == 0 }
    }
}
