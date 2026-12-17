import SwiftUI
import AppKit

// Keep a titled, resizable NSWindow for macOS shortcuts, snapping and full
// screen, but let the content draw the entire top edge and all three buttons.
@MainActor
final class WindowActions: ObservableObject {
    weak var window: NSWindow?
    @Published private(set) var zoomed = false

    func attach(_ window: NSWindow) {
        self.window = window
        window.titleVisibility = .hidden
        window.titlebarAppearsTransparent = true
        window.titlebarSeparatorStyle = .none
        if !window.styleMask.contains(.fullSizeContentView) { window.styleMask.insert(.fullSizeContentView) }
        for kind: NSWindow.ButtonType in [.closeButton,.miniaturizeButton,.zoomButton] {
            window.standardWindowButton(kind)?.isHidden = true
        }
    }

    func update() {
        guard let window else { return }
        zoomed = window.isZoomed || window.styleMask.contains(.fullScreen)
    }
    func minimize() { window?.miniaturize(nil) }
    func zoom() {
        guard let window else { return }
        if window.styleMask.contains(.fullScreen) { window.toggleFullScreen(nil) }
        else { window.performZoom(nil) }
    }
    func close() { window?.performClose(nil) }
}

private struct DragRegion: NSViewRepresentable {
    let actions: WindowActions
    final class Surface: NSView {
        weak var actions: WindowActions?
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if let window { actions?.attach(window) }
        }
        override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
        override func mouseDown(with event: NSEvent) {
            if event.clickCount == 2 { actions?.zoom() }
            else { window?.performDrag(with:event) }
        }
    }
    func makeNSView(context: Context) -> Surface {
        let surface = Surface()
        surface.actions = actions
        return surface
    }
    func updateNSView(_ view: Surface, context: Context) {}
}

private struct WindowButton: View {
    let title: String
    let symbol: String
    var close = false
    let action: () -> Void
    @State private var hovered = false
    var body: some View {
        Button(action:action) {
            Image(systemName:symbol).font(.system(size:12,weight:.medium))
                .foregroundStyle(hovered && close ? .white : SparkStyle.muted)
                .frame(width:36,height:29)
                .background(hovered ? (close ? Color.red : SparkStyle.line) : Color.clear,
                            in:RoundedRectangle(cornerRadius:7))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(title).accessibilityLabel(title)
        .onHover { hovered = $0 }
    }
}

struct WindowChrome: View {
    @StateObject private var actions = WindowActions()
    var body: some View {
        HStack(spacing:2) {
            DragRegion(actions:actions).frame(maxWidth:.infinity,maxHeight:.infinity)
            WindowButton(title:"最小化",symbol:"minus",action:actions.minimize)
            WindowButton(title:actions.zoomed ? "还原" : "最大化",
                         symbol:actions.zoomed ? "square.on.square" : "square",action:actions.zoom)
            WindowButton(title:"关闭",symbol:"xmark",close:true,action:actions.close)
        }
        .padding(.trailing,10).frame(height:44)
        .onReceive(NotificationCenter.default.publisher(for:NSWindow.didResizeNotification)) { note in
            if (note.object as? NSWindow) === actions.window { actions.update() }
        }
        .onReceive(NotificationCenter.default.publisher(for:NSWindow.didExitFullScreenNotification)) { note in
            if let window = note.object as? NSWindow, window === actions.window {
                actions.attach(window)
                actions.update()
            }
        }
    }
}
