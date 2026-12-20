import SwiftUI

struct SessionPanel: View {
    let kind: PhoneClient.Panel
    @ObservedObject var model: Viewer
    @Environment(\.dismiss) private var done

    var body: some View {
        NavigationStack {
            Form {
                switch kind {
                case .source:
                    ForEach(model.targets) { target in
                        Button {
                            model.select(target)
                            done()
                        } label: {
                            Label(target.title.isEmpty ? target.app : "\(target.app) · \(target.title)",
                                  systemImage: target.isDisplay ? "display" : "macwindow")
                        }
                    }
                    Button("刷新列表") { model.refresh() }
                case .picture:
                    Picker("画质", selection:$model.settings.quality) {
                        ForEach(RemoteQuality.allCases, id:\.self) { Text($0.label).tag($0) }
                    }
                    Picker("帧率上限", selection:$model.settings.fps) {
                        ForEach(PictureSettings.rates,id:\.self) { Text($0 == 0 ? "自动" : "\($0) FPS").tag($0) }
                    }
                    Picker("分辨率", selection:$model.settings.edge) {
                        ForEach(PictureSettings.edges,id:\.self) { Text($0 == 0 ? "自动" : "长边 \($0)").tag($0) }
                    }
                    Picker("编码",selection:$model.settings.codec) {
                        Text("自动").tag("auto")
                        Text("兼容 JPEG").tag("jpeg")
                    }
                case .clipboard:
                    ClipboardTools(bridge:model.clipboard)
                default: EmptyView()
                }
            }
            .navigationTitle(kind.rawValue)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { Button("完成") { done() } }
            .onChange(of:model.settings) { _,_ in model.applyPictureSettings() }
        }.presentationDetents([.medium,.large])
    }
}
