import Foundation
import Security

/// Spawns and supervises the bundled `tawon-engine` Go sidecar process over a private Unix socket.
public actor EngineProcessManager {
    private var process: Process?
    private var client: RPCClient?
    private var socketPath: String?
    private var sessionToken: String?

    public init() {}

    public func start() async throws -> RPCClient {
        if let existing = client {
            return existing
        }

        let engineURL = try resolveEngineBinary()
        let token = generateToken()
        let sockPath = "/tmp/tawon-\(ProcessInfo.processInfo.processIdentifier)-\(UUID().uuidString.prefix(6)).sock"

        let dataDir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
            .appendingPathComponent("Tawon", isDirectory: true)
        try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)

        let proc = Process()
        proc.executableURL = engineURL
        proc.arguments = [
            "--socket", sockPath,
            "--data-dir", dataDir.path,
            "--token", token
        ]
        proc.standardError = FileHandle.standardError

        try proc.run()
        self.process = proc
        self.socketPath = sockPath
        self.sessionToken = token

        // Wait up to 3 seconds for the Unix socket to become ready.
        let rpc = RPCClient(socketPath: sockPath, token: token)
        var lastErr: Error?
        for _ in 0..<60 {
            if !proc.isRunning {
                throw RPCClientError.socketFailed("tawon-engine exited prematurely with status \(proc.terminationStatus)")
            }
            do {
                try await rpc.connect()
                self.client = rpc
                return rpc
            } catch {
                lastErr = error
                try await Task.sleep(for: .milliseconds(50))
            }
        }
        proc.terminate()
        throw lastErr ?? RPCClientError.socketFailed("Timed out waiting for tawon-engine")
    }

    public func stop() async {
        if let rpc = client {
            await rpc.close()
            client = nil
        }
        if let proc = process, proc.isRunning {
            proc.terminate()
            proc.waitUntilExit()
        }
        process = nil
        if let sock = socketPath {
            try? FileManager.default.removeItem(atPath: sock)
            socketPath = nil
        }
    }

    private func resolveEngineBinary() throws -> URL {
        let fm = FileManager.default
        var candidates: [URL] = []

        if let resURL = Bundle.main.resourceURL {
            candidates.append(resURL.appendingPathComponent("tawon-engine"))
        }
        let cwd = URL(fileURLWithPath: fm.currentDirectoryPath)
        candidates.append(cwd.appendingPathComponent("build/tawon-engine"))
        candidates.append(cwd.deletingLastPathComponent().appendingPathComponent("build/tawon-engine"))

        let execDir = Bundle.main.executableURL?.deletingLastPathComponent()
        if let execDir {
            candidates.append(execDir.appendingPathComponent("tawon-engine"))
            candidates.append(execDir.deletingLastPathComponent().appendingPathComponent("Resources/tawon-engine"))
        }

        for url in candidates where fm.isExecutableFile(atPath: url.path) {
            return url
        }
        throw RPCClientError.socketFailed(
            "Could not find tawon-engine binary. Run `make build-engine` first."
        )
    }

    private func generateToken() -> String {
        var bytes = [UInt8](repeating: 0, count: 32)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        return bytes.map { String(format: "%02x", $0) }.joined()
    }
}
