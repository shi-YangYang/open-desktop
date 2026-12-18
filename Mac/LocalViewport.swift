import SwiftUI

/// A local crop in image coordinates. No cursor position or zoom is shared
/// with the host, and the decoded image always keeps its original dimensions.
struct LocalViewport: Equatable {
    static let stops: [CGFloat] = [1, 1.25, 1.5, 2, 3, 4]
    private(set) var scale: CGFloat = 1
    private var focus = CGPoint(x:0.5, y:0.5)

    func frame(in stage:CGSize, image:CGSize) -> CGRect {
        guard min(stage.width,stage.height,image.width,image.height)>0 else {return .zero}
        let fit = min(stage.width/image.width,stage.height/image.height)
        let w = fit*image.width*scale, h = fit*image.height*scale
        func origin(_ span:CGFloat,_ extent:CGFloat,_ center:CGFloat) -> CGFloat {
            if span<=extent {return (extent-span)/2}
            return min(0,max(extent-span,extent/2-span*center))
        }
        return CGRect(x:origin(w,stage.width,focus.x), y:origin(h,stage.height,focus.y), width:w, height:h)
    }

    static func unit(_ point:CGPoint, within box:CGRect) -> CGPoint {
        guard !box.isEmpty else {return .zero}
        return CGPoint(x:min(1,max(0,(point.x-box.minX)/box.width)),
                       y:min(1,max(0,(point.y-box.minY)/box.height)))
    }

    mutating func step(_ up:Bool) {
        scale = up ? Self.stops.first(where:{$0>scale}) ?? 4 : Self.stops.last(where:{$0<scale}) ?? 1
        if scale==1 {self=Self()}
    }

    func moved(_ translation:CGSize, magnification:CGFloat = 1, anchor:CGPoint = .zero,
               stage:CGSize, image:CGSize) -> Self {
        if translation == .zero && magnification == 1 {return self}
        let box = frame(in:stage,image:image)
        guard !box.isEmpty,magnification.isFinite else {return self}
        let center = CGPoint(x:stage.width/2, y:stage.height/2)
        var next = self
        next.scale = min(4,max(1,scale*magnification))
        if next.scale==1 {return Self()}
        let ratio = scale/next.scale
        let origin = Self.unit(anchor,within:box)
        let oldFocus = Self.unit(center,within:box)
        next.focus = CGPoint(x:origin.x+(oldFocus.x-origin.x-translation.width/box.width)*ratio,
                             y:origin.y+(oldFocus.y-origin.y-translation.height/box.height)*ratio)
        // Do not accumulate invisible drag distance beyond the source edges.
        next.focus = Self.unit(center,within:next.frame(in:stage,image:image))
        return next
    }
}

struct DesktopZoomTools: View {
    @Binding var viewport: LocalViewport
    let browsing: Bool
    var body: some View {
        HStack(spacing:5) {
            Button {viewport.step(false)} label: {Image(systemName:"minus")}
                .disabled(viewport.scale<=1).accessibilityLabel("缩小画面")
            Button {viewport=LocalViewport()} label: {
                Text(viewport.scale==1 ? "适应" : "\(Double(viewport.scale).formatted(.number.precision(.fractionLength(0...2))))× · 还原")
                    .monospacedDigit().frame(minWidth:80)
            }.disabled(viewport.scale==1).help("还原至适应窗口")
            Button {viewport.step(true)} label: {Image(systemName:"plus")}
                .disabled(viewport.scale>=4).accessibilityLabel("放大画面")
            ViewThatFits(in:.horizontal) {
                Text(browsing ? "捏合缩放 · 拖动平移" : "捏合缩放 · 暂停键鼠后可平移")
                    .font(.caption).foregroundStyle(.secondary).fixedSize()
                EmptyView()
            }
        }
    }
}

struct DesktopCanvas: View {
    let picture:CGImage
    @Binding var viewport:LocalViewport
    let browsing:Bool
    let moving:Bool
    let move:(CGPoint)->Void
    let finish:(CGPoint,CGPoint)->Void

    @GestureState private var pan:CGSize = .zero
    @GestureState private var pinch:MagnifyGesture.Value?

    var body:some View {
        GeometryReader { proxy in
            let size = proxy.size
            let image = CGSize(width:picture.width,height:picture.height)
            let shown = viewport.moved(pan,magnification:pinch?.magnification ?? 1,
                                       anchor:pinch?.startLocation ?? .zero,stage:size,image:image)
            let box = shown.frame(in:size,image:image)
            ZStack(alignment:.topLeading) {
                Color.black
                Image(decorative:picture,scale:1).resizable()
                    .frame(width:box.width,height:box.height)
                    .position(x:box.midX,y:box.midY)
            }
            .frame(width:size.width,height:size.height)
            .clipped().contentShape(Rectangle())
            .accessibilityLabel("远程画面")
            .highPriorityGesture(MagnifyGesture()
                .updating($pinch) {value,state,_ in state=value}
                .onEnded {value in
                    viewport=viewport.moved(.zero,magnification:value.magnification,anchor:value.startLocation,
                                            stage:size,image:image)
                })
            .gesture(DragGesture(minimumDistance:0)
                .updating($pan) {drag,state,_ in if browsing {state=drag.translation}}
                .onChanged {drag in
                    if moving && !browsing && pinch == nil && box.contains(drag.startLocation) {
                        move(LocalViewport.unit(drag.location,within:box))
                    }
                }
                .onEnded {drag in
                    guard pinch == nil else {return}
                    if browsing {
                        viewport=viewport.moved(drag.translation,stage:size,image:image)
                    } else if box.contains(drag.startLocation) {
                        finish(LocalViewport.unit(drag.startLocation,within:box),
                               LocalViewport.unit(drag.location,within:box))
                    }
                })
        }
    }
}
