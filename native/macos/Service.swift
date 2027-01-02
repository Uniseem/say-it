import Foundation

struct Style: Codable, Equatable {
    var Name, Instruction: String
}

struct Term: Codable, Equatable, Identifiable {
    var Word: String
    var Enabled = true
    var Origin = "manual"
    var Count = 0
    var Updated: Int64 = 0
    var id: String { Word }
}

struct Settings: Codable, Equatable {
    var Language = "zh-Hans", Preferences = "", Retention = 7
    var Styles: [String: Style]? = [:]
    var Terms: [Term]? = []
    var Rev: Int64 = 0, Updated: Int64 = 0
    var Device = ""
    static let presets = ["正式", "自然", "简洁", "文言文"]
    static func customLabel(_ name: String) -> String {
        presets.contains(name) ? name + "（自定义）" : name
    }
    var styles: [String] { Self.presets + (Styles ?? [:]).values.map { Self.customLabel($0.Name) }.sorted() }
    func key(_ name: String) -> String {
        if Self.presets.contains(name) { return name }
        guard let key = Styles?.first(where: { Self.customLabel($0.value.Name) == name })?.key else { return "正式" }
        return key == "文言文" ? "custom:文言文" : key
    }
}

enum ServiceError: LocalizedError {
    case message(String)
    case conflict
    var errorDescription: String? {
        switch self {
        case .message(let msg): return msg
        case .conflict: return "另一台设备已修改设置，请选择保留的内容。"
        }
    }
}

private final class NoRedirect: NSObject, URLSessionTaskDelegate {
    func urlSession(
        _ session: URLSession, task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) { completionHandler(nil) }
}

struct Service {
    static let session = URLSession(configuration: .ephemeral, delegate: NoRedirect(), delegateQueue: nil)
    var address: String
    var token = ""
    static func normalize(_ raw: String) throws -> String {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "：", with: ":")
        if !s.contains("://") { s = "https://" + s }
        while s.hasSuffix("/") { s.removeLast() }
        guard let parts = URLComponents(string: s), let host = parts.host, !host.isEmpty,
            ["http", "https"].contains(parts.scheme?.lowercased() ?? ""), parts.user == nil,
            parts.password == nil,
            parts.query == nil, parts.fragment == nil, !s.hasSuffix(":"),
            (1...65535).contains(parts.port ?? 443),
            !parts.path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }),
            let url = parts.url
        else { throw ServiceError.message("请检查服务地址、协议和端口。") }
        return url.absoluteString
    }
    func request(_ op: String, body: Data? = nil) throws -> URLRequest {
        guard let url = URL(string: address + "/api/" + op) else { throw ServiceError.message("服务地址无效。") }
        var r = URLRequest(url: url, timeoutInterval: op == "device" ? 110 : 12)
        if !token.isEmpty { r.setValue("Bearer " + token, forHTTPHeaderField: "Authorization") }
        if let body {
            r.httpMethod = "POST"
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
            r.httpBody = body
        }
        return r
    }
    func data(_ op: String, _ body: Data? = nil) async throws -> Data {
        let (data, response) = try await Self.session.data(for: request(op, body: body))
        let status = (response as? HTTPURLResponse)?.statusCode
        if status == 409 { throw ServiceError.conflict }
        guard status == 200 else {
            let result = try? JSONDecoder().decode([String: String].self, from: data)
            throw ServiceError.message(result?["error"] ?? "服务请求失败，请检查连接。")
        }
        return data
    }
    func read<T: Decodable>(_ op: String, _ body: Data? = nil) async throws -> T {
        try JSONDecoder().decode(T.self, from: await data(op, body))
    }

}

final class Preview {
    private let model: UnsafeMutableRawPointer
    private let session: UnsafeMutableRawPointer
    private var committed = "", partial = ""

    init(_ language: String) throws {
        let folder = Bundle.main.resourceURL!.appendingPathComponent("models")
        let data = try Data(
            contentsOf: folder.appendingPathComponent(language.hasPrefix("zh") ? "zh.tzf" : "en-ru-uk.tzf"),
            options: .mappedIfSafe)
        let vad = try Data(contentsOf: folder.appendingPathComponent("silero_vad.onnx"))
        var error = [CChar](repeating: 0, count: 512)
        let m = data.withUnsafeBytes { bytes in
            vad.withUnsafeBytes { voice in
                tinyasr_load(
                    bytes.bindMemory(to: UInt8.self).baseAddress, bytes.count,
                    voice.bindMemory(to: UInt8.self).baseAddress, voice.count, &error, 512)
            }
        }
        guard let m else { throw ServiceError.message("本地模型加载失败。") }
        guard let s = tinyasr_session_new(m, language, nil, 4, 0, &error, 512) else {
            tinyasr_free(m)
            throw ServiceError.message("本地模型不支持此语言。")
        }
        model = m
        session = s
    }

    deinit {
        tinyasr_session_free(session)
        tinyasr_free(model)
    }

    private struct Word: Decodable {
        let text: String
        let join: Bool?
    }
    private struct Event: Decodable {
        let type: String
        let words, open, tail: [Word]?
    }
    private func join(_ prefix: String, _ words: [Word]?) -> String {
        var s = prefix
        for w in words ?? [] {
            if w.join != true && !s.isEmpty && !s.hasSuffix("\n") { s += " " }
            s += w.text
        }
        return s
    }
    func feed(_ bytes: Data?) -> String {
        let ptr: UnsafePointer<CChar>?
        if let bytes {
            let samples = bytes.withUnsafeBytes { $0.bindMemory(to: Int16.self).map { Float($0) / 32768 } }
            ptr = tinyasr_session_push(session, samples, samples.count)
        } else {
            ptr = tinyasr_session_finish(session)
        }
        if let ptr,
            let events = try? JSONDecoder().decode([Event].self, from: Data(String(cString: ptr).utf8))
        {
            for e in events {
                switch e.type {
                case "commit":
                    committed = join(committed, e.words)
                    partial = ""
                case "replace":
                    committed = join("", e.words)
                    partial = ""
                case "partial":
                    partial = String(join(join(committed, e.open), e.tail).dropFirst(committed.count))
                default: break
                }
            }
        }
        return committed + partial
    }
}

struct Start: Codable {
    var ID = UUID().uuidString, Mode = "dictate", Selection = "", Style = "正式", Format = "纯文本", File = false
}
struct Event: Codable {
    var Kind: String, Text = "", Source: String? = nil
}

@MainActor final class Speech {
    let service: Service
    var start: Start
    var event: (Event) -> Void = { _ in }
    let provider: Providers
    let settings: Settings
    private var input: Task<Void,Never>?, editor: Task<Void,Never>?
    private var queue: AsyncStream<Data>.Continuation?
    private var revision = 0, duration = 0
    private var committed = "", complete = false
    private var localQueue: AsyncStream<Data>.Continuation?
    private var decoder: Task<Void, Never>?
    private var pcm = Data()
    private var generation = 0
    private var offline = false, terminal = false
    private var deadline = Date.distantFuture
    private(set) var stopped = false, local = "", raw = "", source = "", accepted = ""
    var transcript: String {
        guard !source.isEmpty, raw.hasPrefix(source) else { return raw }
        return accepted + raw.dropFirst(source.count)
    }
    init(_ service: Service, _ start: Start, _ settings: Settings, _ models: Models, loopback: String? = nil) {
        self.settings = settings
        self.provider = Providers(c: models,loopback: loopback)
        self.service = service
        self.start = start
    }

    func begin(language: String) {
        let (chunks, input) = AsyncStream.makeStream(of: Data.self)
        localQueue = input
        decoder = Task.detached(priority: .userInitiated) { [weak self] in
            guard let engine = try? Preview(language) else {
                await self?.receiveLocal(nil)
                return
            }
            for await data in chunks {
                if Task.isCancelled { return }
                await self?.receiveLocal(engine.feed(data))
            }
            if !Task.isCancelled { await self?.receiveLocal(engine.feed(nil)) }
        }
        offline = start.File
        if !offline { recognize(false) }
    }
    func receiveLocal(_ text: String?) {
        guard !terminal else { return }
        guard let text else {
            event(Event(Kind: "notice", Text: "本地预览不可用，仍可使用云端识别。"))
            return
        }
        if local != text {
            local = text
            event(Event(Kind: "local", Text: text))
        }
    }
    func append(_ bytes: Data) {
        guard !stopped && !terminal && !bytes.isEmpty else { return }
        let data = bytes.prefix(max(0, 9_600_000 - pcm.count))
        if data.isEmpty { return }
        pcm.append(data)
        localQueue?.yield(data)
        if !offline { queue?.yield(data) }
    }
    func stop() {
        guard !stopped && !terminal else { return }
        stopped = true
        localQueue?.finish()
        duration = pcm.count/32
        queue?.finish()
        if offline { recognize(true) }
        else { deadline = Date().addingTimeInterval(20) }
    }
    func change(_ style: String, _ format: String) {
        guard !terminal else { return }
        start.Style = style
        start.Format = format
        resetEditor()
        edit()
    }
    func retryNow() {
        guard stopped && !terminal else { return }
        if complete { edit() } else { recognize(true) }
    }
    func checkTimeout() { if !terminal && Date() > deadline { lost() } }
    func cancel() {
        terminal=true
        generation += 1
        revision += 1
        queue?.finish()
        input?.cancel()
        editor?.cancel()
        decoder?.cancel()
        localQueue?.finish()
        pcm.removeAll()
    }
    func record(_ outcome: String, _ text: String) {
        guard outcome != "cancel", !service.token.isEmpty, !text.isEmpty else { return }
        let record: JSON = ["ID":start.ID,"Mode":start.Mode,"Selection":start.Selection,"Style":start.Style,
            "Format":start.Format,"Duration":duration,"Raw":raw,"Text":text,"Rev":settings.Rev,"Outcome":outcome]
        guard let data=try? JSONSerialization.data(withJSONObject:record) else {return}
        Task { _ = try? await service.data("record",data) }
    }
    private func resetEditor() {
        revision += 1
        editor?.cancel()
        editor=nil
        source=""
        accepted=""
    }
    func lost() {
        guard !offline && !terminal && !complete else {return}
        generation += 1
        offline=true
        deadline = .distantFuture
        input?.cancel()
        queue?.finish()
        resetEditor()
        raw=""
        committed=""
        event(Event(Kind:"offline",Text:"连接中断，录完后恢复"))
        if stopped {recognize(true)}
    }
    private func received(_ id:Int,_ text:String,_ final:Bool) {
        guard id==generation && !terminal else {return}
        raw=text
        event(Event(Kind:"asr",Text:text))
        if final && start.Mode=="dictate" {committed=text;edit()}
    }
    private func recognize(_ file:Bool) {
        generation += 1
        let id=generation
        let (stream,handle)=AsyncStream.makeStream(of:Data.self)
        queue=handle
        if file && !start.File {event(Event(Kind:"recovering",Text:"正在恢复完整录音"))}
        let update: @Sendable (String,Bool) async -> Void = { [weak self] text, final in
            await self?.received(id,text,final)
        }
        input=Task {
            do {
                try provider.c.validate()
                let text:String
                if file {text=try await provider.recover(pcm,update:update)}
                else {text=try await provider.realtime(stream,update:update)}
                guard id==generation && !terminal else {return}
                guard stopped else {throw InputFailure.incomplete}
                if !file && text.isEmpty && pcm.withUnsafeBytes({say_voiced($0.bindMemory(to:UInt8.self).baseAddress,Int32(pcm.count)) != 0}) {throw InputFailure.incomplete}
                deadline = .distantFuture
                raw=text
                committed=text
                complete=true
                guard !text.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty else {
                    event(Event(Kind:"empty",Text:"没有识别到语音"))
                    return
                }
                event(Event(Kind:"editing",Text:text))
                edit()
            } catch {
                guard id==generation && !terminal else {return}
                if !file {lost()}
                else {event(Event(Kind:"retry",Text:(error as? ServiceError)?.localizedDescription ?? "识别失败，请检查百炼配置和网络。"))}
            }
        }
    }
    private func edit() {
        guard !terminal, editor==nil, !committed.isEmpty, complete || start.Mode=="dictate" else {return}
        let text=committed
        if source==text && !accepted.isEmpty {
            if complete {
                cancel()
                event(Event(Kind:"result",Text:accepted))
            }
            return
        }
        revision += 1
        let id=revision
        editor=Task {
            do {
                let result=try await provider.rewrite(settings,start,text,source,accepted) { [weak self] draft in
                    guard let self,self.revision==id,self.complete,self.committed==text,!self.terminal else {return}
                    self.event(Event(Kind:"preview",Text:draft))
                }
                guard id==revision && !terminal else {return}
                source=text
                accepted=result
                if !complete || text != committed {event(Event(Kind:"segment",Text:result,Source:text))}
            } catch {
                guard id==revision && !terminal else {return}
                if text==committed {
                    editor=nil
                    if complete {event(Event(Kind:"retry",Text:(error as? ServiceError)?.localizedDescription ?? "整理失败，请检查文字模型和网络。"))}
                    return
                }
            }
            editor=nil
            edit()
        }
    }
}
