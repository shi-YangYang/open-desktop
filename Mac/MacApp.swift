import SwiftUI
import CoreImage.CIFilterBuiltins

private final class Lifecycle: NSObject, NSApplicationDelegate {
    func applicationShouldTerminateAfterLastWindowClosed(_ sender:NSApplication) -> Bool { true }
    func applicationDidFinishLaunching(_ notification:Notification) {
        NSApplication.shared.setActivationPolicy(.regular)
        NSApplication.shared.activate(ignoringOtherApps:true)
    }
}

@main
struct DesktopApp: App {
    @NSApplicationDelegateAdaptor(Lifecycle.self) private var delegate
    var body: some Scene {
        Window("spark-sharkode",id:"desktop") {
            AccessGate { _ in Home() }.frame(minWidth:760,minHeight:540)
        }
        .defaultSize(width:820,height:620)
    }
}

struct Home: View {
    @StateObject private var host = Host()
    @State private var controller = false
    @EnvironmentObject private var account: AccessModel

    var body: some View {
        VStack(spacing:0) {
            HStack {
                Image(systemName:"display.2").foregroundStyle(.tint)
                Text("spark-sharkode").font(.headline)
                Spacer()
                Picker("模式",selection:$controller) {
                    Text("共享这台 Mac").tag(false)
                    Text("控制电脑").tag(true)
                }.pickerStyle(.segmented).labelsHidden().frame(width:230).disabled(host.active)
                Button("切换服务器") { account.signOut() }.disabled(host.active)
            }
            .padding(16)
            Divider()
            if controller { Controller() }
            else { SharePanel(host:host) }
        }
        .onAppear { controller = !account.invitation.isEmpty }
        .onDisappear {host.stop()}
        .onReceive(NotificationCenter.default.publisher(for:NSApplication.willTerminateNotification)) { _ in host.stop() }
    }
}

struct SharePanel: View {
    @ObservedObject var host: Host
    @EnvironmentObject private var account: AccessModel
    private var address:String { account.server }
    @State private var key = ""

    var body: some View {
        VStack(alignment:.leading, spacing:18) {
            Label(host.status,systemImage:host.active ? "dot.radiowaves.left.and.right" : "display")
                .font(.title2.weight(.semibold)).foregroundStyle(host.active ? Color.green : .primary)
                .fixedSize(horizontal:false,vertical:true)
            if !host.active {
                Text("在你管理的设备间共享画面和键鼠。关闭窗口或点击停止共享即可断开。")
                    .foregroundStyle(.secondary)
                VStack(alignment:.leading,spacing:8) {
                    Text("中转地址")
                    Text(address).textSelection(.enabled)
                    Text("中转密钥").padding(.top,8)
                    SecureField("仅本次使用",text:$key)
                }.textFieldStyle(.roundedBorder).controlSize(.large)
                Button("开启共享") { host.start(server:address,key:key);key="" }
                    .disabled(address.isEmpty || key.isEmpty)
                    .buttonStyle(.borderedProminent).controlSize(.large)
                UpdateControl(suggested:address)
            } else {
                if !host.invite.isEmpty {
                    HStack(spacing:22) {
                        if let qr = code(host.invite) {
                            Image(decorative:qr,scale:1).interpolation(.none).resizable()
                                .frame(width:200,height:200).padding(10).background(.white,in:RoundedRectangle(cornerRadius:12))
                        }
                        VStack(alignment:.leading,spacing:12) {
                            Text("请在控制端扫码或粘贴配对链接。链接内含密钥，请勿转发。")
                            Button("复制配对链接") {
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString(host.invite,forType:.string)
                            }
                        }
                    }
                } else if host.viewing {
                    Text("对方可以查看画面并控制键鼠。").foregroundStyle(.secondary)
                }
                Button("停止共享",role:.destructive) {host.stop()}
                    .buttonStyle(.borderedProminent).tint(.red).controlSize(.large)
                    .keyboardShortcut(.escape,modifiers:[])
            }
        }
        .frame(maxWidth:490,alignment:.leading)
        .padding(32).frame(maxWidth:.infinity,maxHeight:.infinity)
    }
    private func code(_ text:String)->CGImage?{
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let image = filter.outputImage else {return nil}
        return CIContext().createCGImage(image,from:image.extent)
    }
}
