import AppKit
import Carbon.HIToolbox

// Retain only matched shortcuts. Keyboard text never enters the matcher.
struct ShortcutMatcher {
    let record: Binding
    let paste: Binding?
    private var held: [Int: UInt32] = [:]

    init(_ record: Binding, _ paste: Binding?) {
        self.record = record
        self.paste = paste
    }

    mutating func route(_ type: CGEventType, key: Int, flags: Int, repeated: Bool,
                        secure: Bool, send: (UInt32, Bool) -> Void) -> Bool {
        if type == .flagsChanged {
            for (code, id) in held where id != 0 {
                let required = id == 1 ? record.flags : (paste?.flags ?? 0)
                if flags & required != required {
                    // The main key is still down. Consume its repeats until its physical release.
                    held[code] = 0
                    send(id, false)
                }
            }
            return false
        }
        if type == .keyUp {
            guard let id = held.removeValue(forKey: key) else { return false }
            if id != 0 { send(id, false) }
            return true
        }
        guard type == .keyDown else { return false }
        if held[key] != nil { return true }
        guard !secure, !repeated else { return false }
        let keyPress = Binding(key: key, flags: flags)
        let id: UInt32
        if keyPress == record { id = 1 }
        else if keyPress == paste { id = 2 }
        else { return false }
        held[key] = id
        send(id, true)
        return true
    }

    mutating func interrupt(send: (UInt32, Bool) -> Void) {
        for id in held.values where id != 0 { send(id, false) }
        held.removeAll()
    }
}

final class Hotkeys {
    static let pasteMarker: Int64 = 0x534159495450
    private var tap: CFMachPort?
    private var source: CFRunLoopSource?
    private var matcher: ShortcutMatcher?
    var action: (UInt32, Bool) -> Void = { _, _ in }
    var enabled: Bool {
        guard let tap, CFMachPortIsValid(tap) else { return false }
        return CGEvent.tapIsEnabled(tap: tap)
    }

    static func validate(_ record: Binding, _ paste: Binding?) throws {
        guard record.valid, paste?.valid != false else { throw ServiceError.message("请选择有效的快捷键。") }
        guard record != paste else { throw ServiceError.message("录音和粘贴不能使用相同的快捷键。") }
    }

    func register(_ record: Binding, _ paste: Binding?) throws {
        try Self.validate(record, paste)
        if !enabled {
            clear()
            let events = [CGEventType.keyDown, .keyUp, .flagsChanged].reduce(CGEventMask(0)) {
                $0 | (CGEventMask(1) << $1.rawValue)
            }
            guard let port = CGEvent.tapCreate(
                tap: .cgSessionEventTap, place: .headInsertEventTap, options: .defaultTap,
                eventsOfInterest: events, callback: { _, type, event, ptr in
                    guard let ptr else { return Unmanaged.passUnretained(event) }
                    let owner = Unmanaged<Hotkeys>.fromOpaque(ptr).takeUnretainedValue()
                    return owner.consume(type, event) ? nil : Unmanaged.passUnretained(event)
                }, userInfo: Unmanaged.passUnretained(self).toOpaque()
            ), let runSource = CFMachPortCreateRunLoopSource(nil, port, 0) else {
                throw ServiceError.message("快捷键未启用，请在系统设置的“隐私与安全性”中检查 Say It 的辅助功能权限。")
            }
            tap = port
            source = runSource
            CFRunLoopAddSource(CFRunLoopGetMain(), runSource, .commonModes)
            CGEvent.tapEnable(tap: port, enable: true)
            guard enabled else {
                clear()
                throw ServiceError.message("系统未启用快捷键，请检查辅助功能权限后重试。")
            }
        }
        matcher = ShortcutMatcher(record, paste)
    }

    private func consume(_ type: CGEventType, _ event: CGEvent) -> Bool {
        if type == .tapDisabledByTimeout || type == .tapDisabledByUserInput {
            matcher?.interrupt(send: action)
            if let tap { CGEvent.tapEnable(tap: tap, enable: true) }
            return false
        }
        if event.getIntegerValueField(.eventSourceUserData) == Self.pasteMarker { return false }
        let code = Int(event.getIntegerValueField(.keyboardEventKeycode))
        if type != .flagsChanged && code != matcher?.record.key && code != matcher?.paste?.key { return false }
        return matcher?.route(type, key: code, flags: Binding.modifiers(event.flags),
                              repeated: event.getIntegerValueField(.keyboardEventAutorepeat) != 0,
                              secure: IsSecureEventInputEnabled(), send: action) ?? false
    }

    func clear() {
        matcher = nil
        if let source { CFRunLoopRemoveSource(CFRunLoopGetMain(), source, .commonModes) }
        if let tap { CFMachPortInvalidate(tap) }
        source = nil
        tap = nil
    }

    deinit { clear() }
}
