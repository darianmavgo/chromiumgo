import Foundation

/// Protocol version matching Go's ipc/uilink.Proto (and godeep/pkg/uilink).
public enum UILinkProto {
    public static let version = 1
    public static let maxFrame = 16 << 20
}

/// Method names matching Go's ipc/host/protocol.go.
public enum HostMethod {
    public static let hello = "hello"
    public static let ping = "ping"
    public static let stateGet = "state.get"
    public static let tabNew = "tab.new"
    public static let tabClose = "tab.close"
    public static let tabReopen = "tab.reopen"
    public static let tabDuplicate = "tab.duplicate"
    public static let tabSelect = "tab.select"
    public static let tabSelectIndex = "tab.select_index"
    public static let tabNext = "tab.next"
    public static let tabPrev = "tab.prev"
    public static let zoomIn = "zoom.in"
    public static let zoomOut = "zoom.out"
    public static let zoomReset = "zoom.reset"
    public static let navGo = "nav.go"
    public static let navBack = "nav.back"
    public static let navForward = "nav.forward"
    public static let navReload = "nav.reload"
    public static let navStop = "nav.stop"
    public static let omniboxSuggest = "omnibox.suggest"
    public static let viewportResize = "viewport.resize"
    public static let inputClick = "input.click"
    public static let inputHover = "input.hover"
    public static let inputScroll = "input.scroll"
    public static let inputKey = "input.key"
    public static let inputPaste = "input.paste"
    public static let frameSnapshot = "frame.snapshot"
    public static let devToolsGet = "devtools.get"
    public static let devToolsEval = "devtools.eval"
    public static let devToolsDOM = "devtools.dom"
    public static let devToolsClear = "devtools.clear"
    public static let devToolsReport = "devtools.report"
    public static let findQuery = "find.query"
    public static let bookmarkToggle = "bookmark.toggle"
    public static let autofillSuggest = "autofill.suggest"
    public static let autofillApply = "autofill.apply"
    public static let pageCopyText = "page.copy_text"
    public static let toggleDark = "prefs.toggle_dark"
    public static let toggleReader = "prefs.toggle_reader"
    public static let toggleAdBlock = "prefs.toggle_adblock"
    public static let setUserAgent = "prefs.set_user_agent"
    public static let engineShutdown = "engine.shutdown"
}

/// Unsolicited id-0 notice names matching Go's ipc/host/protocol.go.
public enum HostNotice {
    public static let state = "state"
    public static let frame = "frame"
}

public struct HelloPayload: Codable, Sendable, Equatable {
    public var proto: Int
    public var name: String
    public var version: String?

    public init(proto: Int = UILinkProto.version, name: String, version: String? = nil) {
        self.proto = proto
        self.name = name
        self.version = version
    }
}

public struct OKResult: Codable, Sendable, Equatable {
    public var ok: Bool
}

public struct PingResult: Codable, Sendable, Equatable {
    public var ok: Bool
    public var engine: String
    public var version: String
}

public struct TabInfo: Codable, Sendable, Equatable, Identifiable {
    public var id: Int
    public var title: String
    public var url: String
    public var loading: Bool
    public var canGoBack: Bool
    public var canGoForward: Bool
    public var scrollY: Double
    public var docHeight: Double
    public var devToolsRev: UInt64?
    public var consoleErrors: Int?
    public var networkErrors: Int?

    enum CodingKeys: String, CodingKey {
        case id, title, url, loading
        case canGoBack = "can_go_back"
        case canGoForward = "can_go_forward"
        case scrollY = "scroll_y"
        case docHeight = "doc_height"
        case devToolsRev = "devtools_rev"
        case consoleErrors = "console_errors"
        case networkErrors = "network_errors"
    }
}

public struct BrowserState: Codable, Sendable, Equatable {
    public var tabs: [TabInfo]
    public var activeTabID: Int
    public var hoverURL: String?
    public var cursor: String
    public var viewportW: Int
    public var viewportH: Int
    public var scale: Double
    public var zoom: Double?
    public var buildCommit: String?
    public var isBookmarked: Bool?
    public var darkMode: Bool?
    public var readerMode: Bool?
    public var adBlock: Bool?
    public var blockedCount: Int64?
    public var userAgent: String?
    public var bookmarks: [BookmarkItem]?

    enum CodingKeys: String, CodingKey {
        case tabs
        case activeTabID = "active_tab_id"
        case hoverURL = "hover_url"
        case cursor
        case viewportW = "viewport_w"
        case viewportH = "viewport_h"
        case scale
        case zoom
        case buildCommit = "build_commit"
        case isBookmarked = "is_bookmarked"
        case darkMode = "dark_mode"
        case readerMode = "reader_mode"
        case adBlock = "ad_block"
        case blockedCount = "blocked_count"
        case userAgent = "user_agent"
        case bookmarks
    }

    public var activeTab: TabInfo? {
        tabs.first(where: { $0.id == activeTabID })
    }
}

public struct FrameNotice: Codable, Sendable, Equatable {
    public var seq: UInt64
    public var tabID: Int
    public var width: Int
    public var height: Int
    public var stride: Int
    public var scale: Double
    public var format: String
    public var path: String

    enum CodingKeys: String, CodingKey {
        case seq
        case tabID = "tab_id"
        case width, height, stride, scale, format, path
    }
}

public struct OmniboxSuggestion: Codable, Sendable, Equatable, Identifiable {
    public var kind: String
    public var title: String
    public var url: String
    public var input: String
    public var tabID: Int?

    public var id: String { "\(kind):\(url):\(tabID ?? 0)" }

    enum CodingKeys: String, CodingKey {
        case kind, title, url, input
        case tabID = "tab_id"
    }
}

public struct SuggestResult: Codable, Sendable, Equatable {
    public var suggestions: [OmniboxSuggestion]
}

public struct TabResult: Codable, Sendable, Equatable {
    public var tabID: Int

    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
    }
}

public struct ZoomResult: Codable, Sendable, Equatable {
    public var zoom: Double
}

public struct HoverResult: Codable, Sendable, Equatable {
    public var linkURL: String?
    public var cursor: String

    enum CodingKeys: String, CodingKey {
        case linkURL = "link_url"
        case cursor
    }
}

public struct TabNewParams: Codable, Sendable {
    public var url: String?
    public var activate: Bool?
    public init(url: String? = nil, activate: Bool? = true) {
        self.url = url
        self.activate = activate
    }
}

public struct TabIDParams: Codable, Sendable {
    public var tabID: Int
    enum CodingKeys: String, CodingKey { case tabID = "tab_id" }
    public init(tabID: Int = 0) { self.tabID = tabID }
}

public struct TabIndexParams: Codable, Sendable {
    public var index: Int
    public init(index: Int) { self.index = index }
}

public struct NavParams: Codable, Sendable {
    public var tabID: Int
    public var input: String
    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
        case input
    }
    public init(tabID: Int = 0, input: String) {
        self.tabID = tabID
        self.input = input
    }
}

public struct SuggestParams: Codable, Sendable {
    public var query: String
    public init(query: String) { self.query = query }
}

public struct ResizeParams: Codable, Sendable {
    public var width: Int
    public var height: Int
    public var scale: Double
    public init(width: Int, height: Int, scale: Double) {
        self.width = width
        self.height = height
        self.scale = scale
    }
}

public struct ClickParams: Codable, Sendable {
    public var x: Double
    public var y: Double
    public var button: Int
    public var openInNewTab: Bool
    enum CodingKeys: String, CodingKey {
        case x, y, button
        case openInNewTab = "open_in_new_tab"
    }
    public init(x: Double, y: Double, button: Int = 1, openInNewTab: Bool = false) {
        self.x = x
        self.y = y
        self.button = button
        self.openInNewTab = openInNewTab
    }
}

public struct HoverParams: Codable, Sendable {
    public var x: Double
    public var y: Double
    public init(x: Double, y: Double) { self.x = x; self.y = y }
}

public struct ScrollParams: Codable, Sendable {
    public var dx: Double
    public var dy: Double
    public init(dx: Double = 0, dy: Double) { self.dx = dx; self.dy = dy }
}

public struct KeyParams: Codable, Sendable {
    public var rune: String?
    public var name: String?
    public var ctrl: Bool
    public var alt: Bool
    public var shift: Bool
    public var meta: Bool
    public init(rune: String? = nil, name: String? = nil, ctrl: Bool = false, alt: Bool = false, shift: Bool = false, meta: Bool = false) {
        self.rune = rune
        self.name = name
        self.ctrl = ctrl
        self.alt = alt
        self.shift = shift
        self.meta = meta
    }
}

public struct PasteParams: Codable, Sendable {
    public var text: String
    public init(text: String) { self.text = text }
}

// MARK: - Developer Mode / DevTools Models

public struct ConsoleEntry: Codable, Sendable, Equatable, Identifiable {
    public var id: Int
    public var timeMS: Int64
    public var level: String
    public var text: String

    enum CodingKeys: String, CodingKey {
        case id
        case timeMS = "time_ms"
        case level, text
    }
}

public struct NetworkEntry: Codable, Sendable, Equatable, Identifiable {
    public var id: Int
    public var timeMS: Int64
    public var kind: String
    public var method: String
    public var url: String
    public var status: Int
    public var durationMS: Int64
    public var bytes: Int
    public var error: String?
    public var reqBody: String?
    public var resBody: String?

    enum CodingKeys: String, CodingKey {
        case id
        case timeMS = "time_ms"
        case kind, method, url, status
        case durationMS = "duration_ms"
        case bytes, error
        case reqBody = "req_body"
        case resBody = "res_body"
    }
}

public struct DevToolsState: Codable, Sendable, Equatable {
    public var tabID: Int
    public var url: String
    public var title: String
    public var origin: String?
    public var buildCommit: String?
    public var rev: UInt64
    public var console: [ConsoleEntry]
    public var network: [NetworkEntry]
    public var warnings: [String]?
    public var cookies: [String: String]
    public var localStorage: [String: String]
    public var domNodes: Int
    public var layoutBoxes: Int
    public var scriptsRun: Int
    public var jsErrorCount: Int
    public var viewportW: Int
    public var viewportH: Int
    public var scrollY: Double
    public var docHeight: Double

    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
        case url, title, origin
        case buildCommit = "build_commit"
        case rev, console, network, warnings, cookies
        case localStorage = "local_storage"
        case domNodes = "dom_nodes"
        case layoutBoxes = "layout_boxes"
        case scriptsRun = "scripts_run"
        case jsErrorCount = "js_error_count"
        case viewportW = "viewport_w"
        case viewportH = "viewport_h"
        case scrollY = "scroll_y"
        case docHeight = "doc_height"
    }
}

public struct DevToolsEvalParams: Codable, Sendable {
    public var tabID: Int
    public var expr: String
    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
        case expr
    }
    public init(tabID: Int = 0, expr: String) {
        self.tabID = tabID
        self.expr = expr
    }
}

public struct DevToolsEvalResult: Codable, Sendable, Equatable {
    public var tabID: Int
    public var ok: Bool
    public var value: String?
    public var error: String?
    public var rev: UInt64
    public var console: [ConsoleEntry]

    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
        case ok, value, error, rev, console
    }
}

public struct DevToolsDOMParams: Codable, Sendable {
    public var tabID: Int
    public var selector: String
    public var limit: Int
    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
        case selector, limit
    }
    public init(tabID: Int = 0, selector: String = "", limit: Int = 60) {
        self.tabID = tabID
        self.selector = selector
        self.limit = limit
    }
}

public struct DevToolsRect: Codable, Sendable, Equatable {
    public var x: Double
    public var y: Double
    public var w: Double
    public var h: Double
}

public struct DevToolsElement: Codable, Sendable, Equatable, Identifiable {
    public var tag: String
    public var idAttr: String?
    public var classes: String?
    public var text: String?
    public var attrs: [String: String]?
    public var rect: DevToolsRect?
    public var computed: [String: String]?

    public var id: String {
        "\(tag)#\(idAttr ?? "")|\(classes ?? "")|\(rect?.x ?? -1),\(rect?.y ?? -1)|\(text ?? "")"
    }

    enum CodingKeys: String, CodingKey {
        case tag
        case idAttr = "id"
        case classes, text, attrs, rect, computed
    }
}

public struct DevToolsDOMResult: Codable, Sendable, Equatable {
    public var tabID: Int
    public var selector: String?
    public var total: Int
    public var elements: [DevToolsElement]
    public var tree: String
    public var error: String?

    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
        case selector, total, elements, tree, error
    }
}

public struct DevToolsClearParams: Codable, Sendable {
    public var tabID: Int
    public var target: String
    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
        case target
    }
    public init(tabID: Int = 0, target: String = "console") {
        self.tabID = tabID
        self.target = target
    }
}

public struct DevToolsReportResult: Codable, Sendable, Equatable {
    public var tabID: Int
    public var markdown: String
    enum CodingKeys: String, CodingKey {
        case tabID = "tab_id"
        case markdown
    }
}

public struct BookmarkItem: Codable, Sendable, Equatable, Identifiable {
    public var id: String { url }
    public var url: String
    public var title: String
    public var created: Int64?
}

public struct FindQueryParams: Codable, Sendable {
    public var query: String
    public var step: Int
    public init(query: String, step: Int = 0) {
        self.query = query
        self.step = step
    }
}

public struct FindResult: Codable, Sendable, Equatable {
    public var query: String
    public var count: Int
    public var active: Int
}

public struct AutofillItem: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(name)::\(value)" }
    public var name: String
    public var value: String
    public var count: Int?
    public var source: String?
}

public struct AutofillApplyParams: Codable, Sendable {
    public var value: String
    public init(value: String) { self.value = value }
}

public struct ToggleResult: Codable, Sendable, Equatable {
    public var enabled: Bool
}

public struct CopyTextResult: Codable, Sendable, Equatable {
    public var text: String
}

public struct SetUserAgentParams: Codable, Sendable {
    public var userAgent: String
    enum CodingKeys: String, CodingKey {
        case userAgent = "user_agent"
    }
    public init(userAgent: String) { self.userAgent = userAgent }
}

public struct UserAgentResult: Codable, Sendable, Equatable {
    public var userAgent: String
    enum CodingKeys: String, CodingKey {
        case userAgent = "user_agent"
    }
}

public struct UserAgentPreset: Sendable, Equatable, Identifiable {
    public var id: String
    public var label: String
    public var value: String

    public init(id: String, label: String, value: String) {
        self.id = id
        self.label = label
        self.value = value
    }
}
