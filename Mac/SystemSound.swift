import Foundation
import AVFoundation
import ScreenCaptureKit

struct DesktopHello: Encodable {
    let type = "hello"
    let tune = true
    let suspend = true
    let sound:Bool
    let readOnly:Bool
    let clipboard:Bool
}

private struct SoundPacket: Encodable {
    let type = "audio"
    let data:Data
}

// Audio-only output from the system mix. No AVCaptureDevice or input device.
// Keep at most two unsent blocks; the display and input paths have priority.
final class SystemSound: NSObject, SCStreamOutput, @unchecked Sendable {
    private let socket: Transport
    private let queue = DispatchQueue(label:"spark.system-audio",qos:.userInitiated)
    private var stream:SCStream?
    private let pending = DispatchSemaphore(value:2)
    private var block = Data()
    private var partial:Float=0
    private var n=0
    private let lock=NSLock()
    private var stopped=false

    init(_ socket:Transport){self.socket=socket}
    @MainActor func start() async throws {
        let list=try await SCShareableContent.excludingDesktopWindows(true,onScreenWindowsOnly:true)
        try Task.checkCancellation()
        guard let screen=list.displays.first else {throw LinkError("未找到音频源")}
        let filter=SCContentFilter(display:screen,excludingWindows:[])
        let config=SCStreamConfiguration()
        config.width=2;config.height=2
        config.minimumFrameInterval=CMTime(value:1,timescale:1)
        config.capturesAudio=true
        config.excludesCurrentProcessAudio=true
        config.channelCount=1;config.sampleRate=48_000
        let stream=SCStream(filter:filter,configuration:config,delegate:nil)
        try stream.addStreamOutput(self,type:.audio,sampleHandlerQueue:queue)
        self.stream=stream
        try await stream.startCapture()
        if Task.isCancelled {try? await stream.stopCapture()}
    }
    @MainActor func stop() {
        lock.withLock {stopped=true}
        if let stream {Task {try? await stream.stopCapture()}}
        stream=nil
    }
    func stream(_ stream:SCStream,didOutputSampleBuffer sampleBuffer:CMSampleBuffer,of type:SCStreamOutputType) {
        guard type == .audio,!lock.withLock({stopped}),sampleBuffer.isValid,
              let description=sampleBuffer.formatDescription,
              let fmt=CMAudioFormatDescriptionGetStreamBasicDescription(description)?.pointee,
              fmt.mFormatID==kAudioFormatLinearPCM,fmt.mFormatFlags & kAudioFormatFlagIsFloat != 0,
              fmt.mChannelsPerFrame==1,fmt.mBitsPerChannel==32,fmt.mSampleRate==48_000 else {return}
        var list=AudioBufferList()
        var copy:CMBlockBuffer?
        guard CMSampleBufferGetAudioBufferListWithRetainedBlockBuffer(sampleBuffer,bufferListSizeNeededOut:nil,
              bufferListOut:&list,bufferListSize:MemoryLayout<AudioBufferList>.size,blockBufferAllocator:nil,
              blockBufferMemoryAllocator:nil,flags:0,blockBufferOut:&copy) == noErr,let data=list.mBuffers.mData else {return}
        withExtendedLifetime(copy) {
            let samples=UnsafeBufferPointer(start:data.assumingMemoryBound(to:Float.self),count:Int(list.mBuffers.mDataByteSize)/4)
            for value in samples {
                partial += value.isFinite ? max(-1,min(1,value)) : 0
                n+=1
                guard n==3 else {continue}
                let x=partial/3
                n=0;partial=0
                var exp=7
                let signal=Int(min(1,abs(x))*32635)+132
                while exp>0 && (signal & (1<<(exp+7)))==0 {exp-=1}
                let sign=x<0 ? 128 : 0
                block.append(~UInt8(sign | (exp<<4) | ((signal>>(exp+3)) & 15)))
                if block.count==640 {
                    let packet=SoundPacket(data:block);block=Data()
                    if pending.wait(timeout:.now()) == .success {
                        Task { [self] in
                            defer {pending.signal()}
                            guard !lock.withLock({stopped}) else{return}
                            try? await socket.send("aux",json:packet)
                        }
                    }
                }
            }
        }
    }
}
