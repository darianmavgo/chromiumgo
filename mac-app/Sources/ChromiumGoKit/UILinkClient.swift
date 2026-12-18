import Foundation
#if os(macOS)
import Darwin
#endif

public enum UILinkError: Error, LocalizedError, Sendable {
    case engineNotFound
    case socketpairFailed(Int32)
    case spawnFailed(Int32)
    case closed
    case frameTooLarge(Int)
    case remote(String)
    case malformedFrame(String)

    public var errorDescription: String? {
        switch self {
        case .engineNotFound:
            return "chromiumgo-engine binary not found beside ChromiumGo.app, in bin/darwin-*, or in $PATH. Run `make macos` or set CHROMIUMGO_ENGINE."
        case .socketpairFailed(let rc):
            return "socketpair(AF_UNIX) failed: \(String(cString: strerror(rc)))"
        case .spawnFailed(let rc):
            return "posix_spawn chromiumgo-engine failed: \(String(cString: strerror(rc)))"
        case .closed:
            return "UILink connection closed"
        case .frameTooLarge(let n):
            return "UILink frame too large: \(n) bytes"
        case .remote(let msg):
            return "engine error: \(msg)"
        case .malformedFrame(let msg):
            return "malformed UILink frame: \(msg)"
        }
    }
}

/// Wire frame codec matching Go's ipc/uilink.WriteFrame / ReadFrame:
/// `[uint32 BE length][JSON Msg]`.
public enum UILinkCodec {
    public static func encode(jsonBytes: Data) throws -> Data {
        guard jsonBytes.count <= UILinkProto.maxFrame else {
            throw UILinkError.frameTooLarge(jsonBytes.count)
        }
        var out = Data(capacity: 4 + jsonBytes.count)
        let n = UInt32(jsonBytes.count)
        out.append(contentsOf: [
            UInt8((n >> 24) & 0xff),
            UInt8((n >> 16) & 0xff),
            UInt8((n >> 8) & 0xff),
            UInt8(n & 0xff),
        ])
        out.append(jsonBytes)
        return out
    }

    public static func decodeLength(_ header: [UInt8]) throws -> Int {
        guard header.count == 4 else { throw UILinkError.malformedFrame("short header") }
        let n = (UInt32(header[0]) << 24) | (UInt32(header[1]) << 16) | (UInt32(header[2]) << 8) | UInt32(header[3])
        let len = Int(n)
        guard len <= UILinkProto.maxFrame else { throw UILinkError.frameTooLarge(len) }
        return len
    }
}

/// Raw JSON envelope matching Go's ipc/uilink.Msg.
private struct WireMsg: Codable {
    var t: String
    var id: UInt64?
    var m: String?
    var p: AnyRawJSON?
    var r: AnyRawJSON?
    var e: String?
}

/// Preserves raw JSON bytes inside WireMsg without double-encoding.
struct AnyRawJSON: Codable, Sendable {
    let data: Data

    init(_ data: Data) { self.data = data }

    init(from decoder: Decoder) throws {
        // Re-encode decoded JSON fragment back into raw Data via JSONSerialization fallback.
        let container = try decoder.singleValueContainer()
        let val = try container.decode(JSONBox.self)
        self.data = try JSONEncoder().encode(val)
    }

    func encode(to encoder: Encoder) throws {
        let obj = try JSONDecoder().decode(JSONBox.self, from: data)
        var container = encoder.singleValueContainer()
        try container.encode(obj)
    }
}

private indirect enum JSONBox: Codable, Sendable {
    case null
    case bool(Bool)
    case int(Int64)
    case double(Double)
    case string(String)
    case array([JSONBox])
    case object([String: JSONBox])

    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let i = try? c.decode(Int64.self) { self = .int(i) }
        else if let d = try? c.decode(Double.self) { self = .double(d) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else if let a = try? c.decode([JSONBox].self) { self = .array(a) }
        else if let o = try? c.decode([String: JSONBox].self) { self = .object(o) }
        else { throw DecodingError.dataCorruptedError(in: c, debugDescription: "Unsupported JSON value") }
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let b): try c.encode(b)
        case .int(let i): try c.encode(i)
        case .double(let d): try c.encode(d)
        case .string(let s): try c.encode(s)
        case .array(let a): try c.encode(a)
        case .object(let o): try c.encode(o)
        }
    }
}

/// Manages a private AF_UNIX socketpair connection to a child `chromiumgo-engine`
/// Go process, following godeep's UILink rules:
///   1. UI owns engine lifetime (closing socketpair -> EOF -> engine exits).
///   2. Only child holds fd 3 (POSIX_SPAWN_CLOEXEC_DEFAULT; child fd closed in parent).
///   3. SO_NOSIGPIPE set on parent end so dead-engine writes return EPIPE instead of SIGPIPE.
///   4. Dedicated reader thread dispatches replies and unsolicited id-0 notices.
public final class UILinkClient: @unchecked Sendable {
    private let fd: Int32
    private let childPID: pid_t
    private let writeLock = NSLock()
    private let stateLock = NSLock()
    private var nextID: UInt64 = 0
    private var pending: [UInt64: CheckedContinuation<Data, Error>] = [:]
    private var closed = false

    public var onNotice: (@Sendable (String, Data) -> Void)?
    public var onDisconnect: (@Sendable () -> Void)?

    public static func locateEngine(environment: [String: String] = ProcessInfo.processInfo.environment) -> String? {
        let fm = FileManager.default
        if let override = environment["CHROMIUMGO_ENGINE"], !override.isEmpty, fm.isExecutableFile(atPath: override) {
            return override
        }
        // Inside ChromiumGo.app/Contents/Helpers/chromiumgo-engine (godeep convention).
        let helper = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/chromiumgo-engine").path
        if fm.isExecutableFile(atPath: helper) { return helper }
        #if arch(arm64)
        let arch = "arm64"
        #else
        let arch = "amd64"
        #endif
        var dir = URL(fileURLWithPath: CommandLine.arguments.first ?? ".").deletingLastPathComponent()
        for _ in 0..<7 {
            let cand = dir.appendingPathComponent("bin/darwin-\(arch)/chromiumgo-engine").path
            if fm.isExecutableFile(atPath: cand) { return cand }
            let local = dir.appendingPathComponent("chromiumgo-engine").path
            if fm.isExecutableFile(atPath: local) { return local }
            dir = dir.deletingLastPathComponent()
        }
        for p in (environment["PATH"] ?? "/usr/local/bin:/opt/homebrew/bin").split(separator: ":") {
            let cand = "\(p)/chromiumgo-engine"
            if fm.isExecutableFile(atPath: cand) { return cand }
        }
        return nil
    }

    /// Launches `chromiumgo-engine` connected via an inherited AF_UNIX socketpair (fd 3).
    public static func launch(
        enginePath: String? = nil,
        initialURL: String = "",
        width: Int = 1200,
        height: Int = 760,
        scale: Double = 2.0,
        profileDir: String? = nil,
        onNotice: (@Sendable (String, Data) -> Void)? = nil,
        onDisconnect: (@Sendable () -> Void)? = nil
    ) throws -> UILinkClient {
        guard let exe = enginePath ?? locateEngine() else {
            throw UILinkError.engineNotFound
        }

        var fds: [Int32] = [-1, -1]
        guard socketpair(AF_UNIX, SOCK_STREAM, 0, &fds) == 0 else {
            throw UILinkError.socketpairFailed(errno)
        }
        let uiFD = fds[0]
        let childFD = fds[1]

        // Rule 2 & Rule 10: parent end is CLOEXEC + SO_NOSIGPIPE.
        _ = fcntl(uiFD, F_SETFD, FD_CLOEXEC)
        #if os(macOS)
        var one: Int32 = 1
        setsockopt(uiFD, SOL_SOCKET, SO_NOSIGPIPE, &one, socklen_t(MemoryLayout<Int32>.size))
        #endif

        var fa: posix_spawn_file_actions_t? = nil
        posix_spawn_file_actions_init(&fa)
        defer { posix_spawn_file_actions_destroy(&fa) }
        // Inherit childFD as fd 3 inside chromiumgo-engine.
        posix_spawn_file_actions_adddup2(&fa, childFD, 3)

        var attr: posix_spawnattr_t? = nil
        posix_spawnattr_init(&attr)
        defer { posix_spawnattr_destroy(&attr) }
        #if os(macOS)
        posix_spawnattr_setflags(&attr, Int16(POSIX_SPAWN_CLOEXEC_DEFAULT))
        #endif

        var args = [exe, "--ui-fd", "3", "--width", "\(width)", "--height", "\(height)", "--scale", String(format: "%.2f", scale)]
        if !initialURL.isEmpty { args += ["--url", initialURL] }
        if let prof = profileDir, !prof.isEmpty { args += ["--profile", prof] }

        let env = ProcessInfo.processInfo.environment.map { "\($0.key)=\($0.value)" }
        var cargs = args.map { strdup($0) } + [nil]
        var cenv = env.map { strdup($0) } + [nil]
        defer {
            cargs.forEach { if let p = $0 { free(p) } }
            cenv.forEach { if let p = $0 { free(p) } }
        }

        var pid: pid_t = 0
        let rc = posix_spawn(&pid, exe, &fa, &attr, &cargs, &cenv)
        // Rule 2: close child's end in parent immediately after spawn.
        Darwin.close(childFD)
        guard rc == 0 else {
            Darwin.close(uiFD)
            throw UILinkError.spawnFailed(rc)
        }

        let client = UILinkClient(fd: uiFD, childPID: pid, onNotice: onNotice, onDisconnect: onDisconnect)
        client.startReader()
        return client
    }

    private init(fd: Int32, childPID: pid_t, onNotice: (@Sendable (String, Data) -> Void)?, onDisconnect: (@Sendable () -> Void)?) {
        self.fd = fd
        self.childPID = childPID
        self.onNotice = onNotice
        self.onDisconnect = onDisconnect
    }

    deinit {
        close()
    }

    private func startReader() {
        Thread.detachNewThread { [weak self] in
            self?.readLoop()
        }
    }

    public func hello(name: String = "chromiumgo-mac", version: String = "0.2.0") async throws -> HelloPayload {
        try await call(method: HostMethod.hello, params: HelloPayload(proto: UILinkProto.version, name: name, version: version))
    }

    public func call<P: Encodable & Sendable, R: Decodable & Sendable>(method: String, params: P) async throws -> R {
        let paramData = try JSONEncoder().encode(params)
        let raw = try await callRaw(method: method, paramsData: paramData)
        return try JSONDecoder().decode(R.self, from: raw)
    }

    public func call<R: Decodable & Sendable>(method: String) async throws -> R {
        let raw = try await callRaw(method: method, paramsData: nil)
        return try JSONDecoder().decode(R.self, from: raw)
    }

    private func callRaw(method: String, paramsData: Data?) async throws -> Data {
        let id: UInt64 = try stateLock.withLock {
            if closed { throw UILinkError.closed }
            nextID += 1
            return nextID
        }
        let msg = WireMsg(t: "call", id: id, m: method, p: paramsData.map { AnyRawJSON($0) }, r: nil, e: nil)
        let encoded = try UILinkCodec.encode(jsonBytes: JSONEncoder().encode(msg))

        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { cont in
                let shouldWrite: Bool = stateLock.withLock {
                    if closed {
                        cont.resume(throwing: UILinkError.closed)
                        return false
                    }
                    pending[id] = cont
                    return true
                }
                guard shouldWrite else { return }
                do {
                    try writeAll(encoded)
                } catch {
                    let removed = stateLock.withLock { pending.removeValue(forKey: id) }
                    removed?.resume(throwing: error)
                }
            }
        } onCancel: {
            let cancelMsg = WireMsg(t: "cancel", id: id, m: nil, p: nil, r: nil, e: nil)
            if let data = try? JSONEncoder().encode(cancelMsg),
               let frame = try? UILinkCodec.encode(jsonBytes: data) {
                try? self.writeAll(frame)
            }
        }
    }

    /// Closes the UI's end of the socketpair, delivering EOF so chromiumgo-engine exits cleanly.
    public func close() {
        let (didClose, toFail): (Bool, [CheckedContinuation<Data, Error>]) = stateLock.withLock {
            if closed { return (false, []) }
            closed = true
            let vals = Array(pending.values)
            pending.removeAll()
            return (true, vals)
        }
        guard didClose else { return }
        Darwin.close(fd)
        for cont in toFail {
            cont.resume(throwing: UILinkError.closed)
        }
        if childPID > 0 {
            let pid = childPID
            Thread.detachNewThread {
                var status: Int32 = 0
                waitpid(pid, &status, 0)
            }
        }
    }

    private func writeAll(_ data: Data) throws {
        try writeLock.withLock {
            try data.withUnsafeBytes { rawBuf in
                guard let base = rawBuf.baseAddress else { return }
                var written = 0
                while written < data.count {
                    let n = Darwin.write(fd, base.advanced(by: written), data.count - written)
                    if n < 0 {
                        if errno == EINTR { continue }
                        throw UILinkError.closed
                    }
                    if n == 0 { throw UILinkError.closed }
                    written += n
                }
            }
        }
    }

    private func readExact(_ count: Int) -> Data? {
        var buf = Data(count: count)
        var offset = 0
        let ok = buf.withUnsafeMutableBytes { rawBuf -> Bool in
            guard let base = rawBuf.baseAddress else { return false }
            while offset < count {
                let n = Darwin.read(fd, base.advanced(by: offset), count - offset)
                if n < 0 {
                    if errno == EINTR { continue }
                    return false
                }
                if n == 0 { return false }
                offset += n
            }
            return true
        }
        return ok ? buf : nil
    }

    private func readLoop() {
        let decoder = JSONDecoder()
        while true {
            guard let hdr = readExact(4) else { break }
            guard let len = try? UILinkCodec.decodeLength([UInt8](hdr)), len > 0 else { break }
            guard let payload = readExact(len) else { break }
            guard let msg = try? decoder.decode(WireMsg.self, from: payload) else { continue }

            let id = msg.id ?? 0
            if msg.t == "event" && id == 0 {
                if let method = msg.m {
                    onNotice?(method, msg.p?.data ?? Data())
                }
                continue
            }
            if msg.t == "reply" && id > 0 {
                let cont = stateLock.withLock { pending.removeValue(forKey: id) }
                if let cont {
                    if let errStr = msg.e, !errStr.isEmpty {
                        cont.resume(throwing: UILinkError.remote(errStr))
                    } else {
                        cont.resume(returning: msg.r?.data ?? Data("{}".utf8))
                    }
                }
            }
        }
        close()
        onDisconnect?()
    }
}
