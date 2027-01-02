import AppKit
import Carbon.HIToolbox

// Exercise the production insertion path without reading a real input field or clipboard.
@main @MainActor enum InsertionCheck {
    static func shortcuts() throws {
        let suite = "cc.uniseem.sayit.test." + UUID().uuidString
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = Model(preferences: defaults)
        defer { model.pause() }
        precondition(model.device.hold && model.keys.label == "⇧W")
        func press(_ code: Int, _ flags: NSEvent.ModifierFlags = []) {
            let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags,
                timestamp: 0, windowNumber: 0, context: nil, characters: "", charactersIgnoringModifiers: "",
                isARepeat: false, keyCode: UInt16(code))!
            NSApp.sendEvent(event)
        }
        model.captureShortcut(.dictation)
        press(0)
        precondition(model.recordingKey)
        for (i, code) in Binding.functionKeys.enumerated() {
            model.captureShortcut(.dictation)
            press(code, .function)
            precondition(!model.recordingKey && model.keys.label == "F\(i + 1)")
        }
        try model.applyShortcuts(activate: false)
        precondition(!model.active && Model(preferences: defaults).keys.label == "F20")
        model.captureShortcut(.dictation)
        press(49, [.control, .option])
        precondition(model.keys.label == "⌃⌥空格")
        model.captureShortcut(.paste)
        press(49, [.control, .option])
        precondition(model.recordingKey && model.pasteKey == nil)
        press(53)
        precondition(!model.recordingKey && model.pasteKey == nil)
        model.captureShortcut(.dictation)
        press(0, [.command, .control, .option, .shift])
        try model.applyShortcuts(activate: false)
        precondition(Model(preferences: defaults).keys == model.keys)
        model.captureShortcut(.paste)
        press(90, .function)
        try model.applyShortcuts(activate: false)
        precondition(Model(preferences: defaults).pasteKey?.label == "F20")
        model.captureShortcut(.dictation)
        model.endCapture()
        precondition(!model.recordingKey)
        model.pause()
        precondition(Model(preferences: defaults).device.shortcutsPaused == true)
        for (code, flags, name) in [(43, NSEvent.ModifierFlags([.control, .shift]), "⌃⇧,"),
                                    (49, .option, "⌥空格"), (123, .command, "⌘←"), (13, .shift, "⇧W")] {
            model.captureShortcut(.dictation)
            press(code, flags)
            precondition(model.keys.label == name && !model.recordingKey)
        }
        print("PASS: local key events, 20 function keys, chords, conflicts, cancellation and preferences")
    }
    static func interception() {
        let shift = Int(shiftKey)
        let comma = Binding(key: 43, flags: Int(controlKey | shiftKey))
        var matcher = ShortcutMatcher(Binding(), comma)
        var actions = [Int]()
        func send(_ id: UInt32, _ down: Bool) { actions.append(down ? Int(id) : -Int(id)) }
        func route(_ type: CGEventType, _ code: Int, _ flags: Int, repeatKey: Bool = false, secure: Bool = false) -> Bool {
            matcher.route(type, key: code, flags: flags, repeated: repeatKey, secure: secure, send: send)
        }
        precondition(!route(.keyDown, 13, 0))
        precondition(!route(.keyUp, 13, shift))
        precondition(!route(.keyDown, 13, shift, secure: true))
        precondition(!route(.keyDown, 13, shift | Int(optionKey)))
        precondition(!route(.keyDown, 13, shift, repeatKey: true))
        precondition(actions.isEmpty)
        precondition(route(.keyDown, 13, shift))
        precondition(route(.keyDown, 13, shift, repeatKey: true))
        precondition(!route(.keyDown, 12, shift))
        precondition(route(.keyUp, 13, shift))
        precondition(actions == [1,-1])
        precondition(route(.keyDown, 13, shift))
        precondition(!route(.flagsChanged, 56, 0))
        precondition(actions == [1,-1,1,-1])
        precondition(route(.keyDown, 13, 0, repeatKey: true))
        precondition(route(.keyUp, 13, 0))
        precondition(route(.keyDown, 43, comma.flags))
        matcher.interrupt(send: send)
        precondition(actions == [1,-1,1,-1,2,-2])
        precondition(!route(.keyUp, 43, 0))
        print("PASS: exact shortcut suppression, key-up order, repeats, secure input and interruption")
    }
    static func main() async {
        _ = NSApplication.shared
        try! shortcuts()
        interception()
        let model = Model()
        let caret = Target(pid: 7, identity: 11, start: 2)
        let object = Target(pid: 7, identity: 11, start: 2, length: 1, text: "\u{fffc}")
        let mixed = Target(pid: 7, identity: 11, start: 2, length: 2, text: "A\u{fffc}")
        let word = Target(pid: 7, identity: 11, start: 2, length: 1, text: "字")
        let done = Target(pid: 7, identity: 11, start: 5)
        let other = Target(pid: 7, identity: 12, start: 5)
        let text = "好🦉"
        for dest in [object, mixed] {
            let start = model.recordingStart(for: dest)
            precondition(start.Mode == "dictate" && start.Selection.isEmpty)
        }
        precondition(model.recordingStart(for: word).Mode == "edit")

        func check(_ dest: Target, _ responses: [Target], posts: Int, copy: Bool) async {
            let info = model.recordingStart(for: dest)
            let session = Speech(Service(address: ""), info, Settings(), Models())
            model.speech = session
            model.target = dest
            model.selection = info.Selection
            model.canCopy = false
            model.submitted = false
            var requests = 0, reads = 0
            model.readTarget = { read in
                precondition(!read || (reads == 0 && info.Mode == "edit"))
                defer { reads += 1 }
                return responses[min(reads, responses.count - 1)]
            }
            model.postPaste = { value in
                precondition(value == text)
                requests += 1
                return true
            }
            model.receive(Event(Kind: "result", Text: text), session)
            for _ in 0..<200 {
                if model.canCopy || model.speech == nil { break }
                try! await Task.sleep(nanoseconds: 10_000_000)
            }
            precondition(requests == posts && model.canCopy == copy)
            if copy {
                precondition(model.speech === session && model.result == text)
                if info.Mode == "dictate" { precondition(model.last == text) }
                model.cancel()
            } else {
                precondition(model.speech == nil && model.stage == "已插入")
            }
        }
        await check(object, [object], posts: 0, copy: true)
        await check(mixed, [mixed], posts: 0, copy: true)
        await check(caret, [caret], posts: 1, copy: true)
        await check(caret, [caret, other], posts: 1, copy: true)
        await check(caret, [caret, caret, done], posts: 1, copy: false)
        await check(word, [word, caret], posts: 1, copy: true)
        await check(word, [word, done], posts: 1, copy: false)
        let long = String(repeating: "长句与换行🦉\n", count: 120)
        let short = CopyLayout(text, expanded: false)
        let compact = CopyLayout(long, expanded: false)
        let expanded = CopyLayout(long, expanded: true)
        precondition(!short.expandable && compact.expandable)
        precondition(short.height < compact.height && compact.height < expanded.height)
        precondition(expanded.height < 400)

        let session = Speech(Service(address: ""), Start(), Settings(), Models())
        model.speech = session
        model.target = caret
        model.selection = ""
        model.readTarget = { _ in Target() }
        model.receive(Event(Kind: "result", Text: long), session)
        precondition(model.canCopy && model.previous.isEmpty)
        var writes = 0
        model.writeCopy = { value in
            precondition(value == long)
            writes += 1
            return writes > 1
        }
        model.copyResult()
        precondition(model.canCopy && !model.copied && model.result == long)
        model.copyResult()
        model.copyResult()
        precondition(model.copied && writes == 2)
        for _ in 0..<200 {
            if model.speech == nil { break }
            try! await Task.sleep(nanoseconds: 10_000_000)
        }
        precondition(model.speech == nil && !model.canCopy && !model.copied)
        print("PASS: selection routing, copy fallback and paste confirmation")
    }
}
