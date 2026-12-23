import Darwin
import Foundation

public enum RPCClientError: LocalizedError, Sendable {
    case notConnected
    case socketFailed(String)
    case remoteError(code: Int, message: String)
    case decodingFailed(String)
    case connectionClosed

    public var isGuardBlocked: Bool {
        if case .remoteError(let code, _) = self {
            return code == -32002
        }
        return false
    }

    public var errorDescription: String? {
        switch self {
        case .notConnected: return "Engine RPC client is not connected."
        case .socketFailed(let msg): return "Socket error: \(msg)"
        case .remoteError(_, let msg): return msg
        case .decodingFailed(let msg): return "Decoding error: \(msg)"
        case .connectionClosed: return "Connection to tawon-engine was closed."
        }
    }
}

private struct RPCRequestEnvelope<P: Encodable>: Encodable {
    let jsonrpc = "2.0"
    let id: Int
    let method: String
    let params: P?
    let token: String
}

private struct RawRPCResponse: Decodable {
    let id: Int?
    let result: JSONValue?
    let error: RPCRemoteError?
}

private struct RPCRemoteError: Decodable {
    let code: Int
    let message: String
}

private struct TypedRPCResponse<T: Decodable>: Decodable {
    let result: T?
    let error: RPCRemoteError?
}

private struct EmptyRPCParams: Encodable, Sendable {}

/// NDJSON JSON-RPC 2.0 client communicating with `tawon-engine` over a private Unix Domain Socket.
public actor RPCClient {
    private let socketPath: String
    private let token: String
    private var fd: Int32 = -1
    private var nextID: Int = 1
    private var pending: [Int: CheckedContinuation<Data, Error>] = [:]
    private var readerTask: Task<Void, Never>?

    public init(socketPath: String, token: String) {
        self.socketPath = socketPath
        self.token = token
    }

    public func connect() throws {
        if fd >= 0 { return }

        let sock = Darwin.socket(AF_UNIX, SOCK_STREAM, 0)
        guard sock >= 0 else {
            throw RPCClientError.socketFailed("socket() failed: \(errno)")
        }

        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        let pathBytes = Array(socketPath.utf8)
        let maxLen = MemoryLayout.size(ofValue: addr.sun_path) - 1
        guard pathBytes.count <= maxLen else {
            Darwin.close(sock)
            throw RPCClientError.socketFailed("Unix socket path too long")
        }
        withUnsafeMutableBytes(of: &addr.sun_path) { buf in
            for (i, byte) in pathBytes.enumerated() {
                buf[i] = byte
            }
            buf[pathBytes.count] = 0
        }

        let res = withUnsafePointer(to: &addr) { ptr in
            ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) { sockPtr in
                Darwin.connect(sock, sockPtr, socklen_t(MemoryLayout<sockaddr_un>.size))
            }
        }
        guard res == 0 else {
            let err = errno
            Darwin.close(sock)
            throw RPCClientError.socketFailed("connect(\(socketPath)) failed: \(String(cString: strerror(err)))")
        }

        self.fd = sock
        startReader(socketFD: sock)
    }

    public func close() {
        readerTask?.cancel()
        readerTask = nil
        if fd >= 0 {
            Darwin.shutdown(fd, SHUT_RDWR)
            Darwin.close(fd)
            fd = -1
        }
        failAllPending(RPCClientError.connectionClosed)
    }

    public func call<P: Encodable & Sendable, R: Decodable & Sendable>(
        method: String,
        params: P? = nil
    ) async throws -> R {
        guard fd >= 0 else { throw RPCClientError.notConnected }

        let reqID = nextID
        nextID += 1

        let envelope = RPCRequestEnvelope(id: reqID, method: method, params: params, token: token)
        var payload = try JSONEncoder().encode(envelope)
        payload.append(0x0A) // newline

        let responseData: Data = try await withCheckedThrowingContinuation { cont in
            pending[reqID] = cont
            do {
                try writeAll(fd: self.fd, data: payload)
            } catch {
                self.pending.removeValue(forKey: reqID)
                cont.resume(throwing: error)
            }
        }

        do {
            let decoded = try JSONDecoder().decode(TypedRPCResponse<R>.self, from: responseData)
            if let err = decoded.error {
                throw RPCClientError.remoteError(code: err.code, message: err.message)
            }
            guard let result = decoded.result else {
                throw RPCClientError.decodingFailed("Missing result for \(method)")
            }
            return result
        } catch let rpcErr as RPCClientError {
            throw rpcErr
        } catch {
            throw RPCClientError.decodingFailed("\(method): \(error.localizedDescription)")
        }
    }

    public func callVoidParams<R: Decodable & Sendable>(method: String) async throws -> R {
        return try await call(method: method, params: EmptyRPCParams?.none)
    }

    private func writeAll(fd: Int32, data: Data) throws {
        try data.withUnsafeBytes { rawBuf in
            guard let base = rawBuf.baseAddress else { return }
            var remaining = rawBuf.count
            var offset = 0
            while remaining > 0 {
                let written = Darwin.write(fd, base.advanced(by: offset), remaining)
                if written < 0 {
                    if errno == EINTR { continue }
                    throw RPCClientError.socketFailed("write() failed: \(String(cString: strerror(errno)))")
                }
                remaining -= written
                offset += written
            }
        }
    }

    private func startReader(socketFD: Int32) {
        readerTask = Task.detached(priority: .userInitiated) { [weak self] in
            var buffer = Data()
            var chunk = [UInt8](repeating: 0, count: 65536)

            while !Task.isCancelled {
                let n = Darwin.read(socketFD, &chunk, chunk.count)
                if n <= 0 {
                    if n < 0 && errno == EINTR { continue }
                    await self?.failAllPending(RPCClientError.connectionClosed)
                    return
                }
                buffer.append(contentsOf: chunk[0..<n])
                while let nlIndex = buffer.firstIndex(of: 0x0A) {
                    let lineData = Data(buffer[..<nlIndex])
                    buffer.removeSubrange(...nlIndex)
                    if !lineData.isEmpty {
                        await self?.deliverLine(lineData)
                    }
                }
            }
        }
    }

    private func deliverLine(_ lineData: Data) {
        struct IDPeek: Decodable { let id: Int? }
        guard let peek = try? JSONDecoder().decode(IDPeek.self, from: lineData),
              let id = peek.id,
              let cont = pending.removeValue(forKey: id) else {
            return
        }
        cont.resume(returning: lineData)
    }

    private func failAllPending(_ error: Error) {
        let all = pending
        pending.removeAll()
        for (_, cont) in all {
            cont.resume(throwing: error)
        }
    }
}
