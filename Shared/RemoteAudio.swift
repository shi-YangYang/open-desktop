import Foundation
import AVFoundation

struct SoundRequest: Codable {
    var type = "sound"
    var enabled: Bool
    var revoked: Bool?
    var error: String?
}

@MainActor
final class RemoteAudioPlayer {
    private var engine: AVAudioEngine?
    private var node: AVAudioPlayerNode?
    private var slots = DispatchSemaphore(value:4)
    private let format = AVAudioFormat(standardFormatWithSampleRate:16_000,channels:1)!

    func start() throws {
        stop()
        let engine=AVAudioEngine(),node=AVAudioPlayerNode()
        engine.attach(node)
        engine.connect(node,to:engine.mainMixerNode,format:format)
        try engine.start()
        node.play()
        self.engine=engine;self.node=node
    }

    func play(_ block: Data) {
        guard block.count==640,let node,
              let buffer=AVAudioPCMBuffer(pcmFormat:format,frameCapacity:640),
              let samples=buffer.floatChannelData?[0],slots.wait(timeout:.now()) == .success else {return}
        buffer.frameLength=640
        for (i,v) in block.enumerated() {
            let u=Int(~v)
            let level=(((u & 15) * 8 + 132) << ((u>>4) & 7))-132
            samples[i]=Float((u & 128) != 0 ? -level : level)/32768
        }
        let token=slots
        node.scheduleBuffer(buffer,completionCallbackType:.dataPlayedBack){ _ in token.signal() }
    }

    func stop() {
        node?.stop();engine?.stop()
        node=nil;engine=nil
        slots=DispatchSemaphore(value:4)
    }
}
