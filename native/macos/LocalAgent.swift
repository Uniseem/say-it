import Foundation

struct LocalEdit: Codable, Equatable {
    let selected_text, asr_text, llm_text: String
    let created: Date
    init?(_ mode: String, _ outcome: String, _ selected: String, _ raw: String, _ text: String) {
        guard mode == "edit", outcome == "applied", !selected.isEmpty, !selected.contains("\u{fffc}"),
              !raw.isEmpty, !text.isEmpty else { return nil }
        selected_text = selected
        asr_text = raw
        llm_text = text
        created = Date()
    }
}

struct Spelling: Decodable, Hashable {
    let position: Int
    let word: String
}

enum LocalAgent {
    static func compact(_ terms: [Term]) -> [Term] {
        guard terms.count > 200 else { return terms }
        return Array(terms.sorted {
            if $0.Count != $1.Count { return $0.Count > $1.Count }
            if $0.Updated != $1.Updated { return $0.Updated > $1.Updated }
            return $0.Word < $1.Word
        }.prefix(200))
    }

    static func apply(_ items: [Spelling], to terms: [Term], batch: [LocalEdit]) -> [Term] {
        guard batch.count == 10 else { return terms }
        var result = terms, seen = Set<Spelling>()
        let now = Int64(Date().timeIntervalSince1970 * 1000)
        for item in items where (1...10).contains(item.position) {
            let row = batch[item.position - 1]
            let word = item.word.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !word.isEmpty, word.unicodeScalars.count <= 100, row.llm_text.contains(word),
                  !row.selected_text.contains(word), seen.insert(Spelling(position:item.position, word:word)).inserted else { continue }
            if let i = result.firstIndex(where: { $0.Word == word }) {
                result[i].Count += 1
                result[i].Updated = now
            } else {
                result.append(Term(Word: word, Origin: "agent", Count: 1, Updated: now))
            }
        }
        return compact(result)
    }

    static func review(_ batch: [LocalEdit], models: Models, binary: URL, prompts: [String:String]) async throws -> [Spelling] {
        let failed = InputFailure.incomplete
        guard batch.count == 10, let hello = prompts["agentInit"], let thread = prompts["agentThread"] else { throw failed }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false, attributes:[.posixPermissions:0o700])
        defer { try? FileManager.default.removeItem(at: dir) }
        func quote(_ s: String) throws -> String {
            String(decoding:try JSONEncoder().encode(s), as:UTF8.self).replacingOccurrences(of:"\\/", with:"/")
        }
        let base = String(models.chatEndpoint.dropLast("/chat/completions".count))
        let config = """
        model_provider = "editor"
        model = \(try quote(models.Model))
        [model_providers.editor]
        name = "Say It"
        wire_api = "responses"
        base_url = \(try quote(base))
        """ + (models.LLMKey.isEmpty ? "" : "\nenv_key = \"SAYIT_EDITOR_KEY\"\n")
        try config.write(to:dir.appendingPathComponent("config.toml"),atomically:true,encoding:.utf8)
        let process = Process(), input = Pipe(), output = Pipe()
        process.executableURL = binary
        process.currentDirectoryURL = dir
        process.arguments = ["app-server"]
        process.environment = ["HOME":dir.path,"CODEX_HOME":dir.path,"PATH":"/usr/bin:/bin","SAYIT_EDITOR_KEY":models.LLMKey]
        process.standardInput = input
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        try Task.checkCancellation()
        try process.run()
        let timeout = DispatchWorkItem { if process.isRunning { process.terminate() } }
        DispatchQueue.global().asyncAfter(deadline:.now()+90,execute:timeout)
        defer {
            timeout.cancel()
            try? input.fileHandleForWriting.close()
            if process.isRunning { process.terminate() }
            process.waitUntilExit()
        }
        func send(_ s: String) throws {
            try input.fileHandleForWriting.write(contentsOf: Data((s+"\n").utf8))
        }
        return try await withTaskCancellationHandler(operation: {
            try send(hello)
            var stage = 1
            for try await line in output.fileHandleForReading.bytes.lines {
                try Task.checkCancellation()
                guard line.utf8.count <= 2<<20, let msg = try JSONSerialization.jsonObject(with:Data(line.utf8)) as? JSON,
                      msg["error"] == nil else { throw failed }
                if let method = msg["method"] as? String {
                    if stage == 3, method == "item/tool/call", let params = msg["params"] as? JSON,
                       params["tool"] as? String == "submit_spellings", let args = params["arguments"] as? JSON,
                       let items = args["items"] as? [JSON] {
                        return try JSONDecoder().decode([Spelling].self,from:JSONSerialization.data(withJSONObject:items))
                    }
                    if msg["id"] != nil || method == "turn/completed" { throw failed }
                } else if stage == 1, msg["id"] as? Int == 1 {
                    try send(#"{"method":"initialized"}"#)
                    try send(thread)
                    stage = 2
                } else if stage == 2, msg["id"] as? Int == 2 {
                    guard let result = msg["result"] as? JSON, result["isolatedDynamicTools"] as? Bool == true,
                          let info = result["thread"] as? JSON, let id = info["id"] as? String, !id.isEmpty else { throw failed }
                    let rows = batch.map { ["selected_text":$0.selected_text,"asr_text":$0.asr_text,"llm_text":$0.llm_text] }
                    let text = String(decoding:try JSONEncoder().encode(rows),as:UTF8.self)
                    let params: JSON = ["threadId":id,"effort":"none","input":[["type":"text","text":text]]]
                    let turn: JSON = ["method":"turn/start","id":3,"params":params]
                    try send(String(decoding:try JSONSerialization.data(withJSONObject:turn),as:UTF8.self))
                    stage = 3
                }
            }
            throw failed
        }, onCancel: { if process.isRunning { process.terminate() } })
    }
}

extension Profile {
    var recentEdits: [LocalEdit] {
        let cutoff = Date().addingTimeInterval(-7*86400)
        return (edits ?? []).filter { $0.created > cutoff }
    }
    mutating func replaceModels(_ next: Models) {
        edits = models.chatEndpoint == next.chatEndpoint ? recentEdits : []
        models = next
    }
}

@MainActor extension Model {
    func startReview(_ row: LocalEdit? = nil, retry: Bool = false) {
        guard localMode else { return }
        do {
            var profile = try Profile.load()
            var queue = profile.recentEdits
            if let row { queue.append(row) }
            if queue != profile.edits {
                profile.edits = queue
                try profile.save()
            }
            guard reviewTask == nil else { return }
            guard queue.count >= 10 else {
                retryReview = .distantPast
                agent = "本机学习    已完成 \(queue.count) / 10 次修改"
                return
            }
            guard retry || Date() >= retryReview else { return }
            let batch = Array(queue.prefix(10)), cfg = models
            agent = "正在本机复核 10 次修改"
            reviewTask = Task { [weak self] in
                do {
                    let binary = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/codex")
                    let items = try await LocalAgent.review(batch,models:cfg,binary:binary,prompts:Providers.prompts)
                    guard let self, !Task.isCancelled, localMode, cfg == models else { return }
                    var current = try Profile.load()
                    guard current.models == cfg, current.recentEdits.starts(with:batch) else { throw InputFailure.incomplete }
                    let before = current.settings.Terms ?? []
                    let terms = LocalAgent.apply(items,to:before,batch:batch)
                    current.edits = Array(current.recentEdits.dropFirst(10))
                    if terms != before {
                        current.settings.Terms = terms
                        current.settings.Rev += 1
                        current.settings.Updated = Int64(Date().timeIntervalSince1970*1000)
                        current.pendingTerms = true
                    }
                    try current.save()
                    settings = current.settings
                    reviewTask = nil
                    retryReview = .distantPast
                    startReview()
                } catch {
                    guard let self, !Task.isCancelled else { return }
                    reviewTask = nil
                    retryReview = Date().addingTimeInterval(300)
                    agent = "本机复核未完成，请检查 DeepSeek 的 Responses 支持。5 分钟后重试。"
                }
            }
        } catch { agent = "无法保存本机学习记录，请检查钥匙串权限。" }
    }
}
