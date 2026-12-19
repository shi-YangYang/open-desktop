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
            AccessGate { account in
                ClientWorkspace(hasInvitation:!account.invitation.isEmpty)
            }
            .overlay(alignment:.top) { WindowChrome() }
            .ignoresSafeArea(.container,edges:.top)
            .frame(minWidth:830,minHeight:580)
        }
        .windowStyle(.hiddenTitleBar)
        .defaultSize(width:1020,height:680)
    }
}

struct SharePanel: View {
    @ObservedObject var host: Host
    @EnvironmentObject private var account: AccessModel
    @EnvironmentObject private var directory: DeviceDirectory
    @State private var key = ""
    @State private var copied = false
    @State private var options = LocalShare()
    @State private var binding = BindChoice()

    var body: some View {
        ScrollView {
            FeatureCard(compact:false) {
                PanelTitle(icon:"desktopcomputer",title:"这台 Mac",detail:host.status,live:host.active)
                Divider()
                if !host.active {
                    VStack(alignment:.leading,spacing:10) {
                        Text("中转密钥").font(.headline)
                        SecureField("4～8 位或原有长密钥",text:$key)
                            .sparkInput().onSubmit(start)
                    }
                    Label("配对成功后，对方可查看画面并操作键鼠。",systemImage:"lock.shield")
                        .font(.callout).foregroundStyle(SparkStyle.muted)
                    BindingFields(choice:$binding)
                    ShareFields(options:$options)
                    Button(binding.enabled ? "共享并绑定" : "开启共享",action:start).buttonStyle(SparkButtonStyle()).disabled(key.isEmpty || !binding.valid)
                } else {
                    if !host.binding.isEmpty { Text(host.binding).font(.callout) }
                    if !host.remoteName.isEmpty { Label(host.remoteName, systemImage:"laptopcomputer") }
                    if !host.invite.isEmpty {
                        invitation
                    } else if host.viewing {
                        Label(host.readOnly ? "对方只能查看画面。" : "对方正在查看画面，可以操作键鼠。",systemImage:"eye").foregroundStyle(SparkStyle.muted)
                    }
                    ClipboardTools(bridge:host.clipboard,host:true)
                    FileTools(bridge:host.files,host:true)
                    if host.allowSound {
                        Button(host.sharingSound ? "正在共享系统声音 · 关闭" : "撤销声音授权") {host.revokeSound()}
                    }
                    Button("停止共享",role:.destructive) {directory.reset(); host.stop()}
                        .buttonStyle(SparkButtonStyle(destructive:true))
                        .keyboardShortcut(.escape,modifiers:[])
                }
            }
            .padding(30).frame(maxWidth:730).frame(maxWidth:.infinity)
        }
    }

    private var invitation: some View {
        // Only the label ticks; do not regenerate the QR image each second.
        let qr = code(host.invite)
        return TimelineView(.periodic(from:.now,by:1)) { _ in
            let seconds = host.inviteSeconds
            if seconds > 0 {
                HStack(spacing:24) {
                    if let qr {
                        Image(decorative:qr,scale:1).interpolation(.none).resizable()
                            .frame(width:172,height:172).padding(6)
                            .overlay(RoundedRectangle(cornerRadius:12).stroke(SparkStyle.line))
                    }
                    VStack(alignment:.leading,spacing:14) {
                        Text("用控制端扫码配对").font(.headline)
                        Label(String(format:"剩余 %02d:%02d", seconds / 60, seconds % 60), systemImage:"clock")
                            .font(.callout.weight(.medium)).monospacedDigit()
                            .foregroundStyle(seconds <= 30 ? Color.orange : SparkStyle.muted)
                        Text("也可以粘贴一次性链接。链接包含密钥，请勿转发。")
                            .foregroundStyle(SparkStyle.muted).fixedSize(horizontal:false,vertical:true)
                        Button(copied ? "已复制" : "复制配对链接",systemImage:copied ? "checkmark" : "doc.on.doc") {
                            guard host.inviteSeconds > 0 else { return }
                            NSPasteboard.general.clearContents()
                            copied = NSPasteboard.general.setString(host.invite,forType:.string)
                        }.buttonStyle(.bordered).controlSize(.large)
                    }
                }
            } else {
                Label("配对码已失效，正在确认连接…",systemImage:"hourglass")
                    .foregroundStyle(SparkStyle.muted)
            }
        }
    }

    private func start() {
        guard !key.isEmpty, binding.valid, !host.active else {return}
        copied = false
        host.start(server:account.server,key:key,options:options,bindName:binding.value)
        binding = BindChoice()
        options = LocalShare()
        key = ""
    }

    private func code(_ text:String)->CGImage?{
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let image = filter.outputImage else {return nil}
        return CIContext().createCGImage(image,from:image.extent)
    }
}
