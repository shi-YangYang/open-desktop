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
    private let economyRelay: Bool
    private var pictureGate = VideoPictureGate()
    let detailed = PeerCapture.detailed
    let video: Bool
    func matches(_ id: String, video: Bool) -> Bool {
        self.id == id && self.video == video && detailed == PeerCapture.detailed &&
        prioritizeFrames == PeerCapture.prioritizeFrames &&
        quality == PeerCapture.quality && settings == PeerCapture.picture
    }
    private let codec: VTCompressionSession?
    private let stream: SCStream
    private let captureQueue = DispatchQueue(label:"spark-sharkode.reading.frames", qos:.userInitiated)
    private lazy var context = CIContext(options: [.cacheIntermediates: false])
    private let colorSpace = CGColorSpace(name: CGColorSpace.sRGB)!
    private let lock = NSLock()
    private var history: [Sample] = []
    private var historyBytes=0
    private var needsIndependentFrame=false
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

    init(id: String, filter: SCContentFilter, bounds: CGRect, title: String, video: Bool) throws {
        self.video = video
        self.id = id
        self.bounds = bounds
        self.title = title
        // Capture at display cadence. A 30 Hz request can slip to 20 Hz when
        // ScreenCaptureKit coalesces slightly early callbacks.
        let fast = video && PeerCapture.prioritizeFrames
        let automaticRelay = video && settings.quality == .auto && !fast
        let defaultFPS = automaticRelay ? CaptureFrameBudget.relayFPS : 60
        let fps = settings.fps == 0 ? defaultFPS : settings.fps
        targetFPS = Int32(fps)
        let config = SCStreamConfiguration()
        let mode = PeerCapture.quality
        // A short keyframe interval can cost more than the entire low-data
        // stream on quiet desktops. Keep the encoder and replay window in sync.
        let economy = video && (mode == .auto || mode == .smooth)
        economyRelay = economy
        historyLimit = CaptureFrameBudget.history(video: video)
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
            guard let initialRate = PeerCapture.relayBitrate else { throw CancellationError() }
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
                let properties: [CFString: Any] = [kVTCompressionPropertyKey_RealTime: true, kVTCompressionPropertyKey_AllowFrameReordering: false,
                    kVTCompressionPropertyKey_ProfileLevel: lowLatency ? kVTProfileLevel_H264_ConstrainedHigh_AutoLevel : kVTProfileLevel_H264_Main_AutoLevel,
                    kVTCompressionPropertyKey_ExpectedFrameRate: fps,
                    kVTCompressionPropertyKey_AverageBitRate: initialRate,
                    kVTCompressionPropertyKey_DataRateLimits: [initialRate / 5, 1]]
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
        } else { codec = nil }
        stream = SCStream(filter: filter, configuration: config, delegate: nil)
        super.init()
        try stream.addStreamOutput(self, type: .screen, sampleHandlerQueue:captureQueue)
    }

    deinit { if let codec { VTCompressionSessionInvalidate(codec) } }

    @MainActor func expired(after time:Double) -> Bool {
        hasVideo && ProcessInfo.processInfo.systemUptime - time > 2
    }

    @MainActor func start() async throws {
        try Task.checkCancellation()
        try await stream.startCapture()
    }

    @MainActor func stop() async {
        try? stream.removeStreamOutput(self, type: .screen)
        try? await stream.stopCapture()
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sample: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .screen, sample.isValid, let buffer = sample.imageBuffer,
              let info = (CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]])?.first,
              info[.status] as? Int == SCFrameStatus.complete.rawValue else { return }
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
            guard pictureGate.accepts(buffer, now:now, refresh:refresh) else { return }
            let needsKeyframe = (prioritizeFrames && now-lastKeyframe >= 0.20) || VideoPictureGate.needsKeyframe(
                economy: economyRelay, gap: now - lastSubmitted, age: now - lastKeyframe,
                refresh: refresh, repeated: pictureGate.repeated)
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
        let pending=lock.withLock { () -> [AsyncStream<Void>.Continuation] in
            if video {
                let headerBytes=sample.headers?.reduce(0){$0+4+$1.count} ?? 0
                if sample.bytes.count+headerBytes>CaptureFrameBudget.maxUnit {
                    // A P-frame after a rejected access unit is not decodable.
                    needsIndependentFrame=true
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
            var pending=Array(listeners.values)
            listeners.removeAll()
            if sample.headers != nil && !joiners.isEmpty {
                pending.append(contentsOf:joiners.values)
                joiners.removeAll()
            }
            return pending
        }
        for c in pending { c.finish() }
    }

    func nextSamples(after time:Double) async -> [Sample] {
        if let codec, let rate = PeerCapture.relayBitrate, appliedRate != rate {
            if VTSessionSetProperty(codec,key:kVTCompressionPropertyKey_AverageBitRate,value:NSNumber(value:rate)) == noErr {
                appliedRate = rate
                let limits = [rate/5, 1] as CFArray
                VTSessionSetProperty(codec,key:kVTCompressionPropertyKey_DataRateLimits,value:limits)
            }
        }
        if PeerCapture.refreshVideo { lock.withLock { refreshRequested=true } }
        let existing=samples(after:time)
        // Do not repay a relay stall by replaying hundreds of milliseconds
        // of stale input contexts. For a still-active desktop ask for a sync
        // picture. If no sync arrives, keep the contiguous chain instead.
        if video, let first = existing.first, let last = existing.last,
           last.time - first.time > 0.18, ProcessInfo.processInfo.systemUptime - last.time < 0.06 {
            return await joinMovingWindow(after: last.time, resumeFrom: time)
        }
        if !existing.isEmpty {return existing}
        let id=UUID(), (events,signal)=AsyncStream<Void>.makeStream()
        lock.withLock {listeners[id]=signal}
        defer {_ = lock.withLock {listeners.removeValue(forKey:id)};signal.finish()}
        let raced=samples(after:time)
        if !raced.isEmpty {return raced}
        let deadline=Task {do {try await Task.sleep(for:.milliseconds(140));signal.finish()} catch {}}
        defer {deadline.cancel()}
        for await _ in events {}
        if Task.isCancelled { return [] }
        return samples(after:time)
    }

    private func joinMovingWindow(after cursor:Double, resumeFrom:Double) async -> [Sample] {
        let id=UUID(), (events,signal)=AsyncStream<Void>.makeStream()
        let shouldWait=lock.withLock {
            guard !history.contains(where:{$0.time>cursor && $0.headers != nil}) else {return false}
            // Don't request an expensive IDR on every read under congestion.
            let now = ProcessInfo.processInfo.systemUptime
            guard now - lastBacklogRepair >= 1 else { return false }
            lastBacklogRepair = now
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
            if first > 0, history[first-1].time == time {
                return Array(history[first...])
            }
            // The reader fell behind retained history. Replaying a stale
            // IDR cannot repair this because the host drops old timestamps.
            refreshRequested = true
            return []
        }
    }
}
