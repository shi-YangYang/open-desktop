import SwiftUI
import VisionKit
import AVFoundation
import UniformTypeIdentifiers

@main
struct PhoneApp: App {
    var body: some Scene {
        WindowGroup { MobileWorkspace().preferredColorScheme(.light) }
    }
}

private struct MobileWorkspace: View {
    @StateObject private var client = PhoneClient()
    @Environment(\.scenePhase) private var scene

    var body: some View {
        GeometryReader { area in
            let wide = client.selected != nil && area.size.width > area.size.height
            let collapsed = wide && !client.toolsOpen
            // AnyLayout preserves the React root and the active connection.
            let layout = wide ? AnyLayout(ZStackLayout(alignment: .topTrailing)) : AnyLayout(VStackLayout(spacing: 0))
            layout {
                if let tab = client.selected {
                    PictureArea(tab: tab, size: area.size, wide: wide)
                        .id(tab.id)
                        .allowsHitTesting(!client.toolsOpen)
                }
                MobileSurface(client: client)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .frame(width: collapsed ? 48 : nil, height: collapsed ? 48 : nil)
                    .clipped()
                    .padding(collapsed ? 12 : 0)
            }
            .onChange(of: wide, initial: true) { _, value in client.orientRemote(landscape: value) }
            .statusBarHidden(wide)
            .persistentSystemOverlays(wide ? .hidden : .automatic)
            .frame(width: area.size.width, height: area.size.height)
            .background(Color(red: 0.957, green: 0.969, blue: 0.988).ignoresSafeArea())
        }
        .ignoresSafeArea(.keyboard, edges: client.selected == nil ? [] : .bottom)
        .onReceive(NotificationCenter.default.publisher(for: .init("SparkMobileCommand"))) {
            client.receive($0)
        }
        .onOpenURL { url in
            if client.account.state.phase == "authorizing" {
                Task { await client.account.run("return", url.absoluteString) }
            }
        }
        .task { await client.account.start() }
        .task(id: client.ready && scene == .active) {
            if client.ready && scene == .active { await client.directory.watch {} }
        }
        .onChange(of: scene) { _, phase in
            if phase == .background { client.closeSessions() }
            if phase == .active && client.account.needsRefresh {
                Task { await client.account.run("status") }
            }
        }
        .sheet(item: $client.panel) { panel in
            if panel == .camera {
                NavigationStack {
                    Scanner { client.scanned($0) }
                        .navigationTitle("扫码连接")
                        .navigationBarTitleDisplayMode(.inline)
                        .toolbar { Button("取消") { client.panel = nil } }
                }
            } else if let viewer = client.selected?.viewer {
                SessionPanel(kind: panel, model: viewer)
            }
        }
        .sheet(item: $client.verification) { row in
            DeviceForm(title: row.name, verify: true) { code in client.verify(row, code: code) }
        }
        .sheet(item: $client.rename) { tab in
            DeviceForm(title: "重命名标签", initial: tab.label) { value in
                tab.alias = value
                client.changed()
            }
        }
        .alert("解除绑定？", isPresented: Binding(
            get: { client.removal != nil },
            set: { if !$0 { client.removal = nil } }
        ), presenting: client.removal) { row in
            Button("取消", role: .cancel) {}
            Button("解除", role: .destructive) { client.directory.change("forget", row) }
        } message: { row in
            Text("将断开与「\(row.name)」的连接，再次连接需要重新绑定。")
        }
        .fileImporter(isPresented: $client.importing, allowedContentTypes: [.data]) { client.picked($0) }
        .fileExporter(isPresented: $client.exporting, document: client.document, contentType: .data,
                      defaultFilename: client.document?.file.name) { client.saved($0) }
    }
}

private struct PictureArea: View {
    @ObservedObject var tab: PhoneSession
    let size: CGSize
    let wide: Bool

    var body: some View {
        if wide {
            GeometryReader { screen in
                let width = screen.size.width, height = screen.size.height
                let pictureHeight = tab.fill ? max(width / tab.aspect, height) : min(width / tab.aspect, height)
                // The touch field must stay attached to the uncropped image.
                SessionPicture(tab: tab, model: tab.viewer)
                    .frame(width: pictureHeight * tab.aspect, height: pictureHeight)
                    .frame(width: width, height: height)
                    .background(.black)
                    .clipped()
            }.ignoresSafeArea()
        } else {
            let dock: CGFloat = tab.focused ? 64 : (size.height < 440 ? 122 : 245)
            let height = min(size.width / tab.aspect, size.height - min(dock, size.height * 0.6))
            SessionPicture(tab: tab, model: tab.viewer)
                .frame(width: height * tab.aspect, height: height)
                .clipped()
        }
    }
}

private struct DeviceForm: View {
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Bool
    @State private var value: String
    let title: String
    let verify: Bool
    let submit: (String) -> Void

    init(title: String, verify: Bool = false, initial: String = "", submit: @escaping (String) -> Void) {
        self.title = title
        self.verify = verify
        self.submit = submit
        _value = State(initialValue: initial)
    }

    private var entry: String { value.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var valid: Bool {
        verify ? entry.range(of: #"^[0-9]{8}$"#, options: .regularExpression) != nil : entry.count <= 32
    }

    var body: some View {
        NavigationStack {
            Form {
                if verify {
                    Section {
                        SecureField("8 位设备验证码", text: $value).keyboardType(.numberPad)
                            .textContentType(.oneTimeCode).focused($focused)
                    } footer: { Text("在电脑的设备列表中查看验证码") }
                } else {
                    TextField("标签名称", text: $value).focused($focused)
                }
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button(verify ? "连接" : "完成") {
                        submit(entry)
                        value = ""
                        dismiss()
                    }.disabled(!valid)
                }
            }
            .onAppear { focused = true }
        }
        .presentationDetents([.medium, .large])
    }
}

struct Scanner: UIViewControllerRepresentable {
    static var supported: Bool { DataScannerViewController.isSupported }
    let finish: (String?) -> Void

    final class Delegate: NSObject, DataScannerViewControllerDelegate {
        var callback: ((String?) -> Void)?
        func complete(_ text: String?) {
            let action = callback
            callback = nil
            action?(text)
        }
        func dataScanner(_ dataScanner: DataScannerViewController, didAdd addedItems: [RecognizedItem],
                         allItems: [RecognizedItem]) {
            for item in addedItems {
                if case .barcode(let qr) = item, let text = qr.payloadStringValue,
                   text.hasPrefix("spark-sharkode://") {
                    dataScanner.stopScanning()
                    complete(text)
                    break
                }
            }
        }
    }
    func makeCoordinator() -> Delegate { Delegate() }
    func makeUIViewController(context: Context) -> DataScannerViewController {
        let camera = DataScannerViewController(recognizedDataTypes:[.barcode(symbologies:[.qr])],
                                               recognizesMultipleItems:false,isHighlightingEnabled:true)
        let delegate = context.coordinator
        delegate.callback = finish
        camera.delegate = delegate
        Task { @MainActor in
            guard await AVCaptureDevice.requestAccess(for:.video), DataScannerViewController.isAvailable else {
                delegate.complete(nil)
                return
            }
            if delegate.callback != nil {
                do {try camera.startScanning()} catch {delegate.complete(nil)}
            }
        }
        return camera
    }
    func updateUIViewController(_ vc:DataScannerViewController,context:Context) {}
    static func dismantleUIViewController(_ vc:DataScannerViewController,coordinator:Delegate) {
        coordinator.callback = nil
        vc.stopScanning()
    }
}
