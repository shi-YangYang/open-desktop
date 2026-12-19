import Foundation
import CoreVideo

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
