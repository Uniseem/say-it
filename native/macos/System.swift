import AVFoundation
import AppKit
import ApplicationServices
import Carbon.HIToolbox
import CoreAudio

struct Binding: Codable, Equatable {
    var key = 49
    var flags = Int(optionKey | shiftKey)
    static let functionKeys = [
        122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111, 105, 107, 113, 106, 64, 79, 80, 90,
    ]
    static let presets = [Binding(), Binding(key: 49, flags: Int(controlKey | optionKey)),
                          Binding(key: 49, flags: Int(controlKey | shiftKey))]
    static let keys: [Int: String] = {
        var k = [49: "空格"]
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
        guard Self.keys[key] != nil, flags & ~Int(controlKey | optionKey | shiftKey | cmdKey) == 0 else { return false }
        return Self.functionKeys.contains(key) || flags != 0
    }
    var label: String {
        var s = ""
        for (code, text) in [(controlKey, "⌃"), (optionKey, "⌥"), (shiftKey, "⇧"), (cmdKey, "⌘")]
        where flags & Int(code) != 0 { s += text }
        return s + (Self.keys[key] ?? "")
    }
    init(key: Int = 49, flags: Int = Int(optionKey | shiftKey)) {
        self.key = key
        self.flags = flags
    }
    init(event: NSEvent) {
        key = Int(event.keyCode)
        flags = 0
        for (flag, code) in [
            (NSEvent.ModifierFlags.control, controlKey), (.option, optionKey), (.shift, shiftKey),
            (.command, cmdKey),
        ] where event.modifierFlags.contains(flag) { flags |= Int(code) }
    }
}

final class Hotkeys {
    private var handler: EventHandlerRef?
    private var references = [EventHotKeyRef]()
    var action: (UInt32, Bool) -> Void = { _, _ in }
    init() {
        var events = [
            EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed)),
            EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyReleased)),
        ]
        InstallEventHandler(
            GetApplicationEventTarget(),
            { _, event, ptr in
                guard let event, let ptr else { return OSStatus(eventNotHandledErr) }
                var id = EventHotKeyID()
                guard
                    GetEventParameter(
                        event, EventParamName(kEventParamDirectObject), EventParamType(typeEventHotKeyID),
                        nil,
                        MemoryLayout<EventHotKeyID>.size, nil, &id) == noErr, id.signature == 0x5341_5949
                else { return OSStatus(eventNotHandledErr) }
                Unmanaged<Hotkeys>.fromOpaque(ptr).takeUnretainedValue().action(
                    id.id, GetEventKind(event) == kEventHotKeyPressed)
                return noErr
            }, 2, &events, Unmanaged.passUnretained(self).toOpaque(), &handler)
    }
    func register(_ shortcut: Binding, _ paste: Binding?) throws {
        guard shortcut != paste else { throw ServiceError.message("录音和粘贴不能使用相同的快捷键。") }
        clear()
        for (i, item) in [shortcut, paste].enumerated() {
            guard let b = item else { continue }
            var ref: EventHotKeyRef?
            guard b.valid,
                RegisterEventHotKey(
                    UInt32(b.key), UInt32(b.flags), EventHotKeyID(signature: 0x5341_5949, id: UInt32(i + 1)),
                    GetApplicationEventTarget(), 0, &ref) == noErr, let ref
            else {
                clear()
                throw ServiceError.message("快捷键无效或已被占用，请选择其他组合。")
            }
            references.append(ref)
        }
    }
    func clear() {
        for ref in references { UnregisterEventHotKey(ref) }
        references.removeAll()
    }
    deinit {
        clear()
        if let handler { RemoveEventHandler(handler) }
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
    static func current(read: Bool) -> Target {
        guard AXIsProcessTrusted(), !IsSecureEventInputEnabled() else { return Target(blocked: true) }
        func attribute(_ object: AXUIElement, _ key: String) -> CFTypeRef? {
            var value: CFTypeRef?
            return AXUIElementCopyAttributeValue(object, key as CFString, &value) == .success ? value : nil
        }
        guard let obj = attribute(AXUIElementCreateSystemWide(), kAXFocusedUIElementAttribute),
            CFGetTypeID(obj) == AXUIElementGetTypeID()
        else { return Target() }
        let el = obj as! AXUIElement
        if (attribute(el, kAXSubroleAttribute) as? String)?.contains("Secure") == true {
            return Target(blocked: true)
        }
        guard let value = attribute(el, kAXSelectedTextRangeAttribute),
            CFGetTypeID(value) == AXValueGetTypeID()
        else { return Target() }
        var r = CFRange()
        var pid: pid_t = 0
        guard AXUIElementGetPid(el, &pid) == .success, AXValueGetValue(value as! AXValue, .cfRange, &r),
            r.location >= 0, r.length >= 0
        else { return Target(blocked: true) }
        var result = Target(pid: pid, identity: CFHash(el), start: r.location, length: r.length)
        if read && r.length > 0 {
            guard let text = attribute(el, kAXSelectedTextAttribute) as? String, !text.isEmpty else {
                return Target(blocked: true)
            }
            result.text = text
        }
        return result
    }
    var editable: Bool { pid > 0 && !blocked }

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
    private static var restoring = false
    static func copy(_ text: String) -> Bool {
        let p = NSPasteboard.general
        p.clearContents()
        return p.setString(text, forType: .string)
    }
    static func paste(_ text: String) -> Bool {
        guard !restoring, let down = CGEvent(keyboardEventSource: nil, virtualKey: 9, keyDown: true),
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
        guard p.changeCount == version, copy(text) else { return false }
        let inserted = p.changeCount
        restoring = true
        down.flags = .maskCommand
        up.flags = .maskCommand
        down.post(tap: .cghidEventTap)
        up.post(tap: .cghidEventTap)
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.45) {
            defer { restoring = false }
            if p.changeCount == inserted {
                p.clearContents()
                if !original.isEmpty { p.writeObjects(original) }
            }
        }
        return true
    }
}
