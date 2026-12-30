import Combine
import SwiftUI

@MainActor
final class PhoneSession: ObservableObject, Identifiable {
    let id = UUID().uuidString
    let viewer = Viewer()
    var title: String
    var alias = ""
    var group = ""
    var suffix = ""
    var label: String { alias.isEmpty ? title : alias }
    @Published var focused = false
    @Published var fill = true
    @Published var hardware = false
    @Published var aspect: CGFloat = 16.0 / 9
    private var tokens = Set<AnyCancellable>()

    init(title: String, changed: @escaping () -> Void) {
        self.title = title
        // Deliver the first frame and aspect changes, not each decoded picture.
        viewer.$image.map { image -> CGFloat? in
            guard let image else { return nil }
            return CGFloat(image.width) / CGFloat(max(1, image.height))
        }
        .removeDuplicates()
        .sink { [weak self] ratio in
            if let ratio { self?.aspect = ratio }
            else { self?.hardware = false }
            changed()
        }.store(in: &tokens)

        func observe<V>(_ publisher: Published<V>.Publisher) {
            publisher.dropFirst().sink { _ in changed() }.store(in: &tokens)
        }
        observe(viewer.$active)
        observe(viewer.$online)
        observe(viewer.$status)
        observe(viewer.$error)
        observe(viewer.$statistics)
        observe(viewer.$canTune)
        observe(viewer.$supportsSound)
        observe(viewer.$listening)
        observe(viewer.$inputPaused)
        observe(viewer.$readOnly)
        observe(viewer.clipboard.$available)
        observe(viewer.clipboard.$enabled)
        observe(viewer.files.$pipe)
        observe(viewer.files.$state)
        observe(viewer.files.$error)
        observe($hardware)
        observe($focused)
        observe(viewer.touch.$rightClick)
    }

    func describe() -> [String:Any] {
        let clip = viewer.clipboard
        let file = viewer.files.state
        var state: [String:Any] = [
            "id":id, "title":label, "status":viewer.status, "online":viewer.online,
            "frame":viewer.image != nil, "readOnly":viewer.readOnly, "paused":viewer.inputPaused,
            "focused":focused, "rightClick":viewer.touch.rightClick, "hardware":hardware, "metrics":viewer.statistics,
            "sound":viewer.supportsSound, "playing":viewer.listening, "quality":viewer.canTune,
            "clipboard":clip.available ? (clip.enabled ? "同步中" : "剪贴板") : "",
            "files":viewer.files.pipe != nil,
            "message":viewer.error.isEmpty ? viewer.files.error : viewer.error
        ]
        if !file.state.isEmpty {
            state["transfer"] = ["id":file.id, "state":file.state, "name":file.name,
                                 "size":file.size, "done":file.done] as [String:Any]
        }
        return state
    }
}

struct SessionPicture: View {
    @ObservedObject var tab: PhoneSession
    @ObservedObject var model: Viewer
    @Environment(\.scenePhase) private var scene
    @FocusState private var focused: Bool

    var body: some View {
        ZStack {
            Color.black
            if !model.pictureIssue.isEmpty {
                VStack(spacing:10) {
                    Text(model.pictureIssue).font(.callout).lineLimit(3)
                    HStack {
                        if model.canRetry {
                            Button("重试画面") { model.select(model.selected) }
                        }
                        Button("刷新列表") { model.refresh() }
                    }.buttonStyle(.bordered)
                }.padding().foregroundStyle(.white)
            } else if let image = model.image {
                Image(decorative:image, scale:1).resizable()
                    .overlay {
                        if scene == .active, model.visibleTab, model.online, !model.readOnly, !model.inputPaused {
                            TouchSurface(input:model.touch)
                        }
                    }
            } else { ProgressView().tint(.white) }
        }
        .aspectRatio(tab.aspect, contentMode:.fit)
        .clipped()
        .focusable()
        .focused($focused)
        .onChange(of:tab.hardware) { _, active in focused = active }
        .onChange(of:focused) { _, value in if !value { tab.hardware = false } }
        .onKeyPress(phases:[.down,.repeat]) { event in
            guard scene == .active, focused, tab.hardware, model.image != nil,
                  let key = RemoteChord.encode(event.key.character,event.modifiers) else { return .ignored }
            model.send(.manualKey(key))
            return .handled
        }
        .onDisappear { tab.hardware = false; model.touch.reset() }
    }
}
