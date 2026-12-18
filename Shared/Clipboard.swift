import SwiftUI
#if os(macOS)
import AppKit
#else
import UIKit
#endif

struct LocalShare {
    var sound = false
    var clipboard = false
    var files = false
}

struct ShareFields: View {
    @Binding var options: LocalShare
    var rights: DeviceRow.Rights?
    var body: some View {
        if rights?.sound != false {
            Toggle("允许收听系统声音（所有应用，不含麦克风）",isOn:$options.sound)
        }
        if rights?.files != false {
            Toggle("允许传输文件（逐件确认，最大 64 MiB）",isOn:$options.files)
        }
        if rights?.clipboard != false {
            Toggle("允许同步双方新复制的文本",isOn:$options.clipboard)
        }
    }
}

struct ClipMessage: Codable {
    var type: String
    var enabled: Bool?
    var text: String?
    var revoked: Bool?
}

@MainActor
final class ClipboardBridge: ObservableObject {
    private static weak var owner: ClipboardBridge?
    @Published private(set) var available = false
    @Published private(set) var enabled = false
    private var requested = false
    private var host = false
    private weak var link: Transport?
    private var listener: Task<Void,Never>?
    #if os(macOS)
    private var sequence = 0
    #endif

    static func valid(_ value:String) -> Bool {
        !value.isEmpty && value.utf8.count <= 16384 && !value.contains("\0")
            && !value.localizedCaseInsensitiveContains("spark-sharkode://")
    }
    func configure(_ socket:Transport, host:Bool, allowed:Bool) {
        if socket !== link { reset() }
        self.host = host
        link = socket
        available = allowed && socket.allows("clipboard")
        if !available { release() }
    }
    func start() {
        guard !host, available, let link else {return}
        if Self.owner !== self { Self.owner?.stop() }
        Self.owner = self
        requested = true
        Task {try? await link.send("aux",json:ClipMessage(type:"clipState",enabled:true))}
    }
    private func release() {
        if Self.owner === self {Self.owner = nil}
        requested = false
        enabled = false
        listener?.cancel()
        listener = nil
    }
    func reset() {
        release()
        link = nil
        available = false
    }
    func stop() {
        guard (enabled || requested || host), let link else {return}
        if host {available = false}
        release()
        let off = ClipMessage(type:"clipState",enabled:false,revoked:host)
        Task {try? await link.send("aux",json:off)}
    }

    func handle(_ packet: ClipMessage) -> Bool {
        guard packet.type == "clipState" || packet.type == "clipText" else {return false}
        guard let link, available else {return true}
        if packet.type == "clipState" {
            let agree = packet.enabled == true && (host || requested) && (Self.owner == nil || Self.owner === self)
            if agree {
                if !enabled { begin() }
            } else {
                release()
                if !host && packet.revoked == true {available = false}
            }
            if host {
                Task {try? await link.send("aux",json:ClipMessage(type:"clipState",enabled:agree))}
            }
        } else if enabled, Self.owner === self, let value = packet.text, Self.valid(value) {
            #if os(macOS)
            let board = NSPasteboard.general
            board.clearContents()
            board.setString(value,forType:.string)
            sequence = board.changeCount
            #else
            guard UIApplication.shared.applicationState == .active else {return true}
            UIPasteboard.general.setItems([["public.utf8-plain-text":value]],
                options:[.localOnly:true,.expirationDate:Date().addingTimeInterval(120)])
            #endif
        }
        return true
    }

    func sendText(_ value:String) {
        guard Self.owner === self, enabled, let link, Self.valid(value) else {return}
        let message = ClipMessage(type:"clipText",text:value)
        guard let data = try? JSONEncoder().encode(message), data.count < 65000 else {return}
        Task { [weak self] in
            guard self?.enabled == true, self?.link === link else {return}
            try? await link.send("aux",String(decoding:data,as:UTF8.self))
        }
    }

    private func begin() {
        Self.owner = self
        enabled = true
        #if os(macOS)
        // Observe only changes made after both participants consent. Skip
        // temporary, hidden and password-manager pasteboard entries.
        sequence = NSPasteboard.general.changeCount
        listener = Task { [weak self] in
            while !Task.isCancelled {
                do { try await Task.sleep(for:.milliseconds(450)) } catch {return}
                guard let self, self.enabled, Self.owner === self else {return}
                let board = NSPasteboard.general
                let change = board.changeCount
                guard self.sequence != change else {continue}
                self.sequence = change
                let excluded = ["org.nspasteboard.ConcealedType","org.nspasteboard.TransientType",
                                "org.nspasteboard.AutoGeneratedType"]
                guard board.types?.contains(where:{excluded.contains($0.rawValue)}) != true,
                      let value = board.string(forType:.string), board.changeCount == change else {continue}
                self.sendText(value)
            }
        }
        #endif
    }
}

struct ClipboardTools: View {
    @ObservedObject var bridge: ClipboardBridge
    var host = false
    @State private var confirm = false
    var body: some View {
        if bridge.available {
            if host {
                Button(bridge.enabled ? "正在同步剪贴板 · 关闭" : "撤销剪贴板授权") {bridge.stop()}
            } else {
                Button {
                    if bridge.enabled {bridge.stop()} else {confirm = true}
                } label: {
                    Image(systemName:bridge.enabled ? "clipboard.fill" : "clipboard")
                }
                .accessibilityLabel(bridge.enabled ? "停止剪贴板同步" : "开启剪贴板同步")
                .alert("启用本次剪贴板同步？",isPresented:$confirm) {
                    Button("取消",role:.cancel){}
                    Button("开启"){bridge.start()}
                } message: {
                    #if os(macOS)
                    Text("将同步双方新复制的文本，可能包含敏感内容。切换标签后会关闭同步。")
                    #else
                    Text("接收远程文本将替换本机剪贴板。发送时请点「粘贴」。")
                    #endif
                }
                #if os(iOS)
                if bridge.enabled {
                    PasteButton(payloadType:String.self) { items in
                        if let value = items.first { bridge.sendText(value) }
                    }.labelStyle(.iconOnly).accessibilityLabel("粘贴并发送剪贴板内容")
                }
                #endif
            }
        }
    }
}
