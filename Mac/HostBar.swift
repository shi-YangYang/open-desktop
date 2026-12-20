import AppKit
import Combine
import SwiftUI

/// The host, not the selected page or the main window's visibility, owns the
/// indication. Waiting for a pairing request alone does not count as a session.
@MainActor
final class HostBar: ObservableObject {
    private var subscriptions = Set<AnyCancellable>()
    private var panel: HostBarPanel?

    struct State: Decodable { let mode:Int; let generation:Int64; let since:Int64 }

    init() {
        NotificationCenter.default.publisher(for:NSApplication.didChangeScreenParametersNotification)
            .sink { [weak self] _ in self?.position() }
            .store(in:&subscriptions)
    }

    func update(_ raw:String) throws {
        let state = try JSONDecoder().decode(State.self, from:Data(raw.utf8))
        if state.mode == 0 { detach(); return }
        guard NSScreen.screens.first != nil else { throw LinkError("无法显示共享状态。") }
        let since = Date(timeIntervalSince1970:Double(state.since)/1000)
        update(since:since,viewing:state.mode >= 2,readOnly:state.mode != 3) {
            SparkMacStop(state.generation, state.since)
        }
    }

    func detach() {
        panel?.close()
        panel = nil
    }

    private func update(since:Date?, viewing:Bool, readOnly:Bool, stop:@escaping () -> Void) {
        guard let since else {
            panel?.close()
            panel = nil
            return
        }
        let mode: HostBarPanel.Mode = viewing ? (readOnly ? .viewing : .controlling) : .connected
        if panel?.since != since {
            panel?.close()
            panel = HostBarPanel(since:since,stop:stop)
        } else if panel?.mode == mode {
            return
        }
        panel?.mode = mode
        position()
    }

    private func position() {
        guard let area = NSScreen.screens.first?.visibleFrame else {return}
        panel?.show(in:area)
    }
}

@MainActor
final class HostBarPanel: NSPanel {
    enum Mode {
        case connected, viewing, controlling

        func title(compact:Bool) -> String {
            switch self {
            case .connected: return compact ? "已连接" : "远程已连接"
            case .viewing: return compact ? "查看中" : "仅查看画面"
            case .controlling: return compact ? "被控中" : "远程控制中"
            }
        }
    }

    let since: Date
    var mode: Mode = .connected
    private var compact = false
    private var workArea = NSRect.zero
    private let stop: () -> Void
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }

    init(since:Date, stop:@escaping () -> Void) {
        self.since = since
        self.stop = stop
        super.init(contentRect:.zero,styleMask:[.borderless,.nonactivatingPanel],backing:.buffered,defer:false)
        isReleasedWhenClosed = false
        isOpaque = false
        backgroundColor = .clear
        hasShadow = true
        level = .statusBar
        collectionBehavior = [.canJoinAllSpaces,.fullScreenAuxiliary,.ignoresCycle]
        hidesOnDeactivate = false
        canHide = false
        animationBehavior = .none
    }

    func show(in area: NSRect) {
        workArea = area
        let width: CGFloat = compact ? 156 : 298
        // Stay clear of the menu bar and a maximized window's title controls.
        let x = compact ? area.maxX-width-16 : floor(area.midX-width/2)
        let top = area.maxY - (compact ? 52 : 12)
        setFrame(NSRect(x:x,y:top-44,width:width,height:44),display:false)
        let view = HostBarView(since:since,mode:mode,compact:compact,toggle:{ [weak self] in
            self?.toggleSize()
        },stop:stop)
        let content = BarSurface(rootView:view)
        content.sizingOptions = []
        contentView = content
        title = mode.title(compact:false)
        orderFrontRegardless()
    }

    private func toggleSize() {
        compact.toggle()
        show(in:workArea)
    }
}

private final class BarSurface: NSHostingView<HostBarView> {
    override func acceptsFirstMouse(for event:NSEvent?) -> Bool { true }
}

private struct HostBarView: View {
    let since: Date
    let mode: HostBarPanel.Mode
    let compact: Bool
    let toggle: () -> Void
    let stop: () -> Void

    var body: some View {
        HStack(spacing:6) {
            Button(action:toggle) {
                HStack(spacing:8) {
                    Image(systemName:mode == .viewing ? "eye" : "display")
                        .font(.system(size:16,weight:.medium))
                    Text(mode.title(compact:compact)).font(.system(size:14,weight:.semibold))
                    if !compact {
                        Text(since,style:.timer).monospacedDigit().font(.system(size:13,weight:.medium))
                            .lineLimit(1).frame(width:70)
                    }
                    Image(systemName:compact ? "chevron.left" : "chevron.right")
                        .font(.system(size:11,weight:.bold))
                }
                .foregroundStyle(.white)
                .frame(maxWidth:.infinity,maxHeight:.infinity)
                .contentShape(Rectangle())
            }
            .help(compact ? "展开连接状态" : "收起到屏幕角落")
            .accessibilityLabel(mode.title(compact:false) + (compact ? "，展开" : "，收起"))
            Button(action:stop) {
                Group {
                    if compact {
                        Image(systemName:"stop.fill").font(.system(size:11))
                    } else {
                        Text("停止共享").font(.system(size:13,weight:.semibold))
                    }
                }
                .frame(width:compact ? 32 : 76,height:32)
                .foregroundStyle(Color(red:0.8,green:0.12,blue:0.18))
                .background(.white,in:Capsule())
                .contentShape(Capsule())
            }
            .accessibilityLabel("停止共享").help("停止共享并结束本机的免验证重连")
        }
        .buttonStyle(.plain)
        .padding(.leading,9).padding(.trailing,6)
        .background(Color(red:0.03,green:0.41,blue:0.96),in:Capsule())
        .overlay(Capsule().strokeBorder(.white.opacity(0.35)).allowsHitTesting(false))
    }
}
