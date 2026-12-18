import SwiftUI

/// Map a single local keyboard event to a self-contained press/release
/// on the host. No application-global monitor or recording of typed keys.
enum RemoteChord {
    private static let special: [UInt32:String] = [
        8:"⌫", 9:"Tab", 10:"↩", 13:"↩", 25:"Tab", 27:"Esc", 32:"space", 127:"⌫",
        0xf700:"↑", 0xf701:"↓", 0xf702:"←", 0xf703:"→", 0xf727:"Insert",
        0xf728:"Del", 0xf729:"Home", 0xf72b:"End", 0xf72c:"PageUp", 0xf72d:"PageDown",
        0xf72e:"PrintScreen", 0xf72f:"ScrollLock", 0xf730:"Pause"
    ]
    private static let shifted = Dictionary(uniqueKeysWithValues:zip(
        Array("~!@#$%^&*()_+{}|:\"<>?"),Array("`1234567890-=[]\\;',./")
    ))
    private static let numeric: [Character:String] = [
        "\r":"NumpadEnter", "\u{3}":"NumpadEnter", "+":"NumpadAdd", "-":"NumpadSubtract",
        "*":"NumpadMultiply", "/":"NumpadDivide", "=":"NumpadEqual", ".":"NumpadDecimal",
        ",":"NumpadDecimal"
    ]
    static func encode(_ character:Character,_ flags:EventModifiers) -> String? {
        guard character.unicodeScalars.count == 1,let scalar = character.unicodeScalars.first else {return nil}
        let key:String
        var shift = flags.contains(.shift)
        if flags.contains(.numericPad),let num = numeric[character] {
            key = num
        } else if flags.contains(.numericPad),("0"..."9").contains(character) {
            key = "Numpad" + String(character)
        } else if let code = special[scalar.value] {
            key = code
        } else if (0xf704...0xf71b).contains(scalar.value) {
            key = "F" + String(scalar.value - 0xf704 + 1)
        } else if let plain = shifted[character] {
            shift = true
            key = String(plain)
        } else if character.isASCII && (character.isLetter || character.isNumber || "`-=[]\\;',./".contains(character)) {
            key = character.lowercased()
        } else {
            return nil
        }
        if key == "Del" && flags.contains(.option) && (flags.contains(.control) || flags.contains(.command)) {return nil}
        var names = [String]()
        if flags.contains(.command) {names.append("⌘")}
        if flags.contains(.control) {names.append("⌃")}
        if flags.contains(.option) {names.append("⌥")}
        if shift {names.append("⇧")}
        return (names + [key]).joined(separator:"|")
    }
}

struct HardwareKeyboard: View {
    let available:Bool
    let send:(String)->Void
    @FocusState private var focused:Bool
    @State private var armed = false

    var body: some View {
        Button(armed ? "停止转发" : "外接键盘",systemImage:"keyboard") {
            armed.toggle()
            focused = armed
        }
        .focusable()
        .focused($focused)
        .onKeyPress(phases:[.down,.repeat]) { event in
            guard available, armed, focused, let chord = RemoteChord.encode(event.key.character,event.modifiers) else {return .ignored}
            send(chord)
            return .handled
        }
        .onChange(of:focused) { _,value in if !value {armed = false} }
        .onChange(of:available) { _,value in
            if !value {armed = false;focused = false}
        }
        .onDisappear {armed = false}
    }
}
