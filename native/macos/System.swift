import AVFoundation
import AppKit
import ApplicationServices
import Carbon.HIToolbox
import CoreAudio

struct Binding: Codable, Equatable {
    var key: Int
    var flags: Int
    static let gravePrefix = 1 << 24
    static let functionKeys = [
        122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111, 105, 107, 113, 106, 64, 79, 80, 90,
    ]
    static let presets = [Binding(), Binding(key: 49, flags: Int(optionKey | shiftKey)), Binding(key: 49, flags: Int(controlKey | optionKey)),
                          Binding(key: 49, flags: Int(controlKey | shiftKey))]
    static let keys: [Int: String] = {
        var k = [
            10: "§", 53: "Esc", 93: "¥", 94: "_", 95: "数字键盘 ,", 102: "英数", 104: "かな",
            36: "回车", 48: "Tab", 49: "空格", 51: "删除", 65: "数字键盘 .", 67: "数字键盘 ×",
            69: "数字键盘 +", 71: "Clear", 75: "数字键盘 /", 76: "数字键盘回车", 78: "数字键盘 −",
            81: "数字键盘 =", 114: "Help", 115: "Home", 116: "Page Up", 117: "向前删除", 119: "End",
            121: "Page Down", 123: "←", 124: "→", 125: "↓", 126: "↑",
        ]
        for (n, code) in [82,83,84,85,86,87,88,89,91,92].enumerated() { k[code] = "数字键盘 \(n)" }
        for (i, code) in functionKeys.enumerated() { k[code] = "F\(i+1)" }
        for (i, s) in "ASDFHGZXCV_BQWERYT123465_9_078_OU_IP_LJ_K_NM".enumerated() where s != "_" {
            k[i] = String(s)
        }
        for (code, name) in [24:"=", 27:"-", 30:"]", 33:"[", 39:"'", 41:";", 42:"\\", 43:",", 44:"/", 47:".", 50:"`"] {
            k[code] = name
        }
        return k
    }()
    var valid: Bool {
        if flags == Self.gravePrefix { return key == kVK_ANSI_1 }
        guard Self.keys[key] != nil, flags & ~Int(controlKey | optionKey | shiftKey | cmdKey) == 0 else { return false }
        return Self.functionKeys.contains(key) || flags != 0
    }
    var label: String {
        if flags == Self.gravePrefix { return "~+1" }
        var s = ""
        for (code, text) in [(controlKey, "⌃"), (optionKey, "⌥"), (shiftKey, "⇧"), (cmdKey, "⌘")]
        where flags & Int(code) != 0 { s += text }
        return s + (Self.keys[key] ?? "")
    }
    init(key: Int = kVK_ANSI_1, flags: Int = Binding.gravePrefix) {
        self.key = key
        self.flags = flags
    }
    init(event: NSEvent) {
        self.init(key: Int(event.keyCode), flags: Self.modifiers(CGEventFlags(rawValue: UInt64(event.modifierFlags.rawValue))))
    }
    static func modifiers(_ flags: CGEventFlags) -> Int {
        var mask = 0
        if flags.contains(.maskShift) { mask |= Int(shiftKey) }
        if flags.contains(.maskControl) { mask |= Int(controlKey) }
        if flags.contains(.maskAlternate) { mask |= Int(optionKey) }
        if flags.contains(.maskCommand) { mask |= Int(cmdKey) }
        return mask
    }
}

final class Microphone {
    private var engine: AVAudioEngine?
    static func devices() -> [String: AudioDeviceID] {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDevices, mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain)
        var size: UInt32 = 0
        let sys = AudioObjectID(kAudioObjectSystemObject)
        guard AudioObjectGetPropertyDataSize(sys, &address, 0, nil, &size) == noErr else { return [:] }
        var ids = [AudioDeviceID](repeating: 0, count: Int(size) / 4)
        guard AudioObjectGetPropertyData(sys, &address, 0, nil, &size, &ids) == noErr else { return [:] }
        var result = [String: AudioDeviceID]()
        for id in ids {
            var streams = AudioObjectPropertyAddress(
                mSelector: kAudioDevicePropertyStreams, mScope: kAudioDevicePropertyScopeInput,
                mElement: kAudioObjectPropertyElementMain)
            guard AudioObjectGetPropertyDataSize(id, &streams, 0, nil, &size) == noErr, size > 0 else {
                continue
            }
            address.mSelector = kAudioObjectPropertyName
            var name: Unmanaged<CFString>?
            size = UInt32(MemoryLayout.size(ofValue: name))
            if AudioObjectGetPropertyData(id, &address, 0, nil, &size, &name) == noErr, let name {
                result[name.takeRetainedValue() as String] = id
            }
        }
        return result
    }
    func start(_ name: String, deliver: @escaping (Data, Double) -> Void) throws {
        stop()
        let audio = AVAudioEngine()
        let input = audio.inputNode
        if name != "系统默认" {
            guard var id = Self.devices()[name], let unit = input.audioUnit,
                AudioUnitSetProperty(
                    unit, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 0, &id, 4) == noErr
            else {
                throw ServiceError.message("所选麦克风不可用，请重新选择。")
            }
        }
        let source = input.outputFormat(forBus: 0)
        guard source.channelCount > 0, source.sampleRate > 0,
            let target = AVAudioFormat(
                commonFormat: .pcmFormatInt16, sampleRate: 16000, channels: 1, interleaved: false),
            let converter = AVAudioConverter(from: source, to: target)
        else { throw ServiceError.message("无法打开麦克风。") }
        input.installTap(onBus: 0, bufferSize: 2048, format: source) { buffer, _ in
            let size = AVAudioFrameCount(ceil(Double(buffer.frameLength) * 16000 / source.sampleRate) + 64)
            guard let out = AVAudioPCMBuffer(pcmFormat: target, frameCapacity: size) else { return }
            var used = false
            var error: NSError?
            converter.convert(to: out, error: &error) { _, status in
                if used {
                    status.pointee = .noDataNow
                    return nil
                }
                used = true
                status.pointee = .haveData
                return buffer
            }
            guard error == nil, let samples = out.int16ChannelData?[0], out.frameLength > 0 else { return }
            let n = Int(out.frameLength)
            let peak = UnsafeBufferPointer(start: samples, count: n).reduce(0) { max($0, abs(Int($1))) }
            deliver(Data(bytes: samples, count: n * 2), min(1, sqrt(Double(peak) / 20000)))
        }
        do {
            try audio.start()
            engine = audio
        } catch {
            input.removeTap(onBus: 0)
            throw error
        }
    }
    func stop() {
        if let engine {
            engine.inputNode.removeTap(onBus: 0)
            engine.stop()
        }
        engine = nil
    }
    deinit { stop() }
}

struct Target: Equatable {
    var pid: pid_t = 0
    var identity: CFHashCode = 0
    var start = 0, length = 0
    var text = ""
    var blocked = false
    var weChatWindow: AXUIElement?
    var windowChanged = false

    var stillFrontmost: Bool {
        guard let window = weChatWindow, NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else { return false }
        let app = AXUIElementCreateApplication(pid)
        AXUIElementSetMessagingTimeout(app, 0.08)
        var focused: CFTypeRef?
        return AXUIElementCopyAttributeValue(app, kAXFocusedWindowAttribute as CFString, &focused) == .success
            && focused.map { CFEqual(window, $0) } == true
    }
    func atStop(_ next: Target) -> Target {
        if next.blocked { return next }
        if weChatWindow != nil || next.weChatWindow != nil { return self == next ? next : Target() }
        return next
    }
    // QQ exposes its empty contenteditable line as a selected, zero-sized object.
    // Only collapse the exact empty-editor shape. Real selections keep their range.
    mutating func normalizeQQPlaceholder(bundle: String?, role: String?, count: Int?, selected: String?,
                                         size: CGSize?, groupOnly: Bool) {
        guard bundle == "com.tencent.qq", role == kAXTextAreaRole, start == 0, length == 1,
              count == 1, selected == "\u{fffc}", size == .zero, groupOnly else { return }
        length = 0
        text = ""
    }

    static func current(read: Bool) -> Target {
        guard AXIsProcessTrusted(), !IsSecureEventInputEnabled() else { return Target(blocked: true) }
        func attribute(_ object: AXUIElement, _ key: String) -> CFTypeRef? {
            var value: CFTypeRef?
            return AXUIElementCopyAttributeValue(object, key as CFString, &value) == .success ? value : nil
        }
        func element(_ object: AXUIElement, _ key: String) -> AXUIElement? {
            guard let obj = attribute(object, key), CFGetTypeID(obj) == AXUIElementGetTypeID() else { return nil }
            return (obj as! AXUIElement)
        }
        func secure(_ el: AXUIElement) -> Bool {
            (attribute(el, kAXSubroleAttribute) as? String)?.contains("Secure") == true
                || attribute(el, "AXProtectedContent") as? Bool == true
        }
        func range(_ el: AXUIElement) -> CFRange? {
            func decode(_ obj: CFTypeRef?) -> CFRange? {
                guard let obj, CFGetTypeID(obj) == AXValueGetTypeID() else { return nil }
                var r = CFRange()
                return AXValueGetValue(obj as! AXValue, .cfRange, &r) ? r : nil
            }
            if let r = decode(attribute(el,kAXSelectedTextRangeAttribute)) { return r }
            guard let ranges = attribute(el,kAXSelectedTextRangesAttribute) as? [AnyObject],
                  ranges.count == 1 else { return nil }
            return decode(ranges[0])
        }
        guard let foreground = NSWorkspace.shared.frontmostApplication else { return Target() }
        let front = foreground.processIdentifier
        func inspect(_ el: AXUIElement, fallback: Bool) -> Target {
            if secure(el) { return Target(blocked:true) }
            var pid: pid_t = 0
            guard AXUIElementGetPid(el,&pid) == .success, pid == front else { return Target() }
            if fallback {
                guard let role = attribute(el,kAXRoleAttribute) as? String,
                      [kAXTextAreaRole,kAXTextFieldRole,kAXComboBoxRole].contains(role),
                      attribute(el,kAXFocusedAttribute) as? Bool == true,
                      attribute(el,kAXEnabledAttribute) as? Bool != false else { return Target() }
            }
            guard let r = range(el) else { return Target() }
            guard r.location >= 0, r.length >= 0 else { return Target(blocked:true) }
            var result = Target(pid:pid,identity:CFHash(el),start:r.location,length:r.length)
            let candidate = r.location == 0 && r.length == 1 && foreground.bundleIdentifier == "com.tencent.qq"
            let role = candidate ? attribute(el, kAXRoleAttribute) as? String : nil
            let count = role == kAXTextAreaRole ? attribute(el, kAXNumberOfCharactersAttribute) as? Int : nil
            if r.length > 0 && (read || count == 1) {
                let selected = attribute(el, kAXSelectedTextAttribute) as? String
                if read {
                    guard let selected, !selected.isEmpty else { return Target(blocked:true) }
                    result.text = selected
                }
                if count == 1, selected == "\u{fffc}", attribute(el, kAXFocusedAttribute) as? Bool == true {
                    var span = r, bounds: CFTypeRef?
                    var rect = CGRect.null
                    if let arg = AXValueCreate(.cfRange, &span),
                       AXUIElementCopyParameterizedAttributeValue(el, kAXBoundsForRangeParameterizedAttribute as CFString, arg, &bounds) == .success,
                       let bounds, CFGetTypeID(bounds) == AXValueGetTypeID(),
                       AXValueGetValue(bounds as! AXValue, .cgRect, &rect),
                       let children = attribute(el, kAXChildrenAttribute) as? [AXUIElement], children.count == 1 {
                        let group = children[0]
                        let groupOnly = attribute(group, kAXRoleAttribute) as? String == kAXGroupRole
                            && (attribute(group, kAXChildrenAttribute) as? [AXUIElement])?.isEmpty == true
                        result.normalizeQQPlaceholder(bundle:foreground.bundleIdentifier, role:role, count:count,
                                                      selected:selected, size:rect.size, groupOnly:groupOnly)
                    }
                }
            }
            return result
        }
        // Some custom editors expose keyboard focus only through their application's AX tree.
        let root = AXUIElementCreateSystemWide()
        let global = element(root, kAXFocusedUIElementAttribute)
        let system = global.map { inspect($0, fallback:false) } ?? Target()
        return resolve(system) {
            let app = AXUIElementCreateApplication(front)
            AXUIElementSetMessagingTimeout(app,0.18)
            let window = element(app, kAXFocusedWindowAttribute)
            let focused = element(app, kAXFocusedUIElementAttribute)
                ?? window.flatMap { element($0, kAXFocusedUIElementAttribute) }
            guard !IsSecureEventInputEnabled() else { return Target(blocked:true) }
            guard let active = NSWorkspace.shared.frontmostApplication, active.processIdentifier == front else { return Target() }
            if let focused { return inspect(focused, fallback:true) }

            // WeChat 4 can expose only the window and its traffic lights. Never infer a selection.
            guard active.bundleIdentifier == "com.tencent.xinWeChat", global == nil, let window,
                  attribute(window, kAXSubroleAttribute) as? String == kAXStandardWindowSubrole,
                  attribute(window, kAXModalAttribute) as? Bool != true, !secure(window),
                  attribute(window, kAXMainAttribute) as? Bool == true else { return Target() }
            return Target(pid:front, weChatWindow:window)
        }
    }
    static func resolve(_ system: Target, application: () -> Target) -> Target {
        if system.blocked || system.editable { return system }
        return application()
    }
    var editable: Bool { pid > 0 && !blocked && weChatWindow == nil }

    // An AX range may represent an attachment. Keep its range to prevent overwriting it.
    var editSelection: String {
        guard length > 0, !text.unicodeScalars.contains("\u{fffc}") else { return "" }
        return text
    }

    func sameField(as other: Target) -> Bool {
        editable && other.editable && pid == other.pid && identity == other.identity
    }
}

@MainActor enum Clipboard {
    private static var pending: (version:Int, original:[NSPasteboardItem], restoreAt:DispatchTime)?
    static func finish(keep: Bool) -> Bool {
        guard let current = pending else { return false }
        pending = nil
        let board = NSPasteboard.general
        guard board.changeCount == current.version else { return false }
        if !keep {
            DispatchQueue.main.asyncAfter(deadline:current.restoreAt) {
                guard board.changeCount == current.version else { return }
                board.clearContents()
                if !current.original.isEmpty { board.writeObjects(current.original) }
            }
        }
        return true
    }
    static func copy(_ text: String) -> Bool {
        let p = NSPasteboard.general
        p.clearContents()
        return p.setString(text, forType: .string)
    }
    static func paste(_ text: String, to target: Target) -> Bool {
        guard NSWorkspace.shared.frontmostApplication?.processIdentifier == target.pid,
              !IsSecureEventInputEnabled(), pending == nil, let down = CGEvent(keyboardEventSource: nil, virtualKey: 9, keyDown: true),
            let up = CGEvent(keyboardEventSource: nil, virtualKey: 9, keyDown: false)
        else { return false }
        let p = NSPasteboard.general
        let version = p.changeCount
        var original = [NSPasteboardItem]()
        for item in p.pasteboardItems ?? [] {
            let snapshot = NSPasteboardItem()
            for type in item.types {
                guard let bytes = item.data(forType: type), snapshot.setData(bytes, forType: type) else {
                    return false
                }
            }
            original.append(snapshot)
        }
        guard !IsSecureEventInputEnabled(), NSWorkspace.shared.frontmostApplication?.processIdentifier == target.pid,
              target.weChatWindow == nil || target.stillFrontmost,
              p.changeCount == version, copy(text) else { return false }
        pending = (p.changeCount, original, .now() + 0.45)
        down.setIntegerValueField(.eventSourceUserData, value: Hotkeys.pasteMarker)
        up.setIntegerValueField(.eventSourceUserData, value: Hotkeys.pasteMarker)
        down.flags = .maskCommand
        up.flags = .maskCommand
        down.post(tap: .cghidEventTap)
        up.post(tap: .cghidEventTap)
        return true
    }
}
