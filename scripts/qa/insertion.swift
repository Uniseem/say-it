import AppKit

// Exercise the production insertion path without reading a real input field or clipboard.
@main @MainActor enum InsertionCheck {
    static func main() async {
        _ = NSApplication.shared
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
