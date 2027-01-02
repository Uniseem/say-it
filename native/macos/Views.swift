import AppKit
import SwiftUI

struct ShortcutButton: View {
    @ObservedObject var model: Model
    let slot: Model.ShortcutSlot

    var body: some View {
        let current = slot == .dictation ? model.keys : model.pasteKey
        let recording = model.capturing == slot
        HStack(spacing: 6) {
            Button {
                model.captureShortcut(slot)
            } label: {
                Label(recording ? "请按下快捷键…" : current?.label ?? "选择快捷键", systemImage: "keyboard")
                    .frame(minWidth: 134)
            }
            .buttonStyle(.bordered)
            .tint(recording ? .accentColor : nil)
            Menu {
                Section("单键") {
                    ForEach(Binding.functionKeys, id: \.self) { code in
                        let key = Binding(key: code, flags: 0)
                        Button(key.label) { model.chooseShortcut(key, for: slot) }
                    }
                }
                Section("组合键") {
                    ForEach(Binding.presets, id: \.flags) { key in
                        Button(key.label) { model.chooseShortcut(key, for: slot) }
                    }
                }
            } label: {
                Image(systemName: "chevron.down")
            }
            .menuIndicator(.hidden).fixedSize().help("从列表选择快捷键")
            .accessibilityLabel("从列表选择快捷键")
        }.onDisappear { if model.capturing == slot { model.endCapture() } }
    }
}

struct Waveform: View {
    let level: Double
    var body: some View {
        HStack(spacing: 3) {
            ForEach(0..<43, id: \.self) { i in
                let scale =
                    (0.17 + abs(sin(Double(i) * 2.17) * cos(Double(i) * 0.41)))
                    * min(1, Double(min(i + 1, 43 - i)) / 9)
                Capsule().fill(Color.accentColor).frame(
                    width: 3, height: max(4, scale * (level < 0 ? 48 : 6 + 46 * level)))
            }
        }.frame(height: 60).animation(.easeOut(duration: 0.13), value: level).accessibilityLabel("输入电平")
    }
}

struct RootView: View {
    @ObservedObject var m: Model
    @StateObject private var updates = DesktopUpdates()
    @ViewBuilder private var updateButton: some View {
        if let version=updates.release?.tag_name {
            Button { updates.action(m) } label: {
                if updates.installing {Text("正在安装…")}
                else if let n=updates.progress {Text("下载 \(n)%    取消")}
                else {Label(updates.failed ? "重试更新" : "更新到 \(version)",systemImage:"arrow.down.circle")}
            }.disabled(updates.installing || m.speech != nil && updates.progress==nil)
            .help("从 GitHub 下载经过校验的安装包并重启")
        }
    }
    @State private var localEditor = false
    @State private var config = Models()
    @State private var configError = ""
    @State private var advanced = false
    @State private var originalModels = Models()
    private func editLocal() {
        do {
            config = try Profile.load().models
            originalModels = config
            advanced = false
            configError = ""
            localEditor = true
        } catch {m.message = error.localizedDescription}
    }
    private var localForm: some View {
        VStack(alignment:.leading,spacing:14) {
            Text("本地模式").font(.title2.bold())
            Text("密钥保存在钥匙串中。音频直发百炼，文字发给 DeepSeek。内置 Codex 每 10 次修改复核一次。").foregroundStyle(.secondary)
            Form {
                Section("模型密钥") {
                    SecureField("百炼 API Key（必填）", text: $config.ASRKey)
                    SecureField("DeepSeek API Key", text: $config.LLMKey)
                }
                DisclosureGroup("高级设置", isExpanded: $advanced) {
                    Picker("百炼地域", selection: $config.Region) {
                        Text("北京").tag("cn-beijing")
                        Text("新加坡").tag("ap-southeast-1")
                    }
                    TextField("工作空间 ID（可选）", text: $config.Workspace)
                    TextField("实时识别模型", text: $config.StreamModel)
                    TextField("实时端点", text: $config.StreamURL, prompt: Text("留空使用百炼默认地址"))
                    TextField("文件识别模型", text: $config.FileModel)
                    TextField("文件端点", text: $config.FileURL, prompt: Text("留空使用百炼默认地址"))
                    TextField("DeepSeek 模型", text: $config.Model)
                    TextField("DeepSeek API 地址", text: $config.Base)
                    Text("使用百炼协议的完整识别端点和 DeepSeek 兼容的基础地址。仅填写可信地址。").font(.caption)
                }
            }.formStyle(.grouped).frame(height: advanced ? 405 : 174)
            if !configError.isEmpty {Text(configError).foregroundStyle(.red)}
            HStack {
                Spacer()
                Button("取消") {localEditor=false}
                Button("保存并使用") {
                    do {
                        for field in [\Models.ASRKey, \Models.LLMKey, \Models.StreamURL, \Models.FileURL,
                                      \Models.StreamModel, \Models.FileModel, \Models.Base, \Models.Model, \Models.Workspace] {
                            config[keyPath: field] = config[keyPath: field].trimmingCharacters(in: .whitespacesAndNewlines)
                        }
                        if (config.streamEndpoint != originalModels.streamEndpoint || config.fileEndpoint != originalModels.fileEndpoint)
                            && !originalModels.ASRKey.isEmpty && config.ASRKey == originalModels.ASRKey {
                            config.ASRKey = ""
                            originalModels.ASRKey = ""
                            throw ServiceError.message("识别端点已变更，请重新填写百炼密钥。")
                        }
                        if config.chatEndpoint != originalModels.chatEndpoint && !originalModels.LLMKey.isEmpty && config.LLMKey == originalModels.LLMKey {
                            config.LLMKey = ""
                            originalModels.LLMKey = ""
                            throw ServiceError.message("文字模型端点已变更，请重新填写 DeepSeek 密钥。")
                        }
                        try m.useLocal(config)
                        localEditor = false
                    } catch { configError = error.localizedDescription }
                }.buttonStyle(.borderedProminent)
            }
        }.padding(22).frame(width:480)
    }
    @State private var practice = ""
    @State private var showPrivacy = false
    @State private var searching = ""
    @State private var disabled = false
    @State private var word = ""
    @State private var original: Term?
    @State private var editingWord = false
    @State private var styleKey: String?
    @State private var name = ""
    @State private var instruction = ""
    @State private var editingStyle = false
    @State private var devices = [String]()
    @State private var conflict = false

    var body: some View {
        Group {
            if m.compact {
                intro.padding(36).frame(maxWidth: 550)
                    .overlay(alignment:.topTrailing) {updateButton.padding(.top,8).padding(.trailing,16)}
            } else {
                NavigationSplitView {
                    List(selection: $m.page) {
                        Section { ForEach(Array(Page.allCases.prefix(5))) { row($0) } }
                        Section { ForEach(Array(Page.allCases.suffix(2))) { row($0) } }
                    }
                    .safeAreaInset(edge: .top, alignment: .leading) {
                        Text("Say It").font(.title.bold()).padding(.horizontal, 20).padding(.top, 12)
                    }
                    .safeAreaInset(edge: .bottom, alignment: .leading) {
                        Label(m.localMode ? "本地模式" : "服务已连接    版本 \(m.settings.Rev)", systemImage: m.localMode ? "desktopcomputer" : "checkmark.icloud").font(.caption)
                            .foregroundStyle(.secondary).padding(16)
                    }
                    .navigationSplitViewColumnWidth(min: 180, ideal: 202, max: 260)
                } detail: {
                    NavigationStack {
                        detail.navigationTitle(m.page?.rawValue ?? "Say It")
                            .toolbar {
                                ToolbarItem { updateButton }
                                ToolbarItem {
                                    Menu {
                                        Button("添加词条") { editWord(nil) }
                                        Button("新建风格") { editStyle(nil) }
                                        Divider()
                                        Button("管理后台") { m.openConsole() }
                                        Button("数据与权限") { showPrivacy = true }
                                        Button("使用指南") { m.page = .help }
                                    } label: {
                                        Image(systemName: "ellipsis.circle")
                                    }
                                }
                            }
                    }.id(m.page)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task {await updates.monitor()}
        .safeAreaInset(edge: .bottom) {
            if !m.message.isEmpty {
                HStack {
                    Image(systemName: "info.circle")
                    Text(m.message)
                    Spacer()
                    Button {
                        m.message = ""
                    } label: {
                        Image(systemName: "xmark")
                    }.buttonStyle(.plain)
                }
                .font(.callout).padding(10).background(.regularMaterial)
            }
        }
        .sheet(isPresented:$localEditor,onDismiss:{config=Models();originalModels=Models()}) {localForm}
        .sheet(isPresented: $showPrivacy) { privacy }
        .sheet(isPresented: $editingWord) { wordEditor }
        .sheet(isPresented: $editingStyle) { styleEditor }
        .onChange(of: m.pending) { remote in
            if remote != nil {
                editingWord = false
                editingStyle = false
            }
            DispatchQueue.main.async { conflict = m.pending != nil }
        }
        .sheet(isPresented: $conflict) { conflictView.interactiveDismissDisabled() }
        .onChange(of: m.page) { _ in
            m.endTest()
            m.message = ""
        }
        .onChange(of: m.setup) { v in
            if v == 1 {
                practice = ""
                searching = ""
                word = ""
                instruction = ""
            }
        }
        .onChange(of: m.device.style) { _ in changeOptions() }
        .onChange(of: m.device.format) { _ in changeOptions() }
        .onAppear { devices = Microphone.devices().keys.sorted() }
    }
    private func row(_ p: Page) -> some View {
        Label(p.rawValue, systemImage: p.icon).tag(p).padding(.vertical, 4)
    }
    private func changeOptions() { m.speech?.change(m.settings.key(m.device.style), m.device.format) }
    @ViewBuilder var intro: some View {
        VStack(alignment: .leading, spacing: 20) {
            if m.setup == 0 {
                VStack(spacing: 24) {
                    Image(nsImage: NSApp.applicationIconImage).resizable().frame(width: 86, height: 86)
                    Text("Say It").font(.largeTitle.bold())
                    Text("说出来，写下来。").font(.largeTitle.bold())
                    Text("在输入框里说话，松开快捷键即可输入。\n选中一段文字，再说出你想怎么改。").multilineTextAlignment(.center)
                        .foregroundStyle(.secondary)
                    HStack(spacing: 14) {
                        Button { editLocal() } label: {
                            VStack(spacing:6) {
                                Label("本地模式",systemImage:"desktopcomputer").font(.headline)
                                Text("填写两个密钥，本机学习词典").font(.caption)
                            }.frame(maxWidth:.infinity).padding(.vertical,10)
                        }
                        Button { m.setup = 1 } label: {
                            VStack(spacing:6) {
                                Label("在线服务",systemImage:"icloud").font(.headline)
                                Text("连接自托管服务，跨设备同步").font(.caption)
                            }.frame(maxWidth:.infinity).padding(.vertical,10)
                        }
                    }.buttonStyle(.bordered).controlSize(.large)
                    Button("了解数据与权限") { showPrivacy = true }.buttonStyle(.link)
                }.frame(maxWidth: .infinity)
            } else if m.setup == 1 {
                Text("连接你的服务").font(.title.bold())
                Text("登录会合并词典并同步密钥。云端已有的密钥优先，空缺时上传本机密钥。").foregroundStyle(.secondary)
                VStack(alignment: .leading, spacing: 8) {
                    Text("服务地址")
                    TextField("https://example.com", text: $m.address)
                    Text("支持域名、IP 和自定义端口。HTTP 会明文传输密码、模型密钥和文字。").font(.caption).foregroundStyle(.secondary)
                }
                VStack(alignment: .leading, spacing: 8) {
                    Text("登录密码")
                    SecureField("输入密码", text: $m.password).onSubmit { m.login() }
                }
                HStack {
                    Button("打开管理后台") { m.openConsole() }.buttonStyle(.link)
                    Button("本地模式") {editLocal()}.disabled(m.busy)
                    Spacer()
                    if m.busy { ProgressView().controlSize(.small) }
                    Button("连接") { m.login() }.disabled(m.busy).buttonStyle(.borderedProminent)
                }
            } else {
                ProgressView(value: Double(m.setup - 1), total: 3)
                Text("首次设置    \(m.setup-1) / 3").font(.caption).foregroundStyle(.secondary)
                switch m.setup {
                case 2:
                    Text("允许 Say It 使用系统功能").font(.title.bold())
                    Label("麦克风用于听写和本机声音检测。", systemImage: "mic")
                    Label("辅助功能用于检查输入目标、读取选区和粘贴结果。", systemImage: "accessibility")
                    Text("语音修改会把所选文字和转录发送到文字模型。密码框内禁止录音。").foregroundStyle(.secondary)
                    HStack {
                        Button("断开连接") { m.logout() }
                        Spacer()
                        Button("检查权限并继续") { m.access() }.buttonStyle(.borderedProminent)
                    }
                case 3:
                    Text("设置录音快捷键").font(.title.bold())
                    keyForm
                    micPicker
                    HStack {
                        Button(m.testing ? "停止检测" : "检查声音") { m.test() }
                        ProgressView(value: m.level)
                        Button("启用并继续") {
                            m.endTest()
                            m.enable()
                        }.buttonStyle(.borderedProminent)
                    }
                default:
                    Text("试一次语音输入").font(.title.bold())
                    practiceBox
                    HStack {
                        Button("更改按键") { m.setup = 3 }
                        Spacer()
                        Button("完成设置") { m.complete() }.buttonStyle(.borderedProminent)
                    }
                }
            }
        }.controlSize(.large).textFieldStyle(.roundedBorder)
    }
    var keyForm: some View {
        Group {
            Picker("触发方式", selection: $m.device.hold) {
                Text("按住说话").tag(true)
                Text("按键切换").tag(false)
            }.pickerStyle(.segmented)
            LabeledContent("录音快捷键") { ShortcutButton(model: m, slot: .dictation) }
            Text("默认先按住左上角波浪键，再按主键区的 1，无需 Shift。按住模式松开 1 结束，切换模式再按一次组合结束。").font(.caption).foregroundStyle(.secondary)
        }
    }
    var micPicker: some View {
        Picker("输入设备", selection: $m.device.mic) {
            Text("系统默认").tag("系统默认")
            ForEach(devices, id: \.self) { Text($0).tag($0) }
        }.onChange(of: m.device.mic) { _ in m.endTest() }
    }
    var practiceBox: some View {
        Group {
            Text("点击练习框，用 \(m.device.shortcut.label) 说「明天下午三点开会」。选中文字后再试一次，直接说出修改要求。")
            TextEditor(text: $practice).font(.body).frame(minHeight: 118).padding(6)
                .background(.background, in: RoundedRectangle(cornerRadius: 8))
                .overlay(RoundedRectangle(cornerRadius: 8).stroke(.quaternary))
            Text("练习使用当前模型。按 Esc 可取消。").font(.caption).foregroundStyle(.secondary)
        }
    }
    @ViewBuilder var detail: some View {
        switch m.page ?? .home {
        case .home:
            Form {
                Section {
                    VStack(spacing: 18) {
                        Text(m.active ? (m.device.hold ? "按住快捷键，开始说话" : "按一下快捷键，开始说话") : "快捷键已暂停").font(
                            .title2.bold())
                        Text("选中文字后说话，即可直接修改。").foregroundStyle(.secondary)
                        Waveform(level: m.running ? m.level : -1)
                        Button(m.device.shortcut.label) { m.page = .input }
                    }.frame(maxWidth: .infinity).padding(.vertical, 22)
                }
                Section {
                    NavigationLink {
                        micView
                    } label: {
                        LabeledContent("输入设备", value: m.device.mic).padding(.vertical, 6)
                    }
                    NavigationLink {
                        styles
                    } label: {
                        LabeledContent("写作风格", value: m.device.style).padding(.vertical, 6)
                    }
                    Picker("输出格式", selection: $m.device.format) {
                        Text("纯文本").tag("纯文本")
                        Text("Markdown").tag("Markdown")
                    }
                }
                HStack {
                    Button("练习听写") { m.page = .trial }
                    Spacer()
                    Button(m.active ? "暂停快捷键" : "启用快捷键") { if m.active { m.pause() } else { m.enable() } }
                        .buttonStyle(.borderedProminent)
                }
            }.formStyle(.grouped)
        case .input:
            Form {
                Section("录音快捷键") {
                    keyForm
                    Toggle(
                        "粘贴上次听写",
                        isOn: SwiftUI.Binding(
                            get: { m.pasteKey != nil },
                            set: { m.pasteKey = $0 ? Binding(key: m.keys.key == 101 ? 109 : 101, flags: 0) : nil }))
                    if m.pasteKey != nil {
                        LabeledContent("粘贴快捷键") { ShortcutButton(model: m, slot: .paste) }
                    }
                    HStack {
                        Label(m.recordingKey ? "正在录入" : m.active ? "已启用 " + m.device.shortcut.label : "未启用",
                              systemImage: m.active && !m.recordingKey ? "checkmark.circle.fill" : "keyboard")
                            .foregroundStyle(m.active && !m.recordingKey ? Color.green : Color.secondary)
                        Spacer()
                        Button("恢复默认") {
                            m.keys = Binding()
                            if m.pasteKey == m.keys { m.pasteKey = nil }
                            m.device.hold = true
                            m.enable()
                        }
                        Button("保存并启用快捷键") { m.enable() }.buttonStyle(.borderedProminent)
                    }
                }
                Section {
                    NavigationLink("输入设备") { micView }
                    Toggle("开始录音提示音", isOn: $m.device.startSound)
                    Toggle("结束录音提示音", isOn: $m.device.endSound)
                    Button("检查系统权限") { m.access() }
                }
            }.formStyle(.grouped)
        case .writing: writing
        case .dictionary: dictionary
        case .server:
            Form {
                Section {
                    if m.localMode {
                        LabeledContent("本地模式", value:m.models.Model)
                        Button("编辑模型配置") {editLocal()}
                    } else {
                    LabeledContent("服务地址", value: m.address)
                    LabeledContent("设置版本", value: "\(m.settings.Rev)")
                    Button("打开管理后台") { m.openConsole() }
                    Button("同步设置") { m.refresh() }
                    }
                }
                Section {
                    if !m.localMode { NavigationLink("版本记录") { history } }
                    Button("数据与权限") { showPrivacy = true }
                    Button(m.localMode ? "连接自托管服务" : "断开连接", role: .destructive) { m.logout() }
                }
            }.formStyle(.grouped)
        case .trial:
            VStack(alignment: .leading, spacing: 18) {
                practiceBox
                Button("清空练习框") { practice = "" }
            }.padding(30)
        case .help:
            Form {
                Section("版本更新") {
                    Link("查看 GitHub 正式版", destination:DesktopRelease.page)
                    Text("启动后自动检查，每天一次。发现新版时，窗口右上角会显示更新按钮。")
                }
                Section("开始使用") {
                    Button("练习听写和选区修改") { m.page = .trial }
                    NavigationLink("检查麦克风") { micView }
                    Button("检查快捷键") { m.page = .input }
                }
                Section("无法直接插入") {
                    Text("点击悬浮窗中的复制，在目标应用中按 ⌘V 粘贴。密码及敏感输入框内禁止录音。")
                    Text("微信可能不提供光标位置。同一微信主窗口内会尝试粘贴一次。无法确认插入时，成稿保留在剪贴板中，请核对后按需粘贴。")
                }
                Section("网络中断") { Text("继续说话，录音结束后会自动重传。普通听写可手动选择本地结果，语音修改不会用指令覆盖选区。") }
            }.formStyle(.grouped)
        }
    }

    var micView: some View {
        Form {
            micPicker
            Waveform(level: m.level).frame(maxWidth: .infinity)
            HStack {
                Button(m.testing ? "停止检测" : "检查声音") { m.test() }
                Spacer()
                Button("刷新设备") {
                    m.endTest()
                    devices = Microphone.devices().keys.sorted()
                }
            }
            Text("只在本机检测，12 秒后自动停止。").foregroundStyle(.secondary)
        }.formStyle(.grouped).navigationTitle("输入设备").onDisappear { m.endTest() }
    }

    var privacy: some View {
        VStack(alignment: .leading, spacing: 18) {
            Text("数据与权限").font(.title2.bold())
            Text("TinyASR 在本机生成预览。录音只在当前操作期间暂存。")
            Text("本机直连百炼发送录音，文字模型整理转录或根据指令修改选区。外部模型服务有自己的数据政策。")
            Text("连接自托管服务后，文字记录保留 \(m.settings.Retention) 天，包括原始转录、成稿和选区。")
            Text("每完成 10 次选区修改，服务端复核一次明确的拼写纠正。")
            HStack {
                Spacer()
                Button("完成") { showPrivacy = false }.keyboardShortcut(.defaultAction)
            }
        }.padding(26).frame(width: 450)
    }

    var writing: some View {
        Form {
            Section {
                Picker(
                    "主语言",
                    selection: SwiftUI.Binding(
                        get: { m.language },
                        set: { lang in
                            var next = m.settings
                            next.Language = lang
                            m.save(next)
                        })
                ) {
                    Text("简体中文（中英混排）").tag("zh-Hans")
                    Text("繁體中文").tag("zh-Hant")
                    Text("English").tag("en")
                    Text("Русский").tag("ru")
                    Text("Українська").tag("uk")
                }
                Picker("写作风格", selection: $m.device.style) {
                    ForEach(m.settings.styles, id: \.self) { Text($0).tag($0) }
                }
                Picker("输出格式", selection: $m.device.format) {
                    Text("纯文本").tag("纯文本")
                    Text("Markdown").tag("Markdown")
                }
                NavigationLink("管理写作风格") { styles }
            }
            Section("全局偏好") {
                TextEditor(
                    text: SwiftUI.Binding(
                        get: { m.draft },
                        set: {
                            m.draft = $0
                            m.saveDraft()
                        })
                ).frame(height: 120)
                Text(m.localMode ? "所有风格均适用，自动保存到本机。" : "所有风格均适用，结束输入后自动同步。").foregroundStyle(.secondary)
                if !m.localMode { NavigationLink("版本记录") { history } }
            }
        }.formStyle(.grouped)
    }
    private func editStyle(_ key: String?) {
        styleKey = key
        let v = m.settings.Styles?[key ?? ""]
        name = v?.Name ?? ""
        instruction = v?.Instruction ?? ""
        editingStyle = true
    }
    var styles: some View {
        Form {
            Section("预设") {
                ForEach(Settings.presets, id: \.self) { s in
                    HStack {
                        VStack(alignment: .leading) {
                            Text(s)
                            Text(
                                [
                                    "自然": "保持语气和句式，去掉无意义的口头词。", "正式": "表达更正式，保留原意。", "简洁": "删除重复内容。",
                                    "文言文": "以简明文言表达原意，保留人名、数字和术语。",
                                ][s] ?? ""
                            ).foregroundStyle(.secondary)
                        }
                        Spacer()
                        Button(m.device.style == s ? "使用中" : "使用") { m.device.style = s }
                    }
                }
            }
            Section("自定义") {
                ForEach((m.settings.Styles ?? [:]).keys.sorted(), id: \.self) { k in
                    if let v = m.settings.Styles?[k] {
                        HStack {
                            Text(Settings.customLabel(v.Name))
                            Spacer()
                            Button("编辑") { editStyle(k) }
                            Button("使用") { m.device.style = Settings.customLabel(v.Name) }
                        }
                    }
                }
                Button("新建风格") { editStyle(nil) }
            }
        }.formStyle(.grouped).navigationTitle("写作风格")
    }
    var styleEditor: some View {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let duplicate = m.settings.styles.contains(n) && n != m.settings.Styles?[styleKey ?? ""]?.Name
        return VStack(alignment: .leading, spacing: 14) {
            Text(styleKey == nil ? "新建风格" : "编辑风格").font(.title2.bold())
            TextField("风格名称", text: $name).textFieldStyle(.roundedBorder)
            if duplicate { Text("名称已存在，请换一个名字。").foregroundStyle(.red) }
            Text("整理要求")
            TextEditor(text: $instruction).frame(height: 124)
            HStack {
                if let k = styleKey {
                    Button("删除风格", role: .destructive) {
                        if m.alert("删除风格？", "其他设备也会移除此风格。", "删除") {
                            var next = m.settings
                            next.Styles?[k] = nil
                            m.save(next) { editingStyle = false }
                        }
                    }
                }
                Spacer()
                Button("取消") { editingStyle = false }
                Button(m.localMode ? "保存到本机" : "保存并同步") {
                    var next = m.settings
                    var styles = next.Styles ?? [:]
                    styles[styleKey ?? UUID().uuidString] = Style(Name: n, Instruction: instruction)
                    next.Styles = styles
                    m.save(next) {
                        m.device.style = Settings.customLabel(n)
                        editingStyle = false
                    }
                }.buttonStyle(.borderedProminent).disabled(
                    m.busy || duplicate || n.isEmpty
                        || instruction.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            if !m.message.isEmpty { Text(m.message).font(.caption) }
        }.padding(24).frame(width: 480)
    }
    var history: some View {
        Form {
            if m.versions.isEmpty { Text(m.busy ? "正在读取版本…" : "尚无版本记录。") }
            ForEach(m.versions, id: \.Rev) { v in
                Section("版本 \(v.Rev)    \(v.Device)") {
                    Text(
                        Date(timeIntervalSince1970: Double(v.Updated) / 1000),
                        format: .dateTime.year().month().day().hour().minute()
                    ).foregroundStyle(.secondary)
                    Text(v.Preferences.isEmpty ? "未填写全局偏好" : v.Preferences)
                    Text((v.Styles ?? [:]).values.map(\.Name).sorted().joined(separator: "、"))
                    HStack {
                        Button("恢复全局偏好") {
                            if m.alert("恢复全局偏好？", "将使用版本 \(v.Rev) 的内容生成新版本。", "恢复") {
                                var next = m.settings
                                next.Preferences = v.Preferences
                                m.save(next)
                            }
                        }
                        Button("恢复全部风格") {
                            if m.alert("恢复写作风格？", "当前设置仍可在版本记录中查看。", "恢复") {
                                var next = m.settings
                                next.Styles = v.Styles
                                m.save(next)
                            }
                        }
                    }
                }
            }
        }.formStyle(.grouped).navigationTitle("版本记录").onAppear { m.history() }
    }
    var conflictView: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("另一台设备也有修改").font(.title2.bold())
            Text("服务端偏好")
            Text(m.pending?.Preferences ?? "").lineLimit(5)
            Text("本机偏好，可手动合并")
            TextEditor(text: $m.draft).frame(height: 96)
            Text("风格和词典将载入最新版本，未保存的操作需要重新确认。").foregroundStyle(.secondary)
            HStack {
                Button("使用服务端版本") {
                    if let v = m.pending { m.apply(v) }
                    m.pending = nil
                }
                Spacer()
                Button("保存合并偏好") {
                    if var next = m.pending {
                        let local = m.draft
                        m.apply(next)
                        m.pending = nil
                        next.Preferences = local
                        m.draft = local
                        m.save(next)
                    }
                }.buttonStyle(.borderedProminent)
            }
        }.padding(24).frame(width: 470)
    }
    func editWord(_ term: Term?) {
        original = term
        word = term?.Word ?? ""
        editingWord = true
    }
    var dictionary: some View {
        let terms = m.settings.Terms ?? []
        let matches = terms.filter {
            (!disabled || !$0.Enabled)
                && (searching.isEmpty || $0.Word.localizedCaseInsensitiveContains(searching))
        }
        return VStack(spacing: 14) {
            HStack {
                Text("\(terms.count) / 200 个词条").font(.headline)
                Spacer()
                if m.localMode { Button("检查学习进度") { m.startReview(retry:true) } }
                else { Button("学习记录") { m.review() } }
            }
            ProgressView(value: Double(terms.count), total: 200)
            if !m.agent.isEmpty { Text(m.agent).foregroundStyle(.secondary) }
            HStack {
                TextField("搜索词条", text: $searching).textFieldStyle(.roundedBorder)
                Button("添加词条") { editWord(nil) }.buttonStyle(.borderedProminent)
            }
            Toggle("只看已停用", isOn: $disabled).frame(maxWidth: .infinity, alignment: .leading)
            if matches.isEmpty {
                Text("没有匹配的词条。").foregroundStyle(.secondary).padding().frame(maxHeight: .infinity)
            } else {
                List(matches) { term in
                    Button {
                        editWord(term)
                    } label: {
                        HStack {
                            VStack(alignment: .leading, spacing: 4) {
                                Text(term.Word).font(.headline)
                                Text(term.Origin == "manual" ? "手动添加" : "语音纠正    \(term.Count) 次").font(
                                    .caption
                                ).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Text(term.Enabled ? "启用中" : "已停用").foregroundStyle(.secondary)
                            Image(systemName: "chevron.right")
                        }.contentShape(Rectangle()).padding(.vertical, 6)
                    }.buttonStyle(.plain)
                }.listStyle(.inset)
            }
            Text("每 10 次已应用的选区修改复核一次，只学习明确的拼写纠正。").font(.caption).foregroundStyle(.secondary)
        }.padding(24)
    }
    private func updateWord(_ value: Term?) {
        var next = m.settings
        var terms = next.Terms ?? []
        if let original { terms.removeAll { $0.Word == original.Word } }
        if let value { terms.append(value) }
        next.Terms = terms
        m.save(next) { editingWord = false }
    }
    var wordEditor: some View {
        let value = word.trimmingCharacters(in: .whitespacesAndNewlines)
        let duplicate = (m.settings.Terms ?? []).contains { $0.Word == value && $0.Word != original?.Word }
        return VStack(alignment: .leading, spacing: 16) {
            Text(original == nil ? "添加词条" : "词条详情").font(.title2.bold())
            Text("只影响文字整理和选区修改，不改变原始转录。").foregroundStyle(.secondary)
            TextField("正确拼写", text: $word).textFieldStyle(.roundedBorder).controlSize(.large)
            if duplicate || value.unicodeScalars.count > 100 {
                Text(duplicate ? "词条已存在。" : "每个词条最多 100 个字符。").foregroundStyle(.red)
            }
            if (m.settings.Terms ?? []).count >= 200 { Text("超过上限会自动压缩词典，手动词条也参与。") }
            HStack {
                if let term = original {
                    Button(term.Enabled ? "停用" : "启用") {
                        var t = term
                        t.Enabled.toggle()
                        updateWord(t)
                    }
                    Button("删除", role: .destructive) {
                        if m.alert("删除词条？", "所有设备都会移除此词条。", "删除") { updateWord(nil) }
                    }
                }
                Spacer()
                Button("取消") { editingWord = false }
                Button("保存词条") { updateWord(Term(Word: value, Enabled: original?.Enabled ?? true)) }
                    .disabled(m.busy || duplicate || value.isEmpty || value.unicodeScalars.count > 100)
                    .buttonStyle(.borderedProminent)
            }
            if !m.message.isEmpty { Text(m.message).font(.caption) }
        }.padding(24).frame(width: 470)
    }
}
