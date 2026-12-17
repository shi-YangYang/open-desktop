import SwiftUI
import VisionKit
import AVFoundation

@main
struct PhoneApp: App {
    var body: some Scene {
        WindowGroup {
            AccessGate { account in
                VStack {
                    HStack {Spacer(); Button("切换服务器") {account.signOut()} }.padding(.horizontal)
                    Controller()
                }
            }
        }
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
