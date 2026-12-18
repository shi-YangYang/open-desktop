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

struct ViewerPager: View {
    @ObservedObject var tabs:ViewerTabs
    let compact:Bool
    var body:some View {
        VStack(spacing:0){
            if tabs.busy || tabs.items.count>1 {
                ScrollView(.horizontal,showsIndicators:false){
                    HStack(spacing:8) {
                        ForEach(tabs.items){ item in
                            HStack(spacing:6) {
                                Button("设备 \(item.number)"){tabs.choose(item.id)}
                                Button {tabs.close(item.id)} label:{Image(systemName:"xmark").font(.caption)}
                                    .accessibilityLabel("关闭设备 \(item.number)")
                            }
                            .buttonStyle(.plain)
                            .padding(.horizontal,12).padding(.vertical,7)
                            .background(tabs.selected==item.id ? Color.accentColor.opacity(0.14):Color.secondary.opacity(0.07),in:Capsule())
                        }
                        Button("新连接",systemImage:"plus"){tabs.add()}.disabled(tabs.items.count>=6)
                    }.padding(.horizontal,14).padding(.top,6)
                }.fixedSize(horizontal:false,vertical:true)
            }
            ZStack {
                ForEach(tabs.items){item in
                    Controller(model:item.model,compact:compact)
                        .opacity(tabs.selected==item.id ? 1:0)
                        .accessibilityHidden(tabs.selected != item.id)
                        .allowsHitTesting(tabs.selected==item.id)
                        .disabled(tabs.selected != item.id)
                }
            }
        }
    }
}
