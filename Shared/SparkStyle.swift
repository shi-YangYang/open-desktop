import SwiftUI

enum SparkStyle {
    static let blue = Color(red:0,green:0.427,blue:0.941)
    static let green = Color(red:0.04,green:0.61,blue:0.46)
    static let ink = Color(red:0.085,green:0.14,blue:0.23)
    static let muted = Color(red:0.37,green:0.43,blue:0.54)
    static let rail = Color(red:0.925,green:0.949,blue:1)
    static let canvas = Color(red:0.962,green:0.973,blue:0.99)
    static let well = Color(red:0.962,green:0.971,blue:0.984)
    static let line = Color(red:0.872,green:0.9,blue:0.95)
}

struct SparkMark: View {
    var body: some View {
        Canvas { context, size in
            context.scaleBy(x:size.width/128,y:size.height/128)
            var screen = Path()
            screen.move(to:CGPoint(x:24,y:18))
            screen.addLine(to:CGPoint(x:102,y:18))
            screen.addCurve(to:CGPoint(x:118,y:34),control1:CGPoint(x:111,y:18),control2:CGPoint(x:118,y:25))
            screen.addLine(to:CGPoint(x:118,y:60))
            screen.addCurve(to:CGPoint(x:108,y:60),control1:CGPoint(x:118,y:66.7),control2:CGPoint(x:108,y:66.7))
            screen.addLine(to:CGPoint(x:108,y:34))
            screen.addCurve(to:CGPoint(x:102,y:28),control1:CGPoint(x:108,y:30.7),control2:CGPoint(x:105.3,y:28))
            screen.addLine(to:CGPoint(x:24,y:28))
            screen.addCurve(to:CGPoint(x:18,y:34),control1:CGPoint(x:20.7,y:28),control2:CGPoint(x:18,y:30.7))
            screen.addLine(to:CGPoint(x:18,y:78))
            screen.addCurve(to:CGPoint(x:24,y:84),control1:CGPoint(x:18,y:81.3),control2:CGPoint(x:20.7,y:84))
            screen.addLine(to:CGPoint(x:66,y:84))
            screen.addCurve(to:CGPoint(x:66,y:94),control1:CGPoint(x:72.7,y:84),control2:CGPoint(x:72.7,y:94))
            screen.addLine(to:CGPoint(x:61,y:94))
            screen.addLine(to:CGPoint(x:61,y:102))
            screen.addLine(to:CGPoint(x:72,y:102))
            screen.addCurve(to:CGPoint(x:72,y:112),control1:CGPoint(x:78.7,y:102),control2:CGPoint(x:78.7,y:112))
            screen.addLine(to:CGPoint(x:34,y:112))
            screen.addCurve(to:CGPoint(x:34,y:102),control1:CGPoint(x:27.3,y:112),control2:CGPoint(x:27.3,y:102))
            screen.addLine(to:CGPoint(x:45,y:102))
            screen.addLine(to:CGPoint(x:45,y:94))
            screen.addLine(to:CGPoint(x:24,y:94))
            screen.addCurve(to:CGPoint(x:8,y:78),control1:CGPoint(x:15.2,y:94),control2:CGPoint(x:8,y:86.8))
            screen.addLine(to:CGPoint(x:8,y:34))
            screen.addCurve(to:CGPoint(x:24,y:18),control1:CGPoint(x:8,y:25.2),control2:CGPoint(x:15.2,y:18))
            screen.closeSubpath()
            context.fill(screen,with:.color(Color(red:0.1569,green:0.3451,blue:0.851)))
            var cursor = Path()
            cursor.move(to:CGPoint(x:73.2,y:54.1))
            cursor.addLine(to:CGPoint(x:118.2,y:73.6))
            cursor.addCurve(to:CGPoint(x:117.7,y:79.7),control1:CGPoint(x:121.3,y:74.9),control2:CGPoint(x:120.9,y:79))
            cursor.addLine(to:CGPoint(x:103,y:82.7))
            cursor.addLine(to:CGPoint(x:117.3,y:98.6))
            cursor.addCurve(to:CGPoint(x:117,y:104.7),control1:CGPoint(x:119.1,y:100.5),control2:CGPoint(x:118.9,y:103))
            cursor.addLine(to:CGPoint(x:111.7,y:109.3))
            cursor.addCurve(to:CGPoint(x:105.7,y:108.9),control1:CGPoint(x:109.8,y:111),control2:CGPoint(x:107.4,y:110.8))
            cursor.addLine(to:CGPoint(x:91.5,y:92.9))
            cursor.addLine(to:CGPoint(x:86.8,y:105.9))
            cursor.addCurve(to:CGPoint(x:80.8,y:105.7),control1:CGPoint(x:85.6,y:109.1),control2:CGPoint(x:81.8,y:108.8))
            cursor.addLine(to:CGPoint(x:68.5,y:58))
            cursor.addCurve(to:CGPoint(x:73.2,y:54.1),control1:CGPoint(x:67.6,y:54.8),control2:CGPoint(x:70.1,y:52.8))
            cursor.closeSubpath()
            context.fill(cursor,with:.color(Color(red:0,green:0.6784,blue:0.6235)))
        }.frame(width:36,height:36).accessibilityHidden(true)
    }
}

struct SparkBrand: View {
    var tint = SparkStyle.ink
    var body: some View {
        HStack(spacing:9) {
            SparkMark()
            Text("Open Desktop").font(.system(size:16,weight:.bold,design:.rounded)).foregroundStyle(tint)
        }.fixedSize()
    }
}

struct LinkIllustration: View {
    var body: some View {
        ZStack {
            ForEach(0..<3,id:\.self) { i in
                Circle().stroke(SparkStyle.blue.opacity(0.12),lineWidth:1)
                    .frame(width:CGFloat(112+44*i),height:CGFloat(112+44*i))
            }
            RoundedRectangle(cornerRadius:22)
                .fill(LinearGradient(colors:[SparkStyle.blue,Color(red:0.28,green:0.60,blue:1)],
                                     startPoint:.bottomLeading,endPoint:.topTrailing))
                .frame(width:144,height:100).rotationEffect(.degrees(-10))
                .shadow(color:SparkStyle.blue.opacity(0.25),radius:14,y:12)
                .overlay(Image(systemName:"display").font(.system(size:53)).foregroundStyle(.white).rotationEffect(.degrees(-10)))
                .offset(x:-9,y:-8)
            Image(systemName:"arrow.left.arrow.right")
                .font(.system(size:20,weight:.bold)).foregroundStyle(SparkStyle.blue)
                .padding(13).background(.white,in:RoundedRectangle(cornerRadius:15))
                .shadow(color:SparkStyle.blue.opacity(0.15),radius:10,y:4).offset(x:54,y:33)
            Circle().fill(SparkStyle.green).frame(width:12,height:12).offset(x:-82,y:54)
            Circle().fill(SparkStyle.blue.opacity(0.5)).frame(width:8,height:8).offset(x:58,y:-76)
        }.frame(maxWidth:.infinity)
    }
}

struct SparkButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) var enabled
    var destructive = false
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size:15,weight:.semibold)).frame(maxWidth:.infinity,minHeight:46)
            .foregroundStyle(.white)
            .background(destructive ? Color.red : SparkStyle.blue,in:RoundedRectangle(cornerRadius:12))
            .opacity(enabled ? (configuration.isPressed ? 0.78 : 1) : 0.46)
            .contentShape(Rectangle())
    }
}

extension View {
    func sparkInput() -> some View {
        textFieldStyle(.plain).font(.system(size:15)).padding(.horizontal,14).frame(height:48)
            .background(.white,in:RoundedRectangle(cornerRadius:11))
            .overlay(RoundedRectangle(cornerRadius:11).stroke(SparkStyle.line).allowsHitTesting(false))
    }
}
