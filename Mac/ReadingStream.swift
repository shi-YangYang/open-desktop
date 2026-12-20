import AppKit
import CoreImage
import ScreenCaptureKit
import VideoToolbox

final class ReadingStream: NSObject, SCStreamOutput {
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
    private let economyRelay: Bool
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
        // A short keyframe interval can cost more than the entire low-data
        // stream on quiet desktops. Keep the encoder and replay window in sync.
        let economy = video && compactVideo && PeerCapture.relayBitrate != nil && (mode == .auto || mode == .smooth)
        economyRelay = economy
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
                if economy {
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
            // WKWebView can hold every frame in the initial four-frame relay
            // window with a regular VideoToolbox stream. Request the real-time
            // encoder first so the first picture can be rendered and ACKed.
            guard let session = makeEncoder(lowLatency: true) ?? makeEncoder(lowLatency: false) else { throw LinkError("视频编码器未就绪。") }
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
                economy: heartbeat || economyRelay,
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
            let capacity = economyRelay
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
