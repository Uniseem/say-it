import AppKit
import Carbon.HIToolbox
import SwiftUI

extension Model {
    func recordingStart(for dest: Target) -> Start {
        let passage = dest.editSelection
        return Start(
            Mode: passage.isEmpty ? "dictate" : "edit", Selection: passage,
            Style: settings.key(device.style), Format: device.format)
    }

    func keyEvent(_ id: UInt32, _ pressed: Bool) {
        guard active && !recordingKey else { return }
        if id == 2 {
            if pressed { pasteLast() }
            return
        }
        if !pressed {
            if device.hold { stop() }
            return
        }
        if speech != nil {
            if !device.hold { stop() }
            return
        }
        endTest()
        let dest = readTarget(true)
        guard !dest.blocked, dest.text.count <= 2000 else {
            message = dest.blocked ? "受保护或无法确认的输入框不能录音。" : "选区超过 2,000 字，请缩短后重试。"
            NSSound.beep()
            return
        }
        let info = recordingStart(for: dest)
        let s = Speech(service, info, settings, models)
        do {
            try mic.start(device.mic) { [weak self, weak s] bytes, peak in
                DispatchQueue.main.async {
                    guard let self, let s, self.speech === s, self.stopped == nil else { return }
                    self.level = peak
                    s.append(bytes)
                }
            }
        } catch {
            message = error.localizedDescription
            return
        }
        speech = s
        target = dest
        selection = info.Selection
        stage = selection.isEmpty ? "正在听写" : "正在修改选区"
        running = true
        expanded = false
        started = Date()
        elapsed = "00:00"
        display = "请说话…"
        previous = ""
        editBase = ""
        stopped = nil
        canRetry = false
        canLocal = false
        canCopy = false
        result = ""
        submitted = false
        noticeUntil = .distantPast
        s.event = { [weak self, weak s] e in
            guard let self, let s, self.speech === s else { return }
            self.receive(e, s)
        }
        s.begin(language: language)
        if device.startSound { NSSound(named: "Tink")?.play() }
        panel(true)
    }

    func pasteLast() {
        let dest = readTarget(false)
        guard speech == nil, !last.isEmpty, dest.editable, dest.length == 0, postPaste(last, dest) else {
            NSSound.beep()
            return
        }
        _ = finishPaste(false)
    }

    func tick() {
        guard let s = speech else { return }
        if CGEventSource.keyState(.combinedSessionState, key: 53),
           Binding.modifiers(CGEventSource.flagsState(.combinedSessionState)) == 0 {
            cancel()
            return
        }
        if target.weChatWindow != nil && !target.windowChanged && result.isEmpty && !target.stillFrontmost {
            target.windowChanged = true
        }
        if running {
            let n = Int(Date().timeIntervalSince(started))
            if n >= 300 {
                stop()
                return
            }
            let value = String(format: "%02d:%02d", n / 60, n % 60)
            if elapsed != value {
                elapsed = value
                if n >= 270 { stage = "剩余 \(300-n) 秒" }
            }
            if IsSecureEventInputEnabled() {
                cancel()
                message = "已切换到敏感输入框，录音已取消。"
            }
        } else if let stopped, selection.isEmpty, !s.local.isEmpty, result.isEmpty, !canLocal,
            Date().timeIntervalSince(stopped) > 3
        {
            canLocal = true
            panel(true)
        }
        s.checkTimeout()
    }

    func stop() {
        guard running, let s = speech else { return }
        running = false
        stopped = Date()
        mic.stop()
        level = 0
        stage = "正在识别"
        if selection.isEmpty {
            target = target.atStop(readTarget(false))
            if target.blocked {
                cancel()
                message = "输入目标受保护，已取消。"
                return
            }
        }
        if device.endSound { NSSound(named: "Pop")?.play() }
        s.stop()
    }

    func updateText(_ text: String, from: String = "", hold: Double = 0.42) {
        guard !text.isEmpty else { return }
        revision += 1
        let id = revision
        previous = from == text ? "" : from
        display = text
        panel(true)
        if !previous.isEmpty {
            DispatchQueue.main.asyncAfter(deadline: .now() + hold) { [weak self] in
                guard let self, self.revision == id else { return }
                self.previous = ""
                self.panel(true)
            }
        }
    }
    func receive(_ e: Event, _ s: Speech) {
        switch e.Kind {
        case "local": if s.raw.isEmpty { updateText(e.Text) }
        case "asr":
            let text = s.transcript
            updateText(text, from: display == "请说话…" || text.hasPrefix(display) ? "" : display)
        case "segment": updateText(s.transcript, from: display, hold: 0.68)
        case "editing":
            stage = "正在整理"
            editBase = selection.isEmpty ? s.transcript : selection
        case "preview": updateText(e.Text, from: editBase)
        case "offline", "recovering", "notice": stage = e.Text
        case "retry", "error", "empty":
            stop()
            stage = e.Text
            canRetry = e.Kind == "retry"
            canLocal = selection.isEmpty && !s.local.isEmpty
            panel(true)
        case "result": insert(e.Text)
        default: break
        }
    }
    func useLocal() {
        guard let s = speech, canLocal, selection.isEmpty, !s.local.isEmpty, result.isEmpty else { return }
        s.cancel()
        submitted = true
        insert(s.local)
    }
    func insert(_ text: String) {
        guard let s = speech, result.isEmpty, !text.isEmpty else { return }
        result = text
        canRetry = false
        canLocal = false
        updateText(text, from: selection.isEmpty ? s.transcript : selection, hold: 0.65)
        if selection.isEmpty {
            last = text
            refreshTray()
        }
        let now = readTarget(!selection.isEmpty)
        if target.weChatWindow != nil, now == target, !now.blocked, selection.isEmpty, s.start.Mode == "dictate" {
            if postPaste(text, now) { unconfirmed(s) }
            else { fallback(s, reason:"无法准备剪贴板") }
            return
        }
        guard target.editable, now.editable else {
            fallback(s, reason:"未找到可用的输入框")
            return
        }
        guard now == target, !selection.isEmpty || now.length == 0 else {
            fallback(s, reason:"输入框、光标或选区已变化")
            return
        }
        guard postPaste(text, now) else {
            fallback(s, reason:"无法准备剪贴板")
            return
        }
        checkingPaste = true
        stage = selection.isEmpty ? "正在确认插入" : "正在确认替换"
        // Posting Command-V only queues an event. AX offsets use UTF-16 code units.
        let expected = now.start + text.utf16.count
        Task { [weak self] in
            for delay in [60, 90, 150, 200] {
                try? await Task.sleep(nanoseconds: UInt64(delay) * 1_000_000)
                guard let self, self.speech === s else { return }
                let after = self.readTarget(false)
                guard now.sameField(as: after) else { break }
                if after.length == 0 && after.start == expected {
                    self.pasted(s)
                    return
                }
            }
            guard let self, self.speech === s else { return }
            self.unconfirmed(s)
        }
    }
    func acknowledge(_ s: Speech, _ outcome: String) {
        guard !submitted else { return }
        submitted = true
        if localMode {
            if let edit = LocalEdit(s.start.Mode, outcome, s.start.Selection, s.raw, result) { startReview(edit) }
        } else { s.record(outcome, result) }
    }
    func unconfirmed(_ s: Speech) {
        checkingPaste = false
        guard finishPaste(true) else {
            fallback(s, reason:"剪贴板已变化，请核对输入框")
            return
        }
        acknowledge(s, "copy")
        stage = "可能没有插入，已复制到剪贴板"
        pasteNotice = true
        panel(true)
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.8) { [weak self] in
            if self?.speech === s { self?.cancel() }
        }
    }
    func pasted(_ s: Speech) {
        checkingPaste = false
        _ = finishPaste(false)
        acknowledge(s, "applied")
        stage = "已插入"
        DispatchQueue.main.asyncAfter(deadline: .now() + (previous.isEmpty ? 0.18 : 0.78)) { [weak self] in
            if self?.speech === s { self?.cancel() }
        }
    }
    func fallback(_ s: Speech, reason: String) {
        acknowledge(s, "copy")
        revision += 1
        previous = ""
        canCopy = true
        stage = reason
        panel(true)
    }
    func copyResult() {
        guard let s = speech, canCopy, !copied, !result.isEmpty else { return }
        guard writeCopy(result) else {
            stage = "复制失败，请重试"
            return
        }
        copied = true
        stage = "已复制到剪贴板"
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.65) { [weak self] in
            if self?.speech === s { self?.cancel() }
        }
    }
    func cancel() {
        guard let s = speech else { return }
        speech = nil
        if checkingPaste { _ = finishPaste(false) }
        checkingPaste = false
        pasteNotice = false
        running = false
        mic.stop()
        s.cancel()
        acknowledge(s, "cancel")
        revision += 1
        display = ""
        previous = ""
        canCopy = false
        copied = false
        selection = ""
        result = ""
        editBase = ""
        level = 0
        target = Target()
        panel(false)
    }
}

func styledText(_ old: String, _ new: String, expanded: Bool) -> AttributedString {
    if old.isEmpty || old == new { return AttributedString(expanded ? new : String(new.suffix(90))) }
    let x = Array(old)
    let y = Array(new)
    var left = 0
    var right = 0
    while left < min(x.count, y.count) && x[left] == y[left] { left += 1 }
    while left + right < min(x.count, y.count) && x[x.count - right - 1] == y[y.count - right - 1] {
        right += 1
    }
    var result = AttributedString(String(y.prefix(left).suffix(expanded ? left : 20)))
    let before = Array(x[left..<(x.count - right)])
    let after = Array(y[left..<(y.count - right)])
    func append(_ s: String, _ mode: Int) {
        var part = AttributedString(s)
        if mode < 0 {
            part.foregroundColor = Color.red
            part.strikethroughStyle = .single
            part.backgroundColor = Color.red.opacity(0.13)
        }
        if mode > 0 {
            part.foregroundColor = Color.green
            part.backgroundColor = Color.green.opacity(0.15)
        }
        result.append(part)
    }
    if before.count * after.count <= 65536 && !before.isEmpty && !after.isEmpty {
        let diff = after.difference(from: before)
        var removed = Set<Int>()
        var added = Set<Int>()
        for change in diff {
            switch change {
            case .remove(let i, _, _): removed.insert(i)
            case .insert(let j, _, _): added.insert(j)
            }
        }
        var i = 0
        var j = 0
        while i < before.count || j < after.count {
            if removed.contains(i) {
                append(String(before[i]), -1)
                i += 1
            } else if added.contains(j) {
                append(String(after[j]), 1)
                j += 1
            } else if j < after.count {
                append(String(after[j]), 0)
                i += 1
                j += 1
            } else {
                break
            }
        }
    } else {
        append(String(before.prefix(expanded ? before.count : 22)), -1)
        append(String(after.prefix(expanded ? after.count : 42)), 1)
    }
    append(String(y.suffix(right).prefix(expanded ? right : 18)), 0)
    return result
}
