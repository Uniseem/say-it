import AVFoundation
import AppKit

private struct Request: Decodable {
    var URL: String, Token: String, Start: Start, Language: String, PCM: Data
    var LocalModels: Models?
    var MockProvider: Bool?, DropMS: Int?
    var Realtime: Bool, PreviewOnly: Bool, CancelMS: Int, SwitchMS: Int, NextStyle: String, NextFormat: String
}
private struct ReplayResult: Encodable {
    var Status = "", Local = "", Raw = "", Text = "", Error = ""
    var Updates = 0, Segments = 0, Previews = 0, FirstLocal = 0, FirstASR = 0, FirstEdit = 0, Elapsed = 0
    var Recovered = false
}

@MainActor private func run(_ request: Request) async throws -> ReplayResult {
    let clock = Date()
    func elapsed() -> Int { Int(Date().timeIntervalSince(clock) * 1000) }
    var output = ReplayResult()
    let lang = request.Language.isEmpty ? "zh-Hans" : request.Language
    let data = request.PCM
    guard !data.isEmpty, data.count % 2 == 0, data.count <= 9_600_000 else {
        throw ServiceError.message("Invalid PCM length")
    }
    if request.PreviewOnly {
        let engine = try Preview(lang)
        for offset in stride(from: 0, to: data.count, by: 1600) {
            let text = engine.feed(data.subdata(in: offset..<min(offset + 1600, data.count)))
            if !text.isEmpty && output.FirstLocal == 0 { output.FirstLocal = elapsed() }
        }
        output.Local = engine.feed(nil)
        output.Status = "preview"
        output.Elapsed = elapsed()
        return output
    }
    let app: Speech
    if let models = request.LocalModels {
        try models.validate()
        app = Speech(Service(address:""),request.Start,Settings(Language:lang),models)
    } else {
        guard let u = URLComponents(string: request.URL), u.scheme == "http", u.host == "127.0.0.1",
            u.port != nil, u.user == nil, u.password == nil, u.path.isEmpty, u.query == nil, u.fragment == nil,
            !request.Token.isEmpty
        else { throw ServiceError.message("Replay requires an isolated local session") }
        let client = Service(address: request.URL, token: request.Token)
        let profile: DeviceSync = try await client.read("device")
        let settings: Settings = try await client.read("settings")
        app = Speech(client, request.Start, settings, profile.Models, loopback:request.MockProvider == true ? request.URL:nil)
    }
    app.event = { e in
        switch e.Kind {
        case "local":
            output.Local = e.Text
            if !e.Text.isEmpty && output.FirstLocal == 0 { output.FirstLocal = elapsed() }
        case "asr":
            output.Raw = e.Text
            output.Updates += 1
            if output.FirstASR == 0 { output.FirstASR = elapsed() }
        case "editing": output.Raw = e.Text
        case "segment": output.Segments += 1
        case "preview":
            output.Previews += 1
            if output.FirstEdit == 0 { output.FirstEdit = elapsed() }
        case "recovering": output.Recovered = true
        case "result":
            output.Status = "result"
            output.Text = e.Text
        case "retry", "empty", "error":
            output.Status = e.Kind
            output.Error = e.Text
        default: break
        }
    }
    app.begin(language: lang)
    var switched = false
    let strideSize = request.Realtime ? 1600 : 32768
    for i in stride(from: 0, to: data.count, by: strideSize) {
        let end = min(data.count, i + strideSize)
        if request.Realtime {
            let ms = end / 32 - elapsed()
            if ms > 0 { try await Task.sleep(nanoseconds: UInt64(ms) * 1_000_000) }
        }
        if !output.Status.isEmpty { break }
        if request.CancelMS > 0 && end >= request.CancelMS * 32 {
            output.Status = "cancel"
            break
        }
        if !switched && request.SwitchMS > 0 && end >= request.SwitchMS * 32 {
            switched = true
            app.change(request.NextStyle, request.NextFormat)
        }
        app.append(data.subdata(in: i..<end))
        if let drop=request.DropMS, drop>0 && end>=drop*32 && i<drop*32 {app.lost()}
        await Task.yield()
    }
    if output.Status.isEmpty { app.stop() }
    while output.Status.isEmpty && elapsed() < 480_000 {
        try await Task.sleep(nanoseconds: 10_000_000)
        app.checkTimeout()
    }
    app.cancel()
    if output.Status.isEmpty {
        output.Status = "error"
        output.Error = "Replay timeout"
    }
    output.Elapsed = elapsed()
    return output
}
@main enum Main {
    @MainActor static func main() {
        if CommandLine.arguments.contains("--verify-shortcuts") {
            let accessibility = AXIsProcessTrusted()
            let microphone = AVCaptureDevice.authorizationStatus(for: .audio) == .authorized
            print("Accessibility authorized: \(accessibility). Microphone authorized: \(microphone).")
            guard accessibility else { exit(2) }
            let keys = Hotkeys()
            do {
                try keys.register(Binding(), nil)
                let active = keys.enabled
                keys.clear()
                print("Session shortcut tap enabled: \(active).")
                exit(active && microphone ? 0 : 3)
            } catch {
                print("Session shortcut tap unavailable.")
                exit(4)
            }
        }
        if CommandLine.arguments.contains("--replay-stdin") {
            Task { @MainActor in
                while let line = readLine() {
                    let result: ReplayResult
                    do {
                        result = try await run(JSONDecoder().decode(Request.self, from: Data(line.utf8)))
                    } catch { result = ReplayResult(Status: "error", Error: error.localizedDescription) }
                    var data = try! JSONEncoder().encode(result)
                    data.append(10)
                    FileHandle.standardOutput.write(data)
                }
                exit(0)
            }
            RunLoop.main.run()
            return
        }
        let application = NSApplication.shared
        let delegate = Desktop()
        application.delegate = delegate
        application.setActivationPolicy(.regular)
        withExtendedLifetime(delegate) { application.run() }
    }
}
