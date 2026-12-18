import ChromiumGoKit
import Foundation

// Command-line check runner for macOS (CLT ships neither XCTest nor Swift Testing,
// matching godeep/mac-app/Sources/GoDeepChecks).
@main
struct ChromiumGoChecks {
    static func main() async {
        do {
            try checkCodec()
            try checkDTOs()
            if ProcessInfo.processInfo.environment["UNIT"] != "1" {
                try await checkLiveEngine()
            }
            print("ALL CHROMIUMGO SWIFT CHECKS PASSED")
        } catch {
            fputs("CHECK FAILED: \(error)\n", stderr)
            exit(1)
        }
    }

    static func checkCodec() throws {
        let sample = Data(#"{"t":"call","id":1,"m":"ping"}"#.utf8)
        let frame = try UILinkCodec.encode(jsonBytes: sample)
        let len = try UILinkCodec.decodeLength([UInt8](frame.prefix(4)))
        guard len == sample.count, frame.dropFirst(4) == sample else {
            throw UILinkError.malformedFrame("round-trip mismatch")
        }
        print("[ok] UILinkCodec round-trip")
    }

    static func checkDTOs() throws {
        let json = Data(#"{"tabs":[{"id":1,"title":"New Tab","url":"chromiumgo://newtab","loading":false,"can_go_back":false,"can_go_forward":false,"scroll_y":0,"doc_height":600}],"active_tab_id":1,"cursor":"default","viewport_w":1200,"viewport_h":760,"scale":2}"#.utf8)
        let st = try JSONDecoder().decode(BrowserState.self, from: json)
        guard st.tabs.count == 1, st.activeTab?.title == "New Tab", st.scale == 2 else {
            throw UILinkError.malformedFrame("BrowserState decode mismatch")
        }
        print("[ok] Protocol DTO decoding")
    }

    static func checkLiveEngine() async throws {
        let client = try UILinkClient.launch(initialURL: "chromiumgo://about", width: 800, height: 600, scale: 2.0)
        defer { client.close() }
        let hello = try await client.hello(name: "chromiumgo-checks", version: "0.2.0")
        guard hello.proto == UILinkProto.version, hello.name == "chromiumgo" else {
            throw UILinkError.malformedFrame("unexpected hello \(hello)")
        }
        let ping: PingResult = try await client.call(method: HostMethod.ping)
        guard ping.ok else { throw UILinkError.malformedFrame("ping not ok") }

        let tab: TabResult = try await client.call(method: HostMethod.tabNew, params: TabNewParams(url: "chromiumgo://history", activate: true))
        guard tab.tabID >= 2 else { throw UILinkError.malformedFrame("expected tab 2") }

        let _: OKResult = try await client.call(method: HostMethod.tabClose, params: TabIDParams(tabID: tab.tabID))
        let reopened: TabResult = try await client.call(method: HostMethod.tabReopen)
        guard reopened.tabID >= 3 else { throw UILinkError.malformedFrame("expected reopened tab") }

        let dup: TabResult = try await client.call(method: HostMethod.tabDuplicate, params: TabIDParams(tabID: reopened.tabID))
        guard dup.tabID > reopened.tabID else { throw UILinkError.malformedFrame("expected duplicated tab") }

        let zIn: ZoomResult = try await client.call(method: HostMethod.zoomIn)
        guard zIn.zoom > 1.0 else { throw UILinkError.malformedFrame("expected zoom > 1.0, got \(zIn.zoom)") }
        let zReset: ZoomResult = try await client.call(method: HostMethod.zoomReset)
        guard abs(zReset.zoom - 1.0) < 0.001 else { throw UILinkError.malformedFrame("expected zoom 1.0, got \(zReset.zoom)") }

        let sugs: SuggestResult = try await client.call(method: HostMethod.omniboxSuggest, params: SuggestParams(query: "meet.google.com"))
        guard !sugs.suggestions.isEmpty else { throw UILinkError.malformedFrame("expected omnibox suggestions") }
        print("[ok] Live chromiumgo-engine over AF_UNIX socketpair (hello, ping, tabs, reopen, duplicate, zoom, omnibox)")
    }
}
