import Foundation
import Security

struct Models: Codable, Equatable {
    var ASRKey = "", Region = "cn-beijing", Workspace = ""
    var Base = "https://api.deepseek.com", Model = "deepseek-flash", LLMKey = ""
    var host: String {
        if !Workspace.isEmpty { return "\(Workspace).\(Region).maas.aliyuncs.com" }
        return Region == "cn-beijing" ? "dashscope.aliyuncs.com" : "dashscope-intl.aliyuncs.com"
    }
    var StreamModel = "qwen-audio-4-asr-streaming", FileModel = "qwen-audio-4-asr"
    var StreamURL = "", FileURL = ""
    var streamEndpoint: String { StreamURL.isEmpty ? "wss://"+host+"/api-ws/v1/inference" : StreamURL }
    var fileEndpoint: String { FileURL.isEmpty ? "https://"+host+"/api/v1/services/aigc/multimodal-generation/generation" : FileURL }
    var chatEndpoint: String {
        let base = Base.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        return base.hasSuffix("/chat/completions") ? base : base+"/chat/completions"
    }
    func validate() throws {
        func endpoint(_ raw: String, _ schemes: [String]) -> Bool {
            guard !raw.contains(where: { $0.isWhitespace }),
                  let u = URLComponents(string: raw), let h = u.host, !h.isEmpty,
                  schemes.contains(u.scheme ?? ""), u.user == nil, u.password == nil,
                  u.fragment == nil, u.query == nil, (1...65535).contains(u.port ?? 443) else { return false }
            return true
        }
        guard [ASRKey, StreamModel, FileModel].allSatisfy({ !$0.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty }) else {
            throw ServiceError.message("请填写百炼密钥、实时模型和文件模型名称。")
        }
        guard ["cn-beijing","ap-southeast-1"].contains(Region),
              Workspace.range(of: "^[a-zA-Z0-9-]{0,64}$", options: .regularExpression) != nil,
              endpoint(streamEndpoint, ["wss","ws"]), endpoint(fileEndpoint, ["https","http"])
        else { throw ServiceError.message("请检查百炼工作空间和识别端点，实时端点使用 wss，文件端点使用 https。") }
        guard endpoint(Base, ["https","http"]), !Model.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty else {
            throw ServiceError.message("请检查 DeepSeek 接口地址和模型名称。")
        }
        if URL(string:Base)?.host?.lowercased() == "api.deepseek.com" && LLMKey.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty {
            throw ServiceError.message("请填写 DeepSeek API Key。")
        }
    }
}

// Profiles and servers predating configurable ASR omit these fields.
extension Models {
    init(from decoder: Decoder) throws {
        self.init()
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ASRKey = try c.decodeIfPresent(String.self, forKey:.ASRKey) ?? ASRKey
        LLMKey = try c.decodeIfPresent(String.self, forKey:.LLMKey) ?? LLMKey
        Region = try c.decodeIfPresent(String.self, forKey:.Region) ?? Region
        Workspace = try c.decodeIfPresent(String.self, forKey:.Workspace) ?? Workspace
        Base = try c.decodeIfPresent(String.self, forKey:.Base) ?? Base
        Model = try c.decodeIfPresent(String.self, forKey:.Model) ?? Model
        StreamModel = try c.decodeIfPresent(String.self, forKey:.StreamModel) ?? StreamModel
        FileModel = try c.decodeIfPresent(String.self, forKey:.FileModel) ?? FileModel
        StreamURL = try c.decodeIfPresent(String.self, forKey:.StreamURL) ?? StreamURL
        FileURL = try c.decodeIfPresent(String.self, forKey:.FileURL) ?? FileURL
    }
}

struct Profile: Codable {
    var models = Models()
    var settings = Settings()
    var pendingTerms = false
    var edits: [LocalEdit]?
    static var query: [String:Any] {
        [kSecClass as String:kSecClassGenericPassword,kSecAttrAccount as String:"desktop",kSecAttrService as String:"cc.uniseem.sayit.models"]
    }
    static func load() throws -> Profile {
        var q = query
        q[kSecReturnData as String] = true
        var item: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &item)
        if status == errSecItemNotFound { return Profile() }
        guard status == errSecSuccess, let data = item as? Data else { throw ServiceError.message("无法读取钥匙串。") }
        return try JSONDecoder().decode(Profile.self,from:data)
    }
    func save() throws {
        let fields: [String:Any] = [kSecValueData as String:try JSONEncoder().encode(self)]
        var status = SecItemUpdate(Self.query as CFDictionary, fields as CFDictionary)
        if status == errSecItemNotFound {
            let q = Self.query.merging(fields){_,v in v}
            status = SecItemAdd(q as CFDictionary,nil)
        }
        guard status == errSecSuccess else { throw ServiceError.message("无法保存本机配置，请检查钥匙串权限。") }
    }
}

struct DeviceSync: Codable {
    var Models: Models
    var Terms: [Term]?
}

extension Service {
    func sync(_ profile: Profile) async throws -> Profile {
        let remote: DeviceSync = try await read("device")
        var c = profile.models
        if !remote.Models.ASRKey.isEmpty { c.ASRKey = "" }
        if !remote.Models.LLMKey.isEmpty { c.LLMKey = "" }
        let merge = DeviceSync(Models:c,Terms:profile.pendingTerms ? profile.settings.Terms ?? [] : [])
        let next: DeviceSync
        if merge.Terms?.isEmpty == false || !c.ASRKey.isEmpty || !c.LLMKey.isEmpty {
            next = try await read("device",JSONEncoder().encode(merge))
        } else { next = remote }
        let settings: Settings = try await read("settings")
        var merged = profile
        merged.replaceModels(next.Models)
        merged.settings = settings
        merged.pendingTerms = false
        return merged
    }
}

typealias JSON = [String:Any]
enum InputFailure: Error { case incomplete, split }
struct Providers {
    let c: Models
    // Used only by the isolated stdin replay harness.
    var loopback: String?
    static let prompts: [String:String] = {
        guard let url=Bundle.main.url(forResource:"editor",withExtension:"json"),
            let bytes=try? Data(contentsOf:url),let p=try? JSONDecoder().decode([String:String].self,from:bytes) else { return [:] }
        return p
    }()

    func request(_ url:String,_ key:String) throws -> URLRequest {
        guard let endpoint=URL(string:url) else {throw ServiceError.message("模型地址无效。")}
        var req=URLRequest(url:endpoint,timeoutInterval:90)
        req.setValue("SayIt/0.1",forHTTPHeaderField:"User-Agent")
        if !key.isEmpty {req.setValue("Bearer "+key,forHTTPHeaderField:"Authorization")}
        return req
    }

    func events(_ url:String,_ key:String,_ body:JSON, audio:Bool=false, receive:(JSON)throws->Void) async throws {
        var r=try request(url,key)
        r.httpMethod="POST"
        r.setValue("application/json",forHTTPHeaderField:"Content-Type")
        r.setValue("text/event-stream",forHTTPHeaderField:"Accept")
        if audio {r.setValue("enable",forHTTPHeaderField:"X-DashScope-SSE")}
        r.httpBody=try JSONSerialization.data(withJSONObject:body,options:.withoutEscapingSlashes)
        if audio && (r.httpBody?.count ?? 0)>10_000_000 {throw InputFailure.split}
        let (stream,response)=try await Service.session.bytes(for:r)
        let status=(response as? HTTPURLResponse)?.statusCode ?? 0
        if status != 200 {
            var data=Data()
            for try await byte in stream.prefix(8192) {data.append(byte)}
            let value=String(decoding:data,as:UTF8.self)
            if status==402 || value.contains("Arrearage"){throw ServiceError.message("模型服务余额不足。")}
            if audio && value.contains("ASR_RESPONSE_HAVE_NO_WORDS"){return}
            if audio && [400,413].contains(status){throw InputFailure.split}
            throw ServiceError.message("模型请求失败（HTTP \(status)）。")
        }
        func accept(_ data:Data)throws{
            guard data.count<=2<<20,let obj=try JSONSerialization.jsonObject(with:data) as? JSON,obj["error"]==nil,obj["code"]==nil else {throw InputFailure.incomplete}
            try receive(obj)
        }
        if response.mimeType=="application/json" {
            var data=Data()
            for try await b in stream.prefix((2<<20)+1){data.append(b)}
            try accept(data)
        }else{
            for try await line in stream.lines where line.hasPrefix("data:"){
                try Task.checkCancellation()
                let data=line.dropFirst(5).trimmingCharacters(in:.whitespaces)
                if data=="[DONE]"{break}
                if !data.isEmpty{try accept(Data(data.utf8))}
            }
        }
    }

    func realtime(_ frames:AsyncStream<Data>,update:@escaping @Sendable (String,Bool) async->Void) async throws -> String {
        let endpoint=loopback.map{"ws"+$0.dropFirst(4)+"/api-ws/v1/inference"} ?? c.streamEndpoint
        let req=try request(endpoint,c.ASRKey)
        let ws=Service.session.webSocketTask(with:req)
        let id=UUID().uuidString.replacingOccurrences(of:"-",with:"")
        func message(_ action:String,_ payload:JSON)throws->URLSessionWebSocketTask.Message{
            let data=try JSONSerialization.data(withJSONObject:["header":["action":action,"task_id":id,"streaming":"duplex"],"payload":payload])
            return .string(String(decoding:data,as:UTF8.self))
        }
        func next() async throws -> (String,JSON){
            let data:Data
            switch try await ws.receive(){
            case .data(let d):data=d
            case .string(let s):data=Data(s.utf8)
            @unknown default:throw InputFailure.incomplete
            }
            guard let obj=try JSONSerialization.jsonObject(with:data) as? JSON,let header=obj["header"] as? JSON,let event=header["event"] as? String,
                (header["task_id"] as? String ?? id)==id else {throw InputFailure.incomplete}
            return (event,obj["payload"] as? JSON ?? [:])
        }
        let finish=try message("finish-task",["input":JSON()])
        ws.resume()
        defer {ws.cancel(with:.goingAway,reason:nil)}
        return try await withTaskCancellationHandler(operation:{
            try await ws.send(message("run-task",["task_group":"audio","task":"asr","function":"recognition","model":c.StreamModel,"parameters":["format":"pcm","sample_rate":16000],"input":JSON()]))
            guard try await next().0=="task-started" else {throw InputFailure.incomplete}
            let sender=Task {
                do {
                    for await data in frames{try Task.checkCancellation();try await ws.send(.data(data))}
                    try Task.checkCancellation()
                    try await ws.send(finish)
                } catch {ws.cancel();throw error}
            }
            defer {sender.cancel()}
            var last=0,raw="",pending=false
            while true{
                let (kind,payload)=try await next()
                if kind=="task-finished"{
                    guard !pending else {throw InputFailure.incomplete}
                    try await sender.value
                    return raw
                }
                if kind=="task-failed"{throw InputFailure.incomplete}
                guard kind=="result-generated",let output=payload["output"] as? JSON,let sentence=output["sentence"] as? JSON,sentence["heartbeat"] as? Bool != true,let number=sentence["sentence_id"] as? Int,number>last else {continue}
                let text=sentence["text"] as? String ?? ""
                let final=sentence["sentence_end"] as? Bool == true
                guard number==last+1,!(final && text.isEmpty && pending)else{throw InputFailure.incomplete}
                if final {last=number;pending=false;raw+=text}
                else if !text.isEmpty{pending=true}
                if !text.isEmpty{await update(final ? raw:raw+text,final)}
            }
        },onCancel:{ws.cancel()})
    }

    func recover(_ pcm:Data,update:@escaping @Sendable (String,Bool)async->Void) async throws -> String{
        let url=loopback.map{$0+"/api/v1/services/aigc/multimodal-generation/generation"} ?? c.fileEndpoint
        var result=""
        func part(_ input:Data,_ limit:Int,_ retry:Bool)async throws{
            var offset=0
            while offset<input.count{
                try Task.checkCancellation()
                let count=input.withUnsafeBytes{Int(say_cut($0.bindMemory(to:UInt8.self).baseAddress!+offset,Int32(input.count-offset),Int32(limit)))}
                let bytes=input.subdata(in:offset..<offset+count)
                offset+=count
                if bytes.allSatisfy({$0==0}){continue}
                var encoded=Data(count:count+4096)
                let n=encoded.withUnsafeMutableBytes{dst in bytes.withUnsafeBytes{src in say_flac(src.bindMemory(to:UInt8.self).baseAddress,Int32(count),dst.bindMemory(to:UInt8.self).baseAddress,Int32(dst.count))}}
                guard n>0 else{throw InputFailure.incomplete}
                encoded.count=Int(n)
                let content:JSON=["type":"input_audio","input_audio":["data":"data:audio/flac;base64,"+encoded.base64EncodedString()]]
                let body:JSON=["model":c.FileModel,"parameters":["format":"flac","sample_rate":"16000"],"input":["messages":[["role":"user","content":[content]]]]]
                var last=""
                do{
                    try await events(url,c.ASRKey,body,audio:true){v in
                        let text=(v["text"] as? String) ?? ((v["output"] as? JSON)?["text"] as? String) ?? ""
                        if text.count>max(160,count*25/32000){throw InputFailure.incomplete}
                        if !text.isEmpty{last=text}
                    }
                    if last.isEmpty && bytes.withUnsafeBytes({say_voiced($0.bindMemory(to:UInt8.self).baseAddress,Int32(count))}) != 0 {throw InputFailure.incomplete}
                    result+=last
                    if !last.isEmpty {await update(result,false)}
                }catch is InputFailure where retry && count>384000{
                    try await part(bytes,((count+3)/4)*2,false)
                }
            }
        }
        try await part(pcm,1600000,true)
        return result
    }
}


extension Providers {
    func rewrite(_ v: Settings, _ s: Start, _ raw: String, _ source: String, _ prior: String,
                 preview: @escaping @MainActor (String) -> Void) async throws -> String {
        let p = Self.prompts
        guard p["dictate"] != nil else { throw ServiceError.message("缺少文字整理配置。") }
        let words = (v.Terms ?? []).filter(\.Enabled).map(\.Word)
        let id = s.Style == "custom:文言文" ? "文言文" : s.Style
        let instruction = Settings.presets.contains(s.Style) ? p[s.Style] : v.Styles?[id]?.Instruction
        var input: JSON = ["style":instruction ?? p["正式"]!,
                           "format":s.Format,"dictionary":words,"preferences":v.Preferences]
        var system = p["plainPrompt"]! + p["basePrompt"]!
        var segmented = false
        var reminder = p["dictationReminder"]!
        if s.Mode == "edit" {
            system += p["edit"]!
            input["language"] = v.Language
            input["selected_text"] = s.Selection
            input["spoken_instruction"] = raw
            reminder = p["selectionReminder"]!
        } else {
            let rules = p["basePrompt"]! + p["dictate"]! + p["correctionPrompt"]!
            system = p["plainPrompt"]! + rules
            input["speaker_locale"] = v.Language
            input["transcript"] = raw
            if !source.isEmpty && !prior.isEmpty && raw.hasPrefix(source) {
                let suffix = String(raw.dropFirst(source.count))
                input["new_speech"] = suffix
                func match(_ key:String, _ text:String) -> Bool { text.range(of:p[key]!,options:.regularExpression) != nil }
                if match("spokenNumber",source) && match("spokenNumber",suffix) && (match("correctionCue",suffix) || match("correctionCue",source)) {
                    system += p["recalculationPrompt"]!
                } else {
                    segmented = true
                    input["accepted_source"] = source
                    input["accepted_output"] = prior
                    system = rules + " " + p["segmentPrompt"]!
                    reminder += p["revisionReminder"]!
                }
            }
            if !words.isEmpty { system += " Use dictionary spellings for plausible sound-alikes only. Never insert unspoken terms." }
        }
        if s.Mode == "dictate", Settings.presets.contains(s.Style) {
            reminder += " " + p["stylePrompt"]! + p[s.Style]!
        }
        let content = String(decoding:try JSONSerialization.data(withJSONObject:input),as:UTF8.self) + reminder
        var body: JSON = ["model":c.Model,"stream":true,"temperature":0,
            "messages":[["role":"system","content":system],["role":"user","content":content]]]
        if c.Base.hasPrefix("https://dashscope.aliyuncs.com/") {
            body["enable_thinking"] = false
        } else { body["thinking"] = ["type":"disabled"] }
        var draft = "", done = false
        func join() -> String? {
            if !segmented { return draft }
            let text = draft.drop(while: \.isWhitespace)
            if text.hasPrefix("[[APPEND]]") { return prior + text.dropFirst(10).drop(while: \.isNewline) }
            if text.hasPrefix("[[REVISE]]") { return String(text.dropFirst(10).drop(while: \.isNewline)) }
            return nil
        }
        try await events(c.chatEndpoint,c.LLMKey,body) { value in
            guard let choice=(value["choices"] as? [JSON])?.first else {return}
            if choice["finish_reason"] as? String == "stop" {done=true}
            let delta=(choice["delta"] ?? choice["message"]) as? JSON
            if let token=delta?["content"] as? String, !token.isEmpty {
                draft += token
                if let text=join(),!text.isEmpty { Task { @MainActor in preview(text) } }
            }
        }
        try Task.checkCancellation()
        guard done else {throw InputFailure.incomplete}
        if segmented && join()==nil {return try await rewrite(v,s,raw,"","",preview:preview)}
        guard let text=join(),!text.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty else {throw InputFailure.incomplete}
        return text
    }
}
