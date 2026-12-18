import SwiftUI

struct DesktopSourceFilter {
    enum Kind:String,CaseIterable {
        case all="全部",display="显示器",window="窗口"
    }
    var query=""
    var kind=Kind.all

    func apply(_ targets:[WindowTarget])->[WindowTarget] {
        let term=query.trimmingCharacters(in:.whitespacesAndNewlines)
        return targets.filter { target in
            (kind == .all || (kind == .display) == target.isDisplay) &&
            (term.isEmpty || target.app.localizedCaseInsensitiveContains(term) ||
             target.title.localizedCaseInsensitiveContains(term))
        }
    }
}

struct DesktopSourcePicker: View {
    let targets:[WindowTarget]
    let selected:WindowTarget
    let choose:(WindowTarget)->Void
    @Environment(\.dismiss) private var dismiss
    @State private var filter=DesktopSourceFilter()
    @FocusState private var searching:Bool

    var body:some View {
        let matches=filter.apply(targets)
        VStack(alignment:.leading,spacing:14) {
            HStack {
                Text("查找画面").font(.title3.bold())
                Spacer()
                Button("关闭"){dismiss()}.keyboardShortcut(.cancelAction)
            }
            HStack {
                TextField("应用或窗口标题",text:$filter.query)
                    .textFieldStyle(.roundedBorder).focused($searching)
                Picker("画面类型",selection:$filter.kind){
                    ForEach(DesktopSourceFilter.Kind.allCases,id:\.self){kind in
                        Text(kind.rawValue).tag(kind)
                    }
                }.labelsHidden().pickerStyle(.segmented).fixedSize()
            }
            Text(matches.isEmpty ? "没有匹配的画面":"找到 \(matches.count) 项，点击切换")
                .font(.callout).foregroundStyle(.secondary)
            ScrollView {
                LazyVStack(spacing:5) {
                    ForEach(matches){ target in
                        let current=selected==target
                        let caption=[target.app,target.title].filter{!$0.isEmpty}.joined(separator:" · ")
                        Button {
                            choose(target)
                            dismiss()
                        } label:{
                            HStack(spacing:10) {
                                Image(systemName:target.isDisplay ? "display":"macwindow")
                                Text(verbatim:caption.isEmpty ? "未命名窗口":caption)
                                    .lineLimit(2).truncationMode(.middle)
                                Spacer()
                                if current {Text("当前").fontWeight(.medium)}
                            }
                            .padding(10).contentShape(Rectangle())
                            .foregroundStyle(current ? Color.accentColor:Color.primary)
                            .background((current ? Color.accentColor:Color.secondary).opacity(0.09),
                                        in:RoundedRectangle(cornerRadius:8))
                        }
                        .buttonStyle(.plain).help(caption)
                        .accessibilityHint(target.isDisplay ? "显示器":"窗口")
                    }
                }
            }
        }
        .padding(20).frame(width:460,height:360)
        .onAppear{searching=true}
    }
}
