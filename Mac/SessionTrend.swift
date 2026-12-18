import SwiftUI

/// The control channel's echo delay is not the time to draw a frame.
/// Don't use low FPS on a still desktop as evidence of a bad connection.
struct SessionTrend: Equatable {
    struct Sample: Equatable {
        let time:Int64
        let rtt, fps, kbps:Int
        let elapsedSec, receivedBytes:Int?
        var usage:String? {
            guard let sec=elapsedSec,let bytes=receivedBytes,min(sec,bytes)>=0 else{return nil}
            let duration=String(format:"%02lld:%02lld:%02lld",sec/3600,sec/60%60,sec%60)
            var size=Double(bytes),unit="B"
            for name in ["KB","MB","GB","TB"] {
                guard size>=1000 else{break}
                size/=1000
                unit=name
            }
            let value=unit=="B" ? String(bytes):String(format:"%.2f",size)
            return "本次连接 \(duration) · 已接收 \(value) \(unit)"
        }
    }
    enum Status: String {
        case sampling="采样中", stable="延迟平稳", missing="回报不足", high="延迟偏高", jitter="延迟波动"
        var warning:Bool {self != .sampling && self != .stable}
    }
    struct Summary {
        let series:[Sample]
        let last:Sample
        let state:Status
        let valid, recent, high:Int
        let p95:Int?
        let ceiling, fps, kbps:Int
    }

    static var now:Int64 {Int64(DispatchTime.now().uptimeNanoseconds / 1_000_000)}
    private(set) var samples:[Sample]=[]
    mutating func add(rtt:Int, fps:Int, kbps:Int, elapsedSec:Int? = nil,
                      receivedBytes:Int? = nil, time:Int64 = Self.now) {
        guard rtt >= -1,fps>=0,kbps>=0,max(rtt,fps,kbps)<=Int32.max else {return}
        samples.append(Sample(time:time,rtt:rtt,fps:fps,kbps:kbps,
                              elapsedSec:elapsedSec,receivedBytes:receivedBytes))
        while let first=samples.first, samples.count>64 || time-first.time>=60_000 {samples.removeFirst()}
    }

    func snapshot(_ now:Int64 = Self.now) -> Summary? {
        guard let last=samples.last,now-last.time<4_000 else {return nil}
        let series=samples.filter{now-$0.time<60_000}
        let recent=series.suffix(5).filter{now-$0.time<8_000}
        let valid=recent.map(\.rtt).filter{$0>=0}
        var state=Status.sampling
        if recent.count>=4 {
            if recent.count-valid.count>=3 {state = .missing}
            else if valid.filter({$0>=150}).count>=3 {state = .high}
            else if valid.count>=4,let hi=valid.max(),let lo=valid.min(){state = hi-lo>=100 ? .jitter : .stable}
        }
        let times=series.map(\.rtt).filter{$0>=0}.sorted()
        let p95=times.isEmpty ? nil : times[(times.count*95+99)/100-1]
        func average(_ key:KeyPath<Sample,Int>)->Int {
            (series.reduce(0){$0+$1[keyPath:key]}+series.count/2)/series.count
        }
        return Summary(series:series,last:last,state:state,valid:times.count,
                       recent:recent.count,high:times.filter{$0>=150}.count,p95:p95,
                       ceiling:max(100,((times.last ?? 0)+49)/50*50),fps:average(\.fps),kbps:average(\.kbps))
    }
}

private func speedLabel(_ kbps:Int)->String {
    kbps>=1000 ? String(format:"%.2f Mbps",Double(kbps)/1000) : "\(kbps) kbps"
}

struct DesktopTrendButton: View, Equatable {
    let trend:SessionTrend
    @State private var open=false
    static func == (lhs:Self,rhs:Self)->Bool {lhs.trend==rhs.trend}

    var body:some View {
        TimelineView(.periodic(from:.now,by:1)) { _ in
            let sample=trend.snapshot()
            Button {open=true} label: {
                if let sample {
                    let last=sample.last
                    let warn=sample.state.warning
                    let latency=last.rtt<0 ? "—" : "\(last.rtt) ms"
                    Label((warn ? "\(sample.state.rawValue) · " : "") + "\(latency) · \(last.fps) FPS · ↓ \(speedLabel(last.kbps))",
                          systemImage:"chart.xyaxis.line")
                        .foregroundStyle(warn ? Color.orange : Color.accentColor)
                        .lineLimit(1).minimumScaleFactor(0.75)
                } else {Text("暂无新采样")}
            }
            .buttonStyle(.plain)
            .help("查看最近 60 秒网络详情")
            .popover(isPresented:$open){DesktopTrendDetail(snapshot:sample)}
        }
    }
}

struct DesktopTrendDetail: View {
    let snapshot:SessionTrend.Summary?
    var body:some View {
        VStack(alignment:.leading,spacing:12) {
            Text("网络详情").font(.headline)
            if let s=snapshot {
                HStack {
                    Text("近 \(s.recent) 次 · \(s.state.rawValue)").foregroundStyle(s.state.warning ? Color.orange : Color.primary)
                    Spacer()
                    Text("操作往返 · 0–\(s.ceiling) ms").foregroundStyle(.secondary)
                }
                Canvas { context,size in
                    var path=Path()
                    var previous:Int64?
                    for item in s.series {
                        guard item.rtt>=0 else {previous=nil;continue}
                        let x=4+(size.width-8)*(1-CGFloat(s.last.time-item.time)/60_000)
                        let y=size.height-5-CGFloat(item.rtt)/CGFloat(s.ceiling)*(size.height-10)
                        let point=CGPoint(x:x,y:y)
                        if let previous,item.time-previous<=2500 {path.addLine(to:point)}
                        else {path.move(to:point);path.addLine(to:point)}
                        previous=item.time
                    }
                    context.stroke(path,with:.color(.accentColor),style:StrokeStyle(lineWidth:2,lineCap:.round,lineJoin:.round))
                }
                .frame(height:78)
                .background(Color.accentColor.opacity(0.07),in:RoundedRectangle(cornerRadius:10))
                .accessibilityHidden(true)
                Text("最近 60 秒 · 有效 \(s.valid) / \(s.series.count) 次 · ≥150 ms：\(s.high) 次")
                    .foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true)
                HStack {
                    metric("延迟 P95",s.p95.map{"\($0) ms"} ?? "—")
                    Spacer()
                    metric("平均上报帧率","\(s.fps) FPS")
                    Spacer()
                    metric("平均接收",speedLabel(s.kbps))
                }
                if let usage=s.last.usage {
                    Text(usage).fontWeight(.semibold)
                        .fixedSize(horizontal:false,vertical:true)
                        .frame(maxWidth:.infinity,alignment:.leading).padding(8)
                        .background(Color.accentColor.opacity(0.07),in:RoundedRectangle(cornerRadius:8))
                }
                Text("延迟是操作通道的往返时间，不是画面延迟。静止时帧率可降低。接收量只计画面和附加通道，不等于计费流量。")
                    .foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true)
            } else {
                Text("暂无新采样，正在等待下一次回报。").foregroundStyle(.secondary)
            }
        }
        .font(.callout.monospacedDigit()).padding(18).frame(width:372)
    }

    private func metric(_ title:String,_ value:String)->some View {
        VStack(alignment:.leading,spacing:4) {
            Text(title).foregroundStyle(.secondary)
            Text(value).font(.body.monospacedDigit().bold())
        }
    }
}
