import AVFoundation
import AppKit
import Carbon.HIToolbox
import SwiftUI

enum Page: String, Identifiable, CaseIterable {
    case home = "首页"
    case input = "录音与快捷键"
    case writing = "写作与格式"
    case dictionary = "个人词典"
    case server = "服务与同步"
    case trial = "练习听写"
    case help = "使用指南"
    var id: String { rawValue }
    var icon: String {
        switch self {
        case .home: return "house"
        case .input: return "mic"
        case .writing: return "square.and.pencil"
        case .dictionary: return "book"
        case .server: return "icloud"
        case .trial: return "play.circle"
        case .help: return "questionmark.circle"
        }
    }
}
struct Device: Codable {
    var address = "http://127.0.0.1:27863", style = "正式", format = "纯文本", mic = "系统默认"
    var hold = true, configured = false, startSound = false, endSound = false
    var shortcut = Binding(), paste: Binding?
    var shortcutsPaused: Bool?
    var rememberLocal: Bool?
}

@MainActor final class Model: ObservableObject {
    private let preferences: UserDefaults
    @Published var device: Device {
        didSet {
            if let data = try? JSONEncoder().encode(device) {
                preferences.set(data, forKey: "device")
            }
        }
    }
    @Published var page: Page? = .home
    @Published var models = Models()
    @Published var localMode = false
    var ready: Bool {localMode || !service.token.isEmpty}
    @Published var setup = 0
    @Published var password = ""
    @Published var address = ""
    @Published var message = ""
    @Published var busy = false
    @Published var settings = Settings()
    @Published var draft = ""
    @Published var versions = [Settings]()
    @Published var agent = ""
    var reviewTask: Task<Void,Never>?
    var retryReview = Date.distantPast
    @Published var pending: Settings?
    @Published var active = false
    @Published var testing = false
    @Published var level = 0.0
    @Published var keys = Binding()
    @Published var pasteKey: Binding?
    @Published var capturing: ShortcutSlot?
    var recordingKey: Bool { capturing != nil }
    private var shortcutMonitor: Any?
    private var resignObserver: NSObjectProtocol?
    private var waitingForPermission = false
    @Published var stage = ""
    @Published var display = ""
    @Published var previous = ""
    @Published var selection = ""
    @Published var last = ""
    @Published var elapsed = ""
    @Published var running = false
    @Published var canRetry = false
    @Published var pasteNotice = false
    @Published var canCopy = false
    @Published var copied = false
    @Published var canLocal = false
    @Published var expanded = false
    var changeWindow: (Bool) -> Void = { _ in }
    var panel: ((Bool) -> Void) = { _ in }
    var refreshTray: () -> Void = {}
    let hotkeys = Hotkeys(), mic = Microphone()
    var service = Service(address: "")
    var speech: Speech?, target = Target()
    var readTarget: (Bool) -> Target = Target.current(read:)
    var postPaste: (String, Target) -> Bool = Clipboard.paste
    var finishPaste: (Bool) -> Bool = Clipboard.finish
    var checkingPaste = false
    var writeCopy: (String) -> Bool = Clipboard.copy
    var started = Date(), stopped: Date?, noticeUntil = Date.distantPast
    var revision = 0
    var submitted = false, result = "", editBase = "", generation = 0
    var timer: Timer?, syncTimer: Timer?, prefTask: Task<Void, Never>?
    var compact: Bool { setup < 5 }
    var language: String { settings.Language.isEmpty ? "zh-Hans" : settings.Language }
    init(preferences: UserDefaults = .standard) {
        self.preferences = preferences
        let data = preferences.data(forKey: "device") ?? Data()
        let v = (try? JSONDecoder().decode(Device.self, from: data)) ?? Device()
        device = v
        keys = v.shortcut
        pasteKey = v.paste
        address = v.address
        setup = 0
        hotkeys.action = { [weak self] id, pressed in
            DispatchQueue.main.async { self?.keyEvent(id, pressed) }
        }
    }
    func beginUpdates() {
        timer = Timer.scheduledTimer(withTimeInterval: 0.12, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.tick() }
        }
        syncTimer = Timer.scheduledTimer(withTimeInterval: 7, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.checkShortcutStatus(); self?.refresh(silent: true)
                if let self, self.localMode, self.retryReview != .distantPast, self.retryReview <= Date() { self.startReview() }
            }
        }
    }
    func alert(_ title: String, _ detail: String, _ action: String) -> Bool {
        let a = NSAlert()
        a.messageText = title
        a.informativeText = detail
        a.addButton(withTitle: action)
        a.addButton(withTitle: "取消")
        return a.runModal() == .alertFirstButtonReturn
    }
    func openConsole() {
        do { if let url = URL(string: try Service.normalize(address)) { NSWorkspace.shared.open(url) } } catch
        { message = error.localizedDescription }
    }
    func perform(_ action: @escaping () async throws -> Void) {
        guard !busy else {
            message = "正在同步，请稍后重试。"
            return
        }
        busy = true
        message = ""
        Task {
            defer { busy = false }
            do { try await action() } catch { message = error.localizedDescription }
        }
    }
    func restoreLocal() {
        guard device.rememberLocal == true else { return }
        do {
            let profile = try Profile.load()
            try profile.models.validate()
            enterLocal(profile)
        } catch {
            setup = 1
            message = error.localizedDescription
        }
    }
    func useLocal(_ value:Models) throws {
        try value.validate()
        var profile = try Profile.load()
        profile.replaceModels(value)
        try profile.save()
        device.rememberLocal = true
        enterLocal(profile)
    }
    private func enterLocal(_ profile: Profile) {
        reviewTask?.cancel()
        reviewTask = nil
        retryReview = .distantPast
        localMode = true
        models = profile.models
        apply(profile.settings)
        startReview()
        if setup < 2 {
            setup = device.configured ? 5 : 2
            page = .home
            if device.configured { changeWindow(true); resumeShortcuts() }
        }
        refreshTray()
    }
    func login() {
        guard !password.isEmpty else {
            message = "请输入登录密码。"
            return
        }
        perform { [self] in
            let url = try Service.normalize(address)
            if url.hasPrefix("http://") && !alert("继续使用 HTTP？", "密码、模型密钥和文字将通过未加密的连接传输。", "继续连接") { return }
            var s = Service(address: url)
            let body = try JSONSerialization.data(withJSONObject:["Password": password, "Desktop": true])
            password = ""
            let auth: [String: String] = try await s.read("login", body)
            guard let token = auth["token"], !token.isEmpty else { throw ServiceError.message("未收到有效登录凭据。") }
            s.token = token
            let profile = try await s.sync(Profile.load())
            try profile.models.validate()
            try profile.save()
            device.rememberLocal = false
            models = profile.models
            let v = profile.settings
            localMode = false
            service = s
            address = url
            device.address = url
            apply(v)
            setup = device.configured ? 5 : 2
            page = .home
            if device.configured { changeWindow(true); resumeShortcuts() }
            refreshTray()
        }
    }
    func complete() {
        setup = 5
        device.configured = true
        page = .home
        changeWindow(true)
    }
    func logout() {
        guard !busy, speech == nil, alert("返回登录？", "快捷键会暂停，本机配置会保留。", "继续") else { return }
        reviewTask?.cancel()
        reviewTask = nil
        let localLogin = localMode
        let old = service
        if !old.token.isEmpty {Task { _ = try? await old.data("logout", Data("{}".utf8)) }}
        localMode = false
        device.rememberLocal = false
        models = Models()
        prefTask?.cancel()
        endTest()
        pause(remember: false)
        service = Service(address: "")
        versions = []
        pending = nil
        settings = Settings()
        draft = ""
        last = ""
        agent = ""
        message = ""
        setup = localLogin ? 1 : 0
        changeWindow(false)
        refreshTray()
    }
    func apply(_ v: Settings) {
        settings = v
        draft = v.Preferences
        if !v.styles.contains(device.style) { device.style = "正式" }
    }
    func refresh(silent: Bool = false) {
        guard !service.token.isEmpty, !busy, pending == nil, speech == nil, draft == settings.Preferences
        else { return }
        let s = service
        Task {
            do {
                let config: DeviceSync = try await s.read("device")
                let v: Settings = try await s.read("settings")
                guard s.token == service.token, !busy, draft == settings.Preferences, speech == nil else {
                    return
                }
                if v.Rev >= settings.Rev && (config.Models != models || v.Rev > settings.Rev) {
                    try config.Models.validate()
                    var profile = try Profile.load()
                    profile.replaceModels(config.Models)
                    profile.settings = v
                    try profile.save()
                    models = config.Models
                    apply(v)
                }
                if !silent { message = "已同步    版本 \(v.Rev)" }
            } catch { if !silent { message = error.localizedDescription } }
        }
    }
    func save(_ proposed: Settings, then: @escaping () -> Void = {}) {
        guard pending == nil else {
            message = "请先处理同步冲突。"
            return
        }
        perform { [self] in
            var v = proposed
            v.Device = "macOS"
            let local = draft
            let keepDraft = local != settings.Preferences && v.Preferences == settings.Preferences
            do {
                let next: Settings
                if localMode {
                    guard v.Rev == settings.Rev else {throw ServiceError.message("词典刚刚更新，请重新保存。")}
                    v.Rev += 1
                    v.Updated = Int64(Date().timeIntervalSince1970*1000)
                    if var terms = v.Terms {
                        for i in terms.indices where terms[i].Updated == 0 { terms[i].Updated = v.Updated }
                        v.Terms = LocalAgent.compact(terms)
                    }
                    var profile = try Profile.load()
                    profile.pendingTerms = profile.pendingTerms || v.Terms != settings.Terms
                    profile.settings = v
                    try profile.save()
                    next = v
                } else {
                    next = try await service.read("settings", JSONEncoder().encode(v))
                    var profile = try Profile.load()
                    profile.settings = next
                    try profile.save()
                }
                let recent = draft
                apply(next)
                if recent != local || keepDraft { draft = recent }
                message = localMode ? "已保存到本机" : "已同步    版本 \(next.Rev)"
                then()
            } catch ServiceError.conflict {
                let remote: Settings = try await service.read("settings")
                pending = remote
                message = "其他设备有更新，请确认后重新保存。"
            }
        }
    }
    func saveDraft() {
        prefTask?.cancel()
        prefTask = Task {
            try? await Task.sleep(nanoseconds: 900_000_000)
            while busy && !Task.isCancelled { try? await Task.sleep(nanoseconds: 150_000_000) }
            guard !Task.isCancelled, draft != settings.Preferences, ready, pending == nil
            else { return }
            var v = settings
            v.Preferences = draft
            save(v)
        }
    }
    func history() {
        perform { [self] in versions = (try await service.read("versions") as [Settings]?) ?? [] }
    }
    func review() {
        perform { [self] in
            struct Report: Decodable { var Agent: String }
            let r: Report = try await service.read("models")
            agent = r.Agent.replacingOccurrences(of: "\u{00b7}", with: "  ")
        }
    }
    func access() {
        Task {
            if !(await AVCaptureDevice.requestAccess(for: .audio)) {
                NSWorkspace.shared.open(
                    URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")!
                )
                message = "请允许麦克风访问。"
                return
            }
            let opts = ["AXTrustedCheckOptionPrompt": true] as CFDictionary
            guard AXIsProcessTrustedWithOptions(opts) else {
                message = "请在系统设置中开启辅助功能，然后重新检查。"
                return
            }
            message = ""
            if setup == 2 { setup = 3 }
            else { resumeShortcuts() }
        }
    }
    enum ShortcutSlot { case dictation, paste }

    func captureShortcut(_ slot: ShortcutSlot) {
        guard speech == nil else { message = "请先结束本次听写。"; return }
        endCapture()
        message = ""
        capturing = slot
        // Let the recorder receive the currently assigned shortcut, too.
        hotkeys.clear()
        var prefixDown = false
        shortcutMonitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .keyUp, .leftMouseDown, .rightMouseDown]) { [weak self] event in
            guard let self, let slot = self.capturing else { return event }
            if event.type == .keyUp {
                if event.keyCode == kVK_ANSI_Grave && prefixDown { prefixDown=false; return nil }
                return event
            }
            guard event.type == .keyDown else {
                self.endCapture()
                return event
            }
            if event.isARepeat { return nil }
            var binding = Binding(event: event)
            if binding.key == kVK_ANSI_Grave && binding.flags == 0 { prefixDown=true;return nil }
            if prefixDown && binding.key == kVK_ANSI_1 && binding.flags == 0 { binding = Binding() }
            if binding.key == 53 && binding.flags == 0 { self.endCapture(); return nil }
            self.chooseShortcut(binding, for: slot)
            return nil
        }
        resignObserver = NotificationCenter.default.addObserver(
            forName: NSWindow.didResignKeyNotification, object: NSApp.keyWindow, queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.endCapture() }
        }
    }
    func endCapture() {
        guard capturing != nil else { return }
        if let monitor = shortcutMonitor { NSEvent.removeMonitor(monitor) }
        if let observer = resignObserver { NotificationCenter.default.removeObserver(observer) }
        shortcutMonitor = nil
        resignObserver = nil
        capturing = nil
        restoreShortcuts()
    }
    private func restoreShortcuts() {
        guard active else { return }
        do { try hotkeys.register(device.shortcut, device.paste) }
        catch { active = false; message = error.localizedDescription; refreshTray() }
    }
    func chooseShortcut(_ binding: Binding, for slot: ShortcutSlot) {
        guard binding.valid else {
            message = "单键请选择 F1 到 F20，或按下修饰键和另一个键。"
            return
        }
        guard (slot == .dictation ? pasteKey : keys) != binding else {
            message = "录音和粘贴不能使用相同的快捷键。"
            return
        }
        message = ""
        endCapture()
        if slot == .dictation { keys = binding } else { pasteKey = binding }
        if device.configured && ready { enable() }
    }
    func applyShortcuts(activate: Bool = true) throws {
        endCapture()
        try Hotkeys.validate(keys, pasteKey)
        if activate {
            try hotkeys.register(keys, pasteKey)
        } else {
            hotkeys.clear()
        }
        device.shortcut = keys
        device.paste = pasteKey
        device.shortcutsPaused = false
        active = activate
        waitingForPermission = !activate
        refreshTray()
    }
    private var authorized: Bool {
        AVCaptureDevice.authorizationStatus(for: .audio) == .authorized && AXIsProcessTrusted()
    }
    func resumeShortcuts() {
        guard ready, !recordingKey, speech == nil, device.shortcutsPaused != true,
              device.configured || waitingForPermission, !active || !hotkeys.enabled else { return }
        guard authorized else {
            active = false
            waitingForPermission = true
            message = "快捷键未启用，请检查麦克风和辅助功能权限。"
            return
        }
        do {
            try hotkeys.register(device.shortcut, device.paste)
            active = true
            waitingForPermission = false
            message = ""
            if setup == 3 { setup = 4 }
        } catch {
            active = false
            waitingForPermission = false
            message = error.localizedDescription
        }
        refreshTray()
    }
    func checkShortcutStatus() {
        guard ready, !recordingKey else { return }
        if waitingForPermission && authorized { resumeShortcuts() }
        if active && !hotkeys.enabled {
            active = false
            if running { stop() }
            resumeShortcuts()
        }
    }
    func enable() {
        guard speech == nil, ready else { return }
        do {
            try applyShortcuts(activate: authorized)
            guard active else {
                message = "已保存快捷键，请允许使用麦克风和辅助功能。"
                access()
                return
            }
            message = "已启用 " + keys.label
            if setup == 3 { setup = 4 }
        } catch {
            active = hotkeys.enabled
            message = error.localizedDescription
            refreshTray()
        }
    }
    func pause(remember: Bool = true) {
        if remember { device.shortcutsPaused = true }
        waitingForPermission = false
        active = false
        endCapture()
        hotkeys.clear()
        refreshTray()
    }
    func test() {
        if testing {
            endTest()
            return
        }
        guard speech == nil else { return }
        guard AVCaptureDevice.authorizationStatus(for: .audio) == .authorized else {
            access()
            return
        }
        do {
            generation += 1
            let id = generation
            try mic.start(device.mic) { [weak self] _, peak in
                DispatchQueue.main.async {
                    if let self, self.testing && self.generation == id { self.level = peak }
                }
            }
            testing = true
            message = "检测仅在本机进行，不保存录音。"
            DispatchQueue.main.asyncAfter(deadline: .now() + 12) { [weak self] in
                if self?.generation == id { self?.endTest() }
            }
        } catch { message = error.localizedDescription }
    }
    func endTest() {
        if testing {
            mic.stop()
            generation += 1
            testing = false
            level = 0
        }
    }
}
