import SwiftUI

enum SparkStyle {
    static let blue = Color(red:0.20,green:0.37,blue:0.96)
    static let green = Color(red:0.04,green:0.61,blue:0.46)
    static let ink = Color(red:0.085,green:0.14,blue:0.23)
    static let muted = Color(red:0.37,green:0.43,blue:0.54)
    static let rail = Color(red:0.925,green:0.949,blue:1)
    static let canvas = Color(red:0.962,green:0.973,blue:0.99)
    static let line = Color(red:0.872,green:0.9,blue:0.95)
}

struct SparkMark: View {
    var body: some View {
            ZStack {
                RoundedRectangle(cornerRadius:11).fill(LinearGradient(colors:[Color(red:0.25,green:0.58,blue:1),SparkStyle.blue],startPoint:.topLeading,endPoint:.bottomTrailing))
                Image(systemName:"bolt.fill").font(.system(size:21,weight:.bold)).foregroundStyle(.white)
            }.frame(width:36,height:36)
    }
}

struct SparkBrand: View {
    var body: some View {
        HStack(spacing:9) {
            SparkMark()
            Text("spark-sharkode").font(.system(size:16,weight:.bold,design:.rounded)).foregroundStyle(SparkStyle.ink)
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
