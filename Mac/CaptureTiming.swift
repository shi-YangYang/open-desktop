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
    static func history(video: Bool) -> Int {
        guard video else { return jpegLimit }
        return 1_800_000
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

// Compare NV12 before encoding. Dropping an encoded reference would break the next P-frame.
struct VideoPictureGate {
    static func needsKeyframe(economy: Bool, gap: Double, age: Double, refresh: Bool,
                              repeated: Bool) -> Bool {
        let interval = economy ? Double(CaptureFrameBudget.relayGOP) : 0.45
        // A deliberate idle renewal isn't a capture interruption. Still
        // honor every explicit decoder reset and the periodic sync limit.
        let interrupted = !(economy && repeated) && gap > (economy ? 1.5 : 0.25)
        return refresh || interrupted || age >= interval
    }

    private var previous: CVPixelBuffer?
    private var sentAt = -Double.infinity
    private(set) var repeated = false

    mutating func accepts(_ buffer: CVPixelBuffer, now: Double, refresh: Bool) -> Bool {
        repeated = false
        if !refresh, now >= sentAt, let previous {
            let elapsed = now - sentAt
            if Self.equal(previous, buffer) {
                guard elapsed >= 1.5 else { return false }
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
