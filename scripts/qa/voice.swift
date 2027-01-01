import AVFoundation
import Foundation

// A line-oriented PCM source. The synthesizer renders into buffers only.
struct Request: Decodable {
    let text: String
    let voice: String
    let rate: Float
}
let synth = AVSpeechSynthesizer()
let voices = AVSpeechSynthesisVoice.speechVoices()
while let line = readLine() {
    guard let data = line.data(using: .utf8),
          let req = try? JSONDecoder().decode(Request.self, from: data),
          let v = voices.first(where: { $0.name.caseInsensitiveCompare(req.voice) == .orderedSame }) else {
        print("ERROR")
        fflush(stdout)
        continue
    }
    let speech = AVSpeechUtterance(string: req.text)
    speech.voice = v
    speech.rate = req.rate
    let done = DispatchSemaphore(value: 0)
    var pcm = Data()
    let output = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000, channels: 1, interleaved: false)!
    var converter: AVAudioConverter?
    synth.write(speech) { value in
        guard let buffer = value as? AVAudioPCMBuffer, buffer.frameLength > 0 else {
            done.signal()
            return
        }
        if converter == nil { converter = AVAudioConverter(from: buffer.format, to: output) }
        let capacity = AVAudioFrameCount(Double(buffer.frameLength) * 16000 / buffer.format.sampleRate + 256)
        guard let target = AVAudioPCMBuffer(pcmFormat: output, frameCapacity: capacity) else {return}
        var consumed = false
        var err: NSError?
        converter?.convert(to: target, error: &err) { _, status in
            if consumed {status.pointee = .noDataNow; return nil}
            consumed = true
            status.pointee = .haveData
            return buffer
        }
        if err == nil, let samples = target.int16ChannelData {
            pcm.append(Data(bytes: samples[0], count: 2 * Int(target.frameLength)))
        }
    }
    let until = Date().addingTimeInterval(25)
    while done.wait(timeout: .now()) != .success {
        if Date() > until {exit(2)}
        RunLoop.current.run(until: Date().addingTimeInterval(0.005))
    }
    print(pcm.isEmpty ? "ERROR" : pcm.base64EncodedString())
    fflush(stdout)
}
