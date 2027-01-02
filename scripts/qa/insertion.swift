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
        precondition(model.device.hold && model.keys.label == "~+1")
        func press(_ code: Int, _ flags: NSEvent.ModifierFlags = []) {
            let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags,
                timestamp: 0, windowNumber: 0, context: nil, characters: "", charactersIgnoringModifiers: "",
                isARepeat: false, keyCode: UInt16(code))!
            NSApp.sendEvent(event)
        }
        model.captureShortcut(.dictation)
        press(50)
        press(18)
        precondition(!model.recordingKey && model.keys == Binding())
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
        var matcher = ShortcutMatcher(Binding(key:13,flags:shift), comma)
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
        matcher = ShortcutMatcher(Binding(),comma)
        var replays=0
        func chord(_ type:CGEventType,_ key:Int,_ repeating:Bool=false)->Bool {
            matcher.route(type,key:key,flags:0,repeated:repeating,secure:false,replayGrave:{replays+=1},send:send)
        }
        actions.removeAll()
        precondition(chord(.keyDown,50) && chord(.keyUp,50) && replays==1)
        precondition(!chord(.keyDown,18) && !chord(.keyUp,18))
        precondition(!chord(.keyDown,48) && !chord(.keyDown,13))
        for first in [18,50] {
            precondition(chord(.keyDown,50) && chord(.keyDown,50,true) && chord(.keyDown,18))
            precondition(chord(.keyDown,18,true) && chord(.keyUp,first))
            precondition(actions.last == (first==18 ? -1:1))
            precondition(chord(.keyUp,first==18 ? 50:18))
        }
        precondition(actions==[1,-1,1,-1] && replays==1)
        precondition(chord(.keyDown,50) && !chord(.keyDown,0) && chord(.keyUp,50) && replays==2)
        precondition(!route(.keyDown,50,shift) && !route(.keyDown,50,0,secure:true))
        print("PASS: grave + 1, both release orders, one trigger per chord and prefix replay")
        print("PASS: exact shortcut suppression, key-up order, repeats, secure input and interruption")
    }
    static func main() async {
        _ = NSApplication.shared
        try! shortcuts()
        let file=DesktopRelease.Asset(name:DesktopRelease.package, digest:"sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", size:3, state:"uploaded")
        let latest=DesktopRelease(tag_name:"v0.1.10",draft:false,prerelease:false,assets:[file])
        precondition(latest.candidate(after:"0.1.9") != nil && latest.candidate(after:"0.1.10") == nil)
        precondition(DesktopRelease.version("0.1.11/invalid")==nil)
        precondition(DesktopRelease(tag_name:"v0.2.0",draft:false,prerelease:true,assets:[file]).candidate(after:"0.1.5")==nil)
        let tmp=FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try! FileManager.default.createDirectory(at:tmp,withIntermediateDirectories:false)
        defer {try? FileManager.default.removeItem(at:tmp)}
        let a=tmp.appendingPathComponent("old"), b=tmp.appendingPathComponent("new")
        try! Data("abc".utf8).write(to:b)
        try! DesktopRelease.verify(b,file)
        for bad in ["ab","abd","abcd"] {
            try! Data(bad.utf8).write(to:a)
            precondition((try? DesktopRelease.verify(a,file))==nil)
        }
        try! DesktopRelease.swap(a,b)
        precondition((try? String(contentsOf:a,encoding:.utf8))=="abc")
        try! DesktopRelease.swap(a,b)
        precondition((try? String(contentsOf:a,encoding:.utf8))=="abcd")
        print("PASS: stable update selection, checksum, replacement and rollback")
        precondition(Device().style == "正式" && Settings.presets == ["正式","自然","简洁","文言文"])
        let styles = Settings(Styles:["id":Style(Name:"文言文",Instruction:"custom")])
        precondition(styles.key("文言文（自定义）") == "id" && styles.key("文言文") == "文言文")
        var local = try! JSONDecoder().decode(Models.self,from:Data("{}".utf8))
        precondition(local.StreamModel == "qwen-audio-4-asr-streaming" && local.FileModel == "qwen-audio-4-asr")
        precondition((try? local.validate()) == nil)
        local.ASRKey = "fixture"
        local.LLMKey = "fixture"
        try! local.validate()
        local.StreamModel = " "
        precondition((try? local.validate()) == nil)
        precondition(LocalEdit("dictate","applied","a","b","c") == nil && LocalEdit("edit","copy","a","b","c") == nil)
        let row = LocalEdit("edit","applied","Git tea","拼成 G I T E A","Gitea")!
        let batch = Array(repeating:row,count:10)
        let valid = Spelling(position:1, word:"Gitea")
        let proposals = [valid,valid,Spelling(position:0, word:"Gitea"),Spelling(position:2,word:"absent")]
        let learned = LocalAgent.apply(proposals,to:[Term(Word:"Gitea",Enabled:false)],batch:batch)
        precondition(learned.count == 1 && learned[0].Count == 1 && !learned[0].Enabled)
        precondition(LocalAgent.apply(proposals,to:[],batch:Array(batch.prefix(9))).isEmpty)
        precondition(LocalAgent.compact((0...200).map {Term(Word:String($0))}).count == 200)
        print("PASS: local profiles, styles, eligibility, learning and dictionary limit")
        if let base = ProcessInfo.processInfo.environment["SAYIT_TEST_AGENT_BASE"] {
            let path = URL(fileURLWithPath:CommandLine.arguments[0]).deletingLastPathComponent().appendingPathComponent("Say It.app/Contents")
            let prompts = try! JSONDecoder().decode([String:String].self,from:Data(contentsOf:path.appendingPathComponent("Resources/editor.json")))
            let plain = LocalEdit("edit","applied","你好","翻译成英文","Hello")!
            let sample = [row] + Array(repeating:plain,count:9)
            let cfg = Models(ASRKey:"fixture",Base:base,LLMKey:ProcessInfo.processInfo.environment["SAYIT_TEST_AGENT_KEY"] ?? "fixture")
            do {
                let proposals = try await LocalAgent.review(sample,models:cfg,binary:path.appendingPathComponent("Helpers/codex"),prompts:prompts)
                let result = LocalAgent.apply(proposals,to:[],batch:sample)
                guard result.map(\.Word) == ["Gitea"] else { print("Unexpected agent output");exit(1) }
                print("PASS: isolated Codex CLI review")
            } catch { print("Local review failed");exit(1) }
        }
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

        let protected = Target(blocked:true)
        let appCaret = Target.resolve(Target()) { caret }
        precondition(appCaret == caret)
        precondition(Target.resolve(protected) { fatalError("Protected focus must not fall back") }.blocked)
        precondition(Target.resolve(word) { fatalError("An existing selection must win") } == word)
        precondition(Target.resolve(Target()) { protected }.blocked)
        func check(_ dest: Target, _ responses: [Target], posts: Int, copy: Bool,
                   clipboard: Bool = true, reason: String? = nil, keep: Bool = false, owned: Bool = true) async {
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
            var finished: [Bool] = []
            var noticeStarted: Date?
            model.finishPaste = { retain in
                finished.append(retain)
                return owned
            }
            model.postPaste = { value, target in
                precondition(value == text && target == dest)
                requests += 1
                return clipboard
            }
            model.receive(Event(Kind: "result", Text: text), session)
            for _ in 0..<320 {
                if model.pasteNotice && noticeStarted == nil { noticeStarted = Date() }
                if model.canCopy || model.speech == nil { break }
                try! await Task.sleep(nanoseconds: 10_000_000)
            }
            precondition(requests == posts && model.canCopy == copy)
            precondition(finished == (posts > 0 && clipboard ? [keep] : []))
            if let reason { precondition(model.stage == reason) }
            if copy {
                precondition(model.speech === session && model.result == text)
                if info.Mode == "dictate" { precondition(model.last == text) }
                model.cancel()
            } else if keep {
                precondition(model.speech == nil && !model.pasteNotice && model.stage == "可能没有插入，已复制到剪贴板")
                precondition(noticeStarted != nil && Date().timeIntervalSince(noticeStarted!) >= 1.45)
            } else {
                precondition(model.speech == nil && model.stage == "已插入")
            }
        }
        let weChat = Target(pid:7, weChatWindow:AXUIElementCreateApplication(7))
        let different = Target(pid:7, weChatWindow:AXUIElementCreateApplication(8))
        precondition(!weChat.editable && weChat.editSelection.isEmpty)
        precondition(weChat.atStop(weChat) == weChat && weChat.atStop(different) == Target())
        precondition(weChat.atStop(protected).blocked && weChat.atStop(caret) == Target())
        precondition(Target().atStop(weChat) == Target() && caret.atStop(weChat) == Target())
        var interrupted = weChat
        interrupted.windowChanged = true
        precondition(interrupted.atStop(weChat) == Target())
        await check(interrupted, [weChat], posts:0, copy:true)
        await check(weChat, [weChat], posts:1, copy:false, keep:true)
        await check(weChat, [different], posts:0, copy:true)
        await check(weChat, [protected], posts:0, copy:true)
        await check(weChat, [weChat], posts:1, copy:true, clipboard:false, reason:"无法准备剪贴板")
        await check(word, [weChat], posts:0, copy:true)
        print("PASS: one WeChat paste, transient notice, protected controls and window changes")
        await check(appCaret, [appCaret,done], posts:1, copy:false)
        await check(caret, [Target()], posts:0, copy:true, reason:"未找到可用的输入框")
        await check(caret, [other], posts:0, copy:true, reason:"输入框、光标或选区已变化")
        await check(caret, [caret], posts:1, copy:true, clipboard:false, reason:"无法准备剪贴板")
        await check(caret, [protected], posts:0, copy:true)
        func qq(_ bundle: String = "com.tencent.qq", role: String = kAXTextAreaRole, count: Int = 1,
                value: String = "\u{fffc}", size: CGSize = .zero, emptyGroup: Bool = true,
                read: Bool = false) -> Target {
            var dest = Target(pid:7, identity:11, start:0, length:1, text:read ? value : "")
            dest.normalizeQQPlaceholder(bundle:bundle, role:role, count:count, selected:value,
                                        size:size, groupOnly:emptyGroup)
            return dest
        }
        let empty = qq(read:true)
        precondition(empty.length == 0 && empty.text.isEmpty && model.recordingStart(for:empty).Mode == "dictate")
        let released = empty.atStop(qq())
        await check(released, [qq(),Target(pid:7,identity:11,start:3)], posts:1, copy:false)
        await check(released, [qq(),qq()], posts:1, copy:false, keep:true)
        for actual in [qq("other"),qq(role:kAXTextFieldRole),qq(count:2),qq(value:"字"),
                       qq(size:CGSize(width:20,height:20)),qq(emptyGroup:false)] {
            precondition(actual.length == 1)
            await check(released,[actual],posts:0,copy:true)
        }
        precondition(qq(value:"字",read:true).editSelection == "字")
        print("PASS: QQ empty editor, attachment protection and selection changes")
        await check(object, [object], posts: 0, copy: true)
        await check(mixed, [mixed], posts: 0, copy: true)
        await check(caret, [caret], posts: 1, copy: false, keep:true)
        await check(caret, [caret, other], posts:1, copy:true, reason:"剪贴板已变化，请核对输入框", keep:true, owned:false)
        await check(caret, [caret, other], posts: 1, copy: false, keep:true)
        await check(caret, [caret, caret, done], posts: 1, copy: false)
        await check(word, [word, caret], posts: 1, copy: false, keep:true)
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
        for _ in 0..<320 {
            if model.speech == nil { break }
            try! await Task.sleep(nanoseconds: 10_000_000)
        }
        precondition(model.speech == nil && !model.canCopy && !model.copied)
        print("PASS: selection routing, copy fallback and paste confirmation")
    }
}
