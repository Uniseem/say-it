import AppKit
import CryptoKit
import Security

struct DesktopRelease: Decodable {
    struct Asset: Decodable {
        let name: String
        let digest: String?
        let size: Int64
        let state: String
    }
    let tag_name: String
    let draft, prerelease: Bool
    let assets: [Asset]
    static let package = "Say-It-macOS-arm64.zip"
    static let latest = URL(string:"https://api.github.com/repos/Uniseem/say-it/releases/latest")!
    static let page = URL(string:"https://github.com/Uniseem/say-it/releases/latest")!

    static func version(_ value: String) -> [Int]? {
        let parts = value.split(separator:".",omittingEmptySubsequences:false)
        guard parts.count==3, parts.allSatisfy({ !$0.isEmpty && $0.count<=9 &&
            ($0.count==1 || $0.first != "0") && $0.allSatisfy { $0.isASCII && $0.isNumber } }) else { return nil }
        return parts.compactMap { Int($0) }
    }
    func candidate(after current: String) -> Asset? {
        guard !draft, !prerelease, tag_name.first=="v",
              let next=Self.version(String(tag_name.dropFirst())), let local=Self.version(current),
              local.lexicographicallyPrecedes(next),
              let file=assets.first(where: { $0.name==Self.package && $0.state=="uploaded" }),
              (1...1_073_741_824).contains(file.size),
              let digest=file.digest, digest.range(of:"^sha256:[0-9a-f]{64}$",options:.regularExpression) != nil
        else { return nil }
        return file
    }
    static func verify(_ path: URL, _ file: Asset) throws {
        let input=try FileHandle(forReadingFrom:path)
        defer { try? input.close() }
        guard try input.seekToEnd() == UInt64(file.size) else { throw UpdateError.invalid }
        try input.seek(toOffset:0)
        var hash=SHA256()
        while let bytes=try input.read(upToCount:1<<20), !bytes.isEmpty {
            try Task.checkCancellation()
            hash.update(data:bytes)
        }
        let hex=hash.finalize().map { String(format:"%02x",$0) }.joined()
        guard file.digest=="sha256:"+hex else { throw UpdateError.invalid }
    }
    static func checkSignature(_ candidate:URL, installed:URL, version:String) throws {
        var source: SecStaticCode?, target: SecStaticCode?, requirement: SecRequirement?
        let flags=SecCSFlags()
        guard let info=Bundle(url:candidate), info.bundleIdentifier=="cc.uniseem.sayit",
              info.object(forInfoDictionaryKey:"CFBundleShortVersionString") as? String == version,
              SecStaticCodeCreateWithPath(installed as CFURL,flags,&source)==errSecSuccess,
              let source, SecCodeCopyDesignatedRequirement(source,flags,&requirement)==errSecSuccess,
              let requirement, SecStaticCodeCreateWithPath(candidate as CFURL,flags,&target)==errSecSuccess,
              let target, SecStaticCodeCheckValidity(target,SecCSFlags(rawValue:kSecCSCheckNestedCode),requirement)==errSecSuccess
        else { throw UpdateError.invalid }
    }
    static func stage(_ archive:URL, asset:Asset, in directory:URL, installed:URL, version:String) async throws -> URL {
        try verify(archive,asset)
        let ditto=Process()
        ditto.executableURL=URL(fileURLWithPath:"/usr/bin/ditto")
        ditto.arguments=["-x","-k",archive.path,directory.path]
        try ditto.run()
        ditto.waitUntilExit()
        guard ditto.terminationStatus==0 else {throw UpdateError.invalid}
        let app=directory.appendingPathComponent("Say It.app")
        try checkSignature(app,installed:installed,version:version)
        return app
    }
    // The old bundle stays on the same volume until the replacement launches.
    static func swap(_ installed: URL,_ candidate: URL) throws {
        guard renamex_np(installed.path,candidate.path,UInt32(RENAME_SWAP))==0 else { throw UpdateError.install }
    }
}

private enum UpdateError: Error { case invalid, install }

private final class ProgressDelegate: NSObject, URLSessionDownloadDelegate, @unchecked Sendable {
    let changed: @Sendable (Int)->Void
    let size: Int64
    init(_ size:Int64, changed:@escaping @Sendable (Int)->Void) {
        self.size=size
        self.changed=changed
    }
    func urlSession(_ session:URLSession,downloadTask:URLSessionDownloadTask,didFinishDownloadingTo location:URL) {}
    func urlSession(_ session:URLSession,downloadTask:URLSessionDownloadTask,didWriteData bytesWritten:Int64,
                    totalBytesWritten:Int64,totalBytesExpectedToWrite:Int64) {
        if totalBytesWritten>size { downloadTask.cancel();return }
        changed(Int(totalBytesWritten*100/size))
    }
}

@MainActor final class DesktopUpdates: ObservableObject {
    @Published var release: DesktopRelease?
    @Published var progress: Int?
    @Published var installing=false
    @Published var failed=false
    private var download: Task<Void,Never>?
    private let session=URLSession(configuration:.ephemeral)
    private let current=Bundle.main.object(forInfoDictionaryKey:"CFBundleShortVersionString") as? String ?? ""

    func monitor() async {
        #if arch(arm64)
        while !Task.isCancelled {
            var delay: UInt64 = 3600
            do {
                var request=URLRequest(url:DesktopRelease.latest,timeoutInterval:15)
                request.setValue("Say-It-macOS",forHTTPHeaderField:"User-Agent")
                let (data,response)=try await session.data(for:request)
                guard (response as? HTTPURLResponse)?.statusCode==200 else {throw UpdateError.invalid}
                let latest=try JSONDecoder().decode(DesktopRelease.self,from:data)
                if download==nil {release=latest.candidate(after:current)==nil ? nil : latest}
                delay=86400
            } catch {}
            try? await Task.sleep(nanoseconds:delay*1_000_000_000)
        }
        #endif
    }
    func action(_ model:Model) {
        if let download {if !installing {download.cancel()};return}
        guard let release,let file=release.candidate(after:current) else{return}
        guard model.speech==nil && !model.busy && model.draft==model.settings.Preferences else {
            model.message="请先结束听写并保存设置。";return
        }
        guard model.alert("更新到 \(release.tag_name)？","下载并验证安装包后，Say It 会自动重新启动。","下载并更新") else {return}
        failed=false
        progress=0
        download=Task {
            defer {download=nil;progress=nil;installing=false}
            let fm=FileManager.default, installed=Bundle.main.bundleURL
            do {
                let source=URL(string:"https://github.com/Uniseem/say-it/releases/download/\(release.tag_name)/\(DesktopRelease.package)")!
                let observer=ProgressDelegate(file.size) { [weak self] n in
                    Task { @MainActor in if self?.download != nil && self?.progress != n {self?.progress=n} }
                }
                let (archive,response)=try await session.download(from:source,delegate:observer)
                defer {try? fm.removeItem(at:archive)}
                guard (response as? HTTPURLResponse)?.statusCode==200 else {throw UpdateError.invalid}
                let folder=try fm.url(for:.itemReplacementDirectory,in:.userDomainMask,appropriateFor:installed,create:true)
                var cleanup=true
                defer {if cleanup {try? fm.removeItem(at:folder)}}
                let app=try await DesktopRelease.stage(archive,asset:file,in:folder,installed:installed,
                                                       version:String(release.tag_name.dropFirst()))
                try Task.checkCancellation()
                guard model.speech==nil && !model.busy && model.draft==model.settings.Preferences else {
                    model.message="听写或设置同步尚未结束，请稍后再更新。";return
                }
                installing=true
                try DesktopRelease.swap(installed,app)
                let options=NSWorkspace.OpenConfiguration()
                options.createsNewApplicationInstance=true
                do {
                    _ = try await NSWorkspace.shared.openApplication(at:installed,configuration:options)
                } catch {
                    do { try DesktopRelease.swap(installed,app) }
                    catch {cleanup=false}
                    throw UpdateError.install
                }
                NSApp.terminate(nil)
            } catch {
                guard !Task.isCancelled else {return}
                failed=true
                model.message="未完成更新。请重试，或从 GitHub 发行页手动安装。"
            }
        }
    }
}
