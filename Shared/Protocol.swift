import Foundation
import VideoToolbox
import CoreImage

struct WindowTarget: Codable, Identifiable, Hashable {
    var isDisplay: Bool { id == "$main-display" || id.hasPrefix("$display-") }
    let id: String
    let app: String
    let title: String
    var outsideCurrentSpace: Bool? = nil
}

struct DesktopFrame: Codable {
    var id: UUID
    let jpeg: Data
    let target: String
    var avcParameterSets: [Data]? = nil
    var avcPayload: Data? = nil
    var sampledAt: Double? = nil
}

enum RemoteQuality: String, Codable, CaseIterable {
    case auto, smooth, hd, original
    var label: String {
        switch self {case .auto: return "自动";case .smooth:return "流畅";case .hd:return "高清";case .original:return "原画"}
    }
}
struct PictureSettings: Codable, Equatable {
    static let rates = [0,10,15,24,30,60]
    static let edges = [0,960,1280,1600,1920,2560,3840]
    var type = "tune"
    var quality = RemoteQuality.auto
    var fps = 0
    var edge = 0
    var codec = "auto"
    var valid: Bool {
        type == "tune" && Self.rates.contains(fps) && Self.edges.contains(edge) && ["auto","jpeg"].contains(codec)
    }
    func maxEdge(_ normal:CGFloat) -> CGFloat {
        if edge != 0 {return CGFloat(edge)}
        switch quality {case .auto:return normal;case .smooth:return 960;case .hd:return 2560;case .original:return 3840}
    }
    func bitrate(_ rate:Int)->Int {
        switch quality {
        case .auto: return rate
        case .smooth: return max(400_000, rate * 2 / 3)
        case .hd: return min(8_000_000, rate * 2)
        case .original: return min(16_000_000, rate * 3)
        }
    }
}

enum PeerCapture {
    @TaskLocal static var picture = PictureSettings()
    @TaskLocal static var quality:RemoteQuality = .auto
    @TaskLocal static var compactVideo = false
    @TaskLocal static var prioritizeFrames = false
    @TaskLocal static var relayBitrate: Int?
    @TaskLocal static var refreshVideo = false
    @TaskLocal static var detailed = false
    @TaskLocal static var mediaTrack = false
}
enum Gesture: Codable {
    case padDrag(Double,Double,Double,Double), padDouble(Double,Double)
    case padWheel(Double,Double,Int,Int), secondaryClick(Double,Double)
    case padRelative(String,Double,Double)
    case pointerMove(Double,Double)
    case manualKey(String), manualText(String)
    case click(Double, Double)
    case scroll(Double, Double, Int)
    case scrollPixels(Double, Double, Int) // signed ten-thousandths of the captured window height
}

struct DesktopAction: Codable {
    let id: UUID
    let instance: UUID
    let frame: UUID
    let gesture: Gesture
}


struct FrameInfo: Codable {
    let id: UUID
    let instance: UUID
    let source: String
    let codec: String
    let sampledAt: Double
    var avcParameterSets: [Data]?
}

struct Receipt: Codable {
    let id: UUID
    var reason: String?
}

struct LinkError: LocalizedError {
    let message: String
    init(_ message: String) { self.message = message }
    var errorDescription: String? { message }
}

// Decode keyframe-prefixed batches off the UI thread. Reference frames may
// already have been shown; they still need decoding for inter-frame prediction.
enum WindowVideoSample {
    // Match the original-quality encoder and the AVCC transport ceiling.
    static let maxEdge: Int32 = 4096
    static let maxUnitBytes = 1_500_000
    static func format(_ sets:[Data]) throws -> CMVideoFormatDescription {
        guard sets.count == 2, sets.allSatisfy({ !$0.isEmpty && $0.count < 4096 }) else { throw LinkError("视频参数无效。") }
        var description: CMVideoFormatDescription?
        let created = sets[0].withUnsafeBytes { sps in sets[1].withUnsafeBytes { pps in
            CMVideoFormatDescriptionCreateFromH264ParameterSets(allocator: nil, parameterSetCount: 2,
                parameterSetPointers: [sps.bindMemory(to: UInt8.self).baseAddress!, pps.bindMemory(to: UInt8.self).baseAddress!],
                parameterSetSizes: sets.map(\.count), nalUnitHeaderLength: 4, formatDescriptionOut: &description)
        } }
        guard created == noErr, let description else { throw LinkError("视频格式无效。") }
        let size = CMVideoFormatDescriptionGetDimensions(description)
        guard size.width > 0, size.height > 0, max(size.width, size.height) <= maxEdge else { throw LinkError("视频尺寸无效。") }
        return description
    }
    static func make(_ bytes:Data, format:CMVideoFormatDescription, captured:Double) throws -> CMSampleBuffer {
        guard !bytes.isEmpty, bytes.count <= maxUnitBytes else {throw LinkError("视频帧不完整。")}
        var block: CMBlockBuffer?
        guard CMBlockBufferCreateWithMemoryBlock(allocator: nil, memoryBlock: nil, blockLength: bytes.count, blockAllocator: nil,
            customBlockSource: nil, offsetToData: 0, dataLength: bytes.count, flags: 0, blockBufferOut: &block) == noErr, let block else {
            throw LinkError("无法读取视频数据。")
        }
        let status = bytes.withUnsafeBytes { raw in
            CMBlockBufferReplaceDataBytes(with: raw.baseAddress!, blockBuffer: block, offsetIntoDestination: 0, dataLength: bytes.count)
        }
        var sample: CMSampleBuffer?
        var size = bytes.count
        var timing = CMSampleTimingInfo(duration: .invalid,
            presentationTimeStamp: CMTime(seconds: captured, preferredTimescale: 60000), decodeTimeStamp: .invalid)
        guard status == noErr, CMSampleBufferCreateReady(allocator: nil, dataBuffer: block, formatDescription: format, sampleCount: 1,
            sampleTimingEntryCount: 1, sampleTimingArray: &timing, sampleSizeEntryCount: 1, sampleSizeArray: &size,
            sampleBufferOut: &sample) == noErr, let sample else { throw LinkError("无法读取视频帧。") }
        return sample
    }
}

actor WindowVideoDecoder {
    private var session: VTDecompressionSession?
    private var format: CMVideoFormatDescription?
    private var parameters: [Data]?
    private let context = CIContext(options: [.cacheIntermediates: false])
    // VideoToolbox invokes the output handler before returning when asynchronous
    // decoding is disabled. The lock also covers the framework's callback thread.
    private final class Output: @unchecked Sendable {
        private let lock = NSLock()
        private var buffer: CVPixelBuffer?
        var pixels: CVPixelBuffer? {
            get { lock.withLock { buffer } }
            set { lock.withLock { buffer = newValue } }
        }
    }

    func decode(_ frame: DesktopFrame, render: Bool) throws -> CGImage? {
        let pixels=try decodePixels(frame)
        guard render else{return nil}
        let image=CIImage(cvPixelBuffer:pixels)
        return context.createCGImage(image,from:image.extent)
    }
    func decodePixels(_ frame: DesktopFrame) throws -> CVPixelBuffer {
        if let sets = frame.avcParameterSets, sets != parameters { try configure(sets) }
        guard let session, let format, let bytes = frame.avcPayload else {
            throw LinkError("视频帧不完整。")
        }
        let sample = try WindowVideoSample.make(bytes, format: format, captured:frame.sampledAt ?? 0)
        let result = Output()
        let decoded = VTDecompressionSessionDecodeFrame(session, sampleBuffer: sample, flags: [], infoFlagsOut: nil) { status, _, pixels, _, _ in
            if status == noErr { result.pixels = pixels }
        }
        guard decoded == noErr, let pixels = result.pixels else { throw LinkError("视频解码暂不可用。") }
        return pixels
    }

    private func configure(_ sets: [Data]) throws {
        let description = try WindowVideoSample.format(sets)
        var next: VTDecompressionSession?
        guard VTDecompressionSessionCreate(allocator: nil, formatDescription: description, decoderSpecification: nil,
            imageBufferAttributes: nil, outputCallback: nil, decompressionSessionOut: &next) == noErr, let next else {
            throw LinkError("视频解码器未就绪。")
        }
        if let session { VTDecompressionSessionInvalidate(session) }
        // Prefer interactive decode latency when the selected decoder supports it.
        VTSessionSetProperty(next, key: kVTDecompressionPropertyKey_RealTime, value: kCFBooleanTrue)
        format = description
        parameters = sets
        session = next
    }
}
