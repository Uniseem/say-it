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
    var styles: [String] { ["自然", "正式", "简洁", "结构化"] + (Styles ?? [:]).values.map(\.Name).sorted() }
    func key(_ name: String) -> String { Styles?.first { $0.value.Name == name }?.key ?? name }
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
        var r = URLRequest(url: url, timeoutInterval: 12)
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
    func finish(_ id: String, _ outcome: String) async {
        let body = try? JSONEncoder().encode(["ID": id, "Outcome": outcome])
        _ = try? await data(outcome == "cancel" ? "cancel" : "confirm", body)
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
    var ID = UUID().uuidString, Mode = "dictate", Selection = "", Style = "自然", Format = "纯文本", File = false
}
struct Event: Codable {
    var Kind: String, Text = "", Source: String? = nil
}

@MainActor final class Speech {
    let service: Service
    var start: Start
    var event: (Event) -> Void = { _ in }
    private var socket: URLSessionWebSocketTask?
    private var sender: Task<Void, Never>?, receiver: Task<Void, Never>?, retry: Task<Void, Never>?
    private var queue: AsyncStream<URLSessionWebSocketTask.Message>.Continuation?
    private var localQueue: AsyncStream<Data>.Continuation?
    private var decoder: Task<Void, Never>?
    private var pcm = Data()
    private var generation = 0, tries = 0
    private var offline = false, terminal = false
    private var deadline = Date.distantFuture
    private(set) var stopped = false, local = "", raw = "", source = "", accepted = ""
    var transcript: String {
        guard !source.isEmpty, raw.hasPrefix(source) else { return raw }
        return accepted + raw.dropFirst(source.count)
    }
    init(_ service: Service, _ start: Start) {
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
        connect()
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
        if !offline { send(.data(data)) }
    }
    func stop() {
        guard !stopped && !terminal else { return }
        stopped = true
        localQueue?.finish()
        if offline {
            recover()
        } else {
            deadline = Date().addingTimeInterval(start.File ? 100 : 20)
            send(.string("{\"Kind\":\"stop\"}"))
        }
    }
    func change(_ style: String, _ format: String) {
        start.Style = style
        start.Format = format
        if !offline && !terminal {
            let options = Event(Kind: "style", Text: json(start))
            send(.string(json(options)))
        }
    }
    func retryNow() {
        if offline {
            tries = 0
            recover()
        } else {
            deadline = Date().addingTimeInterval(100)
            change(start.Style, start.Format)
        }
    }
    func checkTimeout() { if !terminal && Date() > deadline { lost() } }
    func cancel() {
        terminal = true
        disconnect()
        retry?.cancel()
        decoder?.cancel()
        localQueue?.finish()
        pcm.removeAll()
    }
    private func json<T: Encodable>(_ value: T) -> String {
        String(decoding: try! JSONEncoder().encode(value), as: UTF8.self)
    }
    private func send(_ message: URLSessionWebSocketTask.Message) {
        if case .dropped = queue?.yield(message) { lost() }
    }
    private func disconnect() {
        generation += 1
        queue?.finish()
        queue = nil
        socket?.cancel(with: .goingAway, reason: nil)
        socket = nil
        sender?.cancel()
        receiver?.cancel()
        deadline = .distantFuture
    }
    private func lost(manual: Bool = false) {
        guard !offline && !terminal else { return }
        disconnect()
        offline = true
        source = ""
        accepted = ""
        raw = ""
        if !manual {
            event(Event(Kind: "offline", Text: "连接中断，录完后恢复"))
            if stopped { recover() }
        }
    }
    private func recover() {
        retry?.cancel()
        guard tries < 3 else {
            event(Event(Kind: "retry", Text: "网络未恢复，录音暂存在本机。"))
            return
        }
        tries += 1
        retry = Task {
            try? await Task.sleep(nanoseconds: UInt64(tries) * 400_000_000)
            guard !Task.isCancelled && !terminal else { return }
            start.File = true
            offline = false
            event(Event(Kind: "recovering", Text: "正在恢复完整录音"))
            connect()
            deadline = Date().addingTimeInterval(100)
            for offset in stride(from: 0, to: pcm.count, by: 65536) {
                send(.data(pcm.subdata(in: offset..<min(pcm.count, offset + 65536))))
            }
            send(.string("{\"Kind\":\"stop\"}"))
        }
    }
    private func connect() {
        guard var request = try? service.request("speech"),
            var url = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)
        else { return }
        url.scheme = url.scheme == "https" ? "wss" : "ws"
        request.url = url.url
        request.timeoutInterval = 120
        let ws = Service.session.webSocketTask(with: request)
        ws.maximumMessageSize = 1_048_576
        socket = ws
        let id = generation
        let (messages, input) = AsyncStream.makeStream(
            of: URLSessionWebSocketTask.Message.self, bufferingPolicy: .bufferingOldest(256))
        queue = input
        send(.string(json(start)))
        ws.resume()
        sender = Task {
            do { for await packet in messages { try await ws.send(packet) } } catch {
                if id == generation { lost() }
            }
        }
        receiver = Task {
            do {
                while id == generation {
                    let message = try await ws.receive()
                    guard id == generation else { return }
                    let data: Data
                    switch message {
                    case .data(let d): data = d
                    case .string(let s): data = Data(s.utf8)
                    @unknown default: continue
                    }
                    var e = try JSONDecoder().decode(Event.self, from: data)
                    if stopped && (start.File || ["editing", "preview"].contains(e.Kind)) {
                        deadline = Date().addingTimeInterval(100)
                    }
                    switch e.Kind {
                    case "asr", "editing": raw = e.Text
                    case "segment":
                        source = e.Source ?? ""
                        accepted = e.Text
                    case "recover", "busy":
                        lost()
                        return
                    case "fileFailed":
                        lost(manual: true)
                        e.Kind = "retry"
                    case "retry": deadline = .distantFuture
                    case "error", "empty", "result": cancel()
                    default: break
                    }
                    event(e)
                }
            } catch { if id == generation { lost() } }
        }
    }
}
