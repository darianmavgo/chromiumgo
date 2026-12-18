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
    public static let tabSelect = "tab.select"
    public static let tabSelectIndex = "tab.select_index"
    public static let tabNext = "tab.next"
    public static let tabPrev = "tab.prev"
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

    enum CodingKeys: String, CodingKey {
        case id, title, url, loading
        case canGoBack = "can_go_back"
        case canGoForward = "can_go_forward"
        case scrollY = "scroll_y"
        case docHeight = "doc_height"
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
    public var buildCommit: String?

    enum CodingKeys: String, CodingKey {
        case tabs
        case activeTabID = "active_tab_id"
        case hoverURL = "hover_url"
        case cursor
        case viewportW = "viewport_w"
        case viewportH = "viewport_h"
        case scale
        case buildCommit = "build_commit"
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
