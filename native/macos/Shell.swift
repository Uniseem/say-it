import AppKit
import SwiftUI

struct DragHandle: NSViewRepresentable {
    final class Handle: NSView {
        override func mouseDown(with event: NSEvent) { window?.performDrag(with: event) }
    }
    func makeNSView(context: Context) -> Handle { Handle() }
    func updateNSView(_ view: Handle, context: Context) {}
}

struct CopyLayout {
    let textHeight: CGFloat
    let expandable: Bool
    var height: CGFloat { 16 + 24 + 12 + textHeight + 16 + 40 + 16 }

    init(_ text: String, expanded: Bool) {
        let style = NSMutableParagraphStyle()
        style.lineSpacing = 3
        let size = (text as NSString).boundingRect(
            with: NSSize(width: 510, height: CGFloat.greatestFiniteMagnitude),
            options: [.usesLineFragmentOrigin, .usesFontLeading],
            attributes: [.font: NSFont.systemFont(ofSize: 17), .paragraphStyle: style])
        let natural = max(26, ceil(size.height) + 4)
        expandable = natural > 115
        textHeight = min(natural, expanded ? 253 : 115)
    }
}

private struct CopyResult: View {
    @ObservedObject var m: Model
    let layout: CopyLayout

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                HStack(spacing: 8) {
                    Image(systemName: "line.3.horizontal").foregroundStyle(.secondary)
                    Text(m.stage).font(.system(size: 14, weight: .semibold))
                    Spacer()
                }.overlay { DragHandle() }
                if layout.expandable {
                    Button {
                        m.expanded.toggle()
                        m.panel(true)
                    } label: {
                        Image(systemName: m.expanded ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right")
                            .frame(width: 24, height: 24).contentShape(Rectangle())
                    }.help(m.expanded ? "收起" : "展开").accessibilityLabel(m.expanded ? "收起" : "展开")
                }
                Button { m.cancel() } label: {
                    Image(systemName: "xmark.circle.fill").font(.system(size: 18))
                        .symbolRenderingMode(.hierarchical).frame(width: 24, height: 24).contentShape(Rectangle())
                }.help("关闭").accessibilityLabel("关闭")
            }
            .buttonStyle(.plain).frame(height: 24)
            .padding(.bottom, 12)
            ScrollView {
                Text(verbatim: m.result)
                    .font(.system(size: 17)).lineSpacing(3)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(height: layout.textHeight)
            .padding(.bottom, 16)
            Button(action: m.copyResult) {
                Label(m.copied ? "已复制" : "复制全文", systemImage: m.copied ? "checkmark" : "doc.on.doc")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(.white)
                    .frame(maxWidth: .infinity, minHeight: 28)
            }
            .buttonStyle(.borderedProminent).controlSize(.large)
            .tint(Color(red: 0.10, green: 0.34, blue: 0.84))
            .frame(height: 40)
            .environment(\.controlActiveState, .active)
        }
        .padding(.horizontal, 18).padding(.vertical, 16)
    }
}

struct Overlay: View {
    @ObservedObject var m: Model
    var body: some View {
        if m.pasteNotice {
            Label(m.stage, systemImage:"doc.on.clipboard")
                .font(.system(size:15, weight:.medium))
                .frame(maxWidth:.infinity,maxHeight:.infinity)
        } else if m.canCopy {
            CopyResult(m: m, layout: CopyLayout(m.result, expanded: m.expanded))
        } else {
            recording
        }
    }
    private var recording: some View {
        VStack(alignment: .leading, spacing: 9) {
            HStack(spacing: 10) {
                HStack {
                    Image(systemName: "line.3.horizontal")
                    Text(m.stage).fontWeight(.semibold).lineLimit(2)
                    Spacer()
                    Text(m.elapsed).monospacedDigit().foregroundStyle(.secondary)
                }.overlay { DragHandle() }
                if m.canRetry {
                    Button("重试") {
                        m.canRetry = false
                        m.stage = "正在重试"
                        m.speech?.retryNow()
                    }
                }
                if m.running { Button("结束") { m.stop() }.buttonStyle(.borderedProminent) }
                Button(m.running ? "取消" : "关闭") { m.cancel() }
            }
            if !m.selection.isEmpty {
                Text("选区    " + String(m.selection.prefix(70))).font(.caption).lineLimit(1).foregroundStyle(
                    .secondary)
            }
            ScrollViewReader { proxy in
                ScrollView {
                    Text(styledText(m.previous, m.display, expanded: m.expanded)).font(.system(size: 17))
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentTransition(.interpolate).animation(
                            .easeOut(duration: 0.175), value: m.display
                        )
                        .id("body")
                }.onChange(of: m.display) { _ in if !m.expanded { proxy.scrollTo("body", anchor: .bottom) } }
            }
            HStack {
                if m.canLocal {
                    Button("使用本地结果") { m.useLocal() }
                    Text("停止云端处理并插入").font(.caption).foregroundStyle(.secondary)
                } else if m.result.isEmpty {
                    Picker("风格", selection: $m.device.style) {
                        ForEach(m.settings.styles, id: \.self) { Text($0).tag($0) }
                    }.labelsHidden().frame(width: 124)
                    Picker("格式", selection: $m.device.format) {
                        Text("纯文本").tag("纯文本")
                        Text("Markdown").tag("Markdown")
                    }.labelsHidden().frame(width: 112)
                    if m.running {
                        ProgressView(value: m.level).frame(width: 100)
                    } else if !m.canRetry {
                        ProgressView().controlSize(.small)
                    }
                } else {
                    Text("本次听写已完成").font(.caption)
                }
                Spacer()
                Button(m.expanded ? "收起" : "展开") {
                    m.expanded.toggle()
                    m.panel(true)
                }
            }
        }.padding(.horizontal, 18).padding(.vertical, 14)
    }
}

@MainActor final class Desktop: NSObject, NSApplicationDelegate, NSWindowDelegate {
    let model = Model()
    private var main: NSWindow!
    private var panel: NSPanel!
    private var hasPlacement = false
    private var icon: NSStatusItem!
    private func offerInstallation() -> Bool {
        let source = Bundle.main.bundleURL
        guard source.path.hasPrefix("/Volumes/"),
              (try? source.resourceValues(forKeys: [.volumeIsReadOnlyKey]))?.volumeIsReadOnly == true
        else { return false }
        let destination = URL(fileURLWithPath: "/Applications/Say It.app")
        let exists = FileManager.default.fileExists(atPath: destination.path)
        let alert = NSAlert()
        alert.messageText = exists ? "更新「应用程序」中的 Say It" : "将 Say It 安装到「应用程序」？"
        alert.informativeText = exists
            ? "请退出旧版，把磁盘映像中的 Say It 拖到「应用程序」并选择替换。"
            : "安装后可在「应用程序」中打开 Say It，推出磁盘映像后也能使用。"
        alert.addButton(withTitle: exists ? "在访达中显示" : "安装并打开")
        alert.addButton(withTitle: "仅本次运行")
        alert.addButton(withTitle: "退出")
        NSApp.activate(ignoringOtherApps: true)
        switch alert.runModal() {
        case .alertSecondButtonReturn: return false
        case .alertFirstButtonReturn:
            if !exists {
                do {
                    try FileManager.default.copyItem(at: source, to: destination)
                    let options = NSWorkspace.OpenConfiguration()
                    options.createsNewApplicationInstance = true
                    NSWorkspace.shared.openApplication(at: destination, configuration: options) { _, error in
                        DispatchQueue.main.async {
                            if error != nil { NSWorkspace.shared.activateFileViewerSelecting([destination]) }
                            NSApp.terminate(nil)
                        }
                    }
                    return true
                } catch {
                    NSAlert(error: error).runModal()
                }
            }
            NSWorkspace.shared.activateFileViewerSelecting([source])
        default: break
        }
        NSApp.terminate(nil)
        return true
    }
    func applicationDidFinishLaunching(_ note: Notification) {
        if offerInstallation() { return }
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 560, height: 520),
            styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered, defer: false)
        main = window
        window.isReleasedWhenClosed = false
        window.title = "Say It"
        window.delegate = self
        window.toolbarStyle = .unified
        window.contentViewController = NSHostingController(rootView: RootView(m: model))
        let floating = NSPanel(
            contentRect: NSRect(x: 0, y: 0, width: 560, height: 148),
            styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        panel = floating
        floating.backgroundColor = .clear
        floating.isOpaque = false
        floating.hasShadow = true
        floating.level = .floating
        floating.hidesOnDeactivate = false
        floating.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        floating.becomesKeyOnlyIfNeeded = true
        floating.isMovableByWindowBackground = true
        let host = NSHostingView(rootView: Overlay(m: model))
        host.sizingOptions = []
        if #available(macOS 26.0, *) {
            let glass = NSGlassEffectView(frame: floating.contentView!.bounds)
            glass.cornerRadius = 22
            glass.contentView = host
            floating.contentView = glass
        } else {
            let effect = NSVisualEffectView(frame: floating.contentView!.bounds)
            effect.material = .popover
            effect.state = .active
            effect.blendingMode = .behindWindow
            effect.wantsLayer = true
            effect.layer?.cornerRadius = 18
            effect.layer?.masksToBounds = true
            effect.addSubview(host)
            host.frame = effect.bounds
            host.autoresizingMask = [.width, .height]
            floating.contentView = effect
        }
        icon = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        if let mark = Bundle.main.url(forResource:"SayIt-small", withExtension:"svg").flatMap({ NSImage(contentsOf:$0) }) {
            mark.size = NSSize(width:18, height:18)
            mark.accessibilityDescription = "Say It"
            icon.button?.image = mark
        }
        model.changeWindow = { [weak self] full in self?.size(full) }
        model.panel = { [weak self] show in self?.showPanel(show) }
        model.refreshTray = { [weak self] in self?.menu() }
        model.beginUpdates()
        installMenus()
        size(false)
        model.restoreLocal()
        menu()
        open()
    }
    private func installMenus() {
        let bar = NSMenu()
        let app = NSMenu()
        let edit = NSMenu()
        let window = NSMenu()
        for (title, m) in [("Say It", app), ("编辑", edit), ("窗口", window)] {
            let item = NSMenuItem()
            m.title = title
            bar.addItem(item)
            item.submenu = m
        }
        app.addItem(
            withTitle: "关于 Say It", action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)),
            keyEquivalent: "")
        app.addItem(.separator())
        app.addItem(withTitle: "隐藏 Say It", action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        app.addItem(
            withTitle: "退出 Say It", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        for (name, key, action) in [
            ("撤销", "z", "undo:"), ("重做", "Z", "redo:"), ("剪切", "x", "cut:"), ("复制", "c", "copy:"),
            ("粘贴", "v", "paste:"), ("全选", "a", "selectAll:"),
        ] {
            edit.addItem(withTitle: name, action: NSSelectorFromString(action), keyEquivalent: key)
        }
        window.addItem(
            withTitle: "最小化", action: #selector(NSWindow.performMiniaturize(_:)), keyEquivalent: "m")
        window.addItem(withTitle: "关闭", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        NSApp.windowsMenu = window
        NSApp.mainMenu = bar
    }
    func menu() {
        let menu = NSMenu()
        func add(_ title: String, _ action: Selector) {
            let item = menu.addItem(withTitle: title, action: action, keyEquivalent: "")
            item.target = self
        }
        add("打开 Say It", #selector(open))
        if model.ready {
            add(model.active ? "暂停快捷键" : "启用快捷键", #selector(toggle))
            if model.active && !model.last.isEmpty { add("粘贴上次听写", #selector(pasteLast)) }
            add("录音与快捷键", #selector(settings))
        }
        menu.addItem(.separator())
        add("退出 Say It", #selector(quit))
        icon.menu = menu
    }
    @objc func open() {
        NSApp.activate(ignoringOtherApps: true)
        main.makeKeyAndOrderFront(nil)
    }
    @objc func toggle() {
        if model.active {
            model.pause()
        } else {
            model.enable()
            if !model.active { open() }
        }
    }
    @objc func settings() {
        model.page = .input
        open()
    }
    @objc func pasteLast() {
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { self.model.pasteLast() }
    }
    @objc func quit() { NSApp.terminate(nil) }
    func size(_ full: Bool) {
        main.contentMinSize = full ? NSSize(width: 730, height: 525) : NSSize(width: 480, height: 460)
        main.setContentSize(full ? NSSize(width: 810, height: 656) : NSSize(width: 560, height: 520))
        main.center()
    }
    func showPanel(_ show: Bool) {
        guard show else {
            panel.orderOut(nil)
            return
        }
        let screen = NSScreen.screens.first { $0.frame.contains(NSEvent.mouseLocation) } ?? NSScreen.main!
        let work = screen.visibleFrame
        let height: CGFloat = model.pasteNotice ? 54 : model.canCopy
            ? CopyLayout(model.result, expanded: model.expanded).height
            : model.expanded
            ? 322
            : 130 + (model.selection.isEmpty ? 0 : 25)
                + (model.display.count > 27 || model.display.contains("\n")
                    || model.display.count + model.previous.count > 32 ? 28 : 0)
        var frame = panel.frame
        let width: CGFloat = model.pasteNotice ? 320 : 560
        let center = frame.midX
        frame.size = NSSize(width: width, height: height)
        frame.origin.x = center - width/2
        if !hasPlacement || !work.intersects(frame) {
            frame.origin = NSPoint(x: work.midX - width/2, y: work.minY + 74)
        }
        frame.origin.x = min(max(frame.minX, work.minX), work.maxX - frame.width)
        frame.origin.y = min(max(frame.minY, work.minY), work.maxY - height)
        hasPlacement = true
        if frame != panel.frame { panel.setFrame(frame, display: true) }
        if !panel.isVisible { panel.orderFrontRegardless() }
    }
    func windowWillClose(_ n: Notification) { model.endTest() }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        guard main != nil else { return false }
        open()
        return true
    }
    func applicationDidBecomeActive(_ n: Notification) {
        model.checkShortcutStatus()
    }
    func applicationWillTerminate(_ n: Notification) {
        model.endTest()
        model.cancel()
        model.pause(remember: false)
    }
}
