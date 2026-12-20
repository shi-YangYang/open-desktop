import SwiftUI
import Combine

@MainActor
final class ViewerTabs: ObservableObject {
    struct Slot: Identifiable {
        let id=UUID()
        let number:Int
        let model:Viewer
    }
    @Published private(set) var items:[Slot]=[]
    @Published private(set) var selected:UUID?
    @Published private(set) var busy=false
    private var subscriptions:[UUID:AnyCancellable]=[:]
    private var serial=0
    init(){add()}

    func add() {
        guard items.count<6 else{return}
        serial+=1
        let slot=Slot(number:serial,model:Viewer())
        items.append(slot)
        let id=slot.id
        subscriptions[id]=slot.model.$active.sink{ [weak self] active in
            guard let self else{return}
            self.busy=active || self.items.contains{$0.id != id && $0.model.active}
        }
        choose(id)
    }
    func choose(_ id:UUID) {
        guard selected != id else{return}
        for item in items {item.model.activateTab(item.id==id)}
        selected=id
    }
    func close(_ id:UUID) {
        guard let index=items.firstIndex(where:{$0.id==id}) else{return}
        items[index].model.disconnect()
        subscriptions.removeValue(forKey:id)
        items.remove(at:index)
        if items.isEmpty{add()}
        else if selected==id{choose(items[min(index,items.count-1)].id)}
    }
    func closeAll(){for item in items{item.model.disconnect()}}
}

#if os(macOS)
// Keep title updates independent from the video's per-frame redraws.
@MainActor
final class DesktopTabLabel: ObservableObject {
    @Published private(set) var original:String?
    @Published private(set) var alias=""

    func begin(_ name:String) {
        alias=""
        original=name.trimmingCharacters(in:.whitespacesAndNewlines)
    }
    func rename(_ value:String) {
        guard original != nil else{return}
        alias=String(value.trimmingCharacters(in:.whitespacesAndNewlines).prefix(32))
    }
    func end() {original=nil;alias=""}
}

private struct DesktopTabButtons: View {
    @ObservedObject var label:DesktopTabLabel
    let number:Int
    let selected:Bool
    let choose:()->Void
    let close:()->Void
    @State private var editing=false
    @State private var draft=""

    var body:some View {
        let original=label.original.flatMap{$0.isEmpty ? nil:$0} ?? "设备 \(number)"
        let title=label.alias.isEmpty ? original:label.alias
        let detail=label.alias.isEmpty ? original:"\(title) · \(original)"
        Group {
            Button(action:choose){Text(verbatim:title).lineLimit(1).truncationMode(.middle).frame(maxWidth:160)}
                .help(detail)
            if selected && label.original != nil {
                Button {
                    draft=label.alias
                    editing=true
                } label:{Image(systemName:"pencil")}
                .accessibilityLabel("备注 \(detail)")
                .help("标签备注 · 仅本次连接")
                .alert("标签备注",isPresented:$editing){
                    TextField("如：办公室主机",text:$draft)
                    Button("取消",role:.cancel){}
                    Button("保存"){label.rename(draft)}
                } message:{
                    Text("仅本次连接可见，最多 32 个字符。留空恢复为「\(original)」。")
                }
            }
            Button(action:close){Image(systemName:"xmark").font(.caption)}
                .accessibilityLabel("关闭 \(detail)")
        }
        .onChange(of:label.original) {_,_ in editing=false;draft=""}
        .onChange(of:selected) {_,_ in editing=false;draft=""}
    }
}
#endif

struct ViewerPager: View {
    @ObservedObject var tabs:ViewerTabs
    let compact:Bool
    var body:some View {
        VStack(spacing:0){
            #if os(macOS)
            deviceTabs
            #endif
            ZStack {
                ForEach(tabs.items){item in
                    Controller(model:item.model,compact:compact)
                        .opacity(tabs.selected==item.id ? 1:0)
                        .accessibilityHidden(tabs.selected != item.id)
                        .allowsHitTesting(tabs.selected==item.id)
                        .disabled(tabs.selected != item.id)
                }
            }
            #if os(iOS)
            deviceTabs
            #endif
        }
    }

    @ViewBuilder private var deviceTabs: some View {
        if tabs.busy || tabs.items.count>1 {
            ScrollView(.horizontal,showsIndicators:false){
                HStack(spacing:8) {
                    ForEach(tabs.items){ item in
                        HStack(spacing:6) {
                            #if os(macOS)
                            DesktopTabButtons(label:item.model.tabLabel,number:item.number,selected:tabs.selected==item.id,
                                              choose:{tabs.choose(item.id)},close:{tabs.close(item.id)})
                            #else
                            Button("设备 \(item.number)"){tabs.choose(item.id)}
                            Button {tabs.close(item.id)} label:{Image(systemName:"xmark").font(.caption)}
                                .accessibilityLabel("关闭设备 \(item.number)")
                            #endif
                        }
                        .buttonStyle(.plain)
                        .padding(.horizontal,12).padding(.vertical,7)
                        .background(tabs.selected==item.id ? Color.accentColor.opacity(0.14):Color.secondary.opacity(0.07),in:Capsule())
                    }
                    Button("新连接",systemImage:"plus"){tabs.add()}.disabled(tabs.items.count>=6)
                }.padding(.horizontal,14).padding(.top,6)
            }.fixedSize(horizontal:false,vertical:true)
        }
    }
}
