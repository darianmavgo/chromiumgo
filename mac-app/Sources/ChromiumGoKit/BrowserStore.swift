import CoreGraphics
import Foundation
import Observation

/// Main-actor observable store bridging ChromiumGo's pure-Go engine over UILink
/// to the native macOS SwiftUI + AppKit browser chrome (tabs, omnibox, viewport).
@MainActor
@Observable
public final class BrowserStore {
    public var tabs: [TabInfo] = []
    public var activeTabID: Int = 0
    public var omniboxText: String = ""
    public var isEditingOmnibox: Bool = false
    public var focusOmniboxSignal: Int = 0
    public var suggestions: [OmniboxSuggestion] = []
    public var hoverURL: String = ""
    public var cursorKind: String = "default"
    public var pageImage: CGImage?
    public var pageScale: Double = 2.0
    public var zoom: Double = 1.0
    public var errorBanner: String?
    public var connected: Bool = false
    public var buildCommit: String = ""

    // Developer Mode / DevTools state
    public var devToolsOpen: Bool = false
    public var devToolsTab: String = "console" // "console", "network", "elements", "storage"
    public var focusConsoleSignal: Int = 0
    public var devToolsState: DevToolsState?
    public var devToolsDOM: DevToolsDOMResult?
    public var domSelector: String = ""

    // Ergonomics: Find-in-Page, Bookmarks, Autofill, Reader/Dark/AdBlock
    public var isBookmarked: Bool = false
    public var darkMode: Bool = false
    public var readerMode: Bool = false
    public var adBlock: Bool = false
    public var blockedCount: Int64 = 0
    public var userAgent: String = ""
    public var userAgentSheetOpen: Bool = false
    public var bookmarks: [BookmarkItem] = []

    public static let userAgentPresets: [UserAgentPreset] = [
        UserAgentPreset(
            id: "chromiumgo",
            label: "ChromiumGo (Default)",
            value: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) ChromiumGo/0.1"
        ),
        UserAgentPreset(
            id: "chrome",
            label: "Chrome (macOS)",
            value: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
        ),
        UserAgentPreset(
            id: "chrome-linux",
            label: "Chrome (Linux)",
            value: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
        ),
        UserAgentPreset(
            id: "safari",
            label: "Safari (macOS)",
            value: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"
        ),
        UserAgentPreset(
            id: "firefox",
            label: "Firefox (macOS)",
            value: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:133.0) Gecko/20100101 Firefox/133.0"
        ),
        UserAgentPreset(
            id: "iphone",
            label: "Safari (iPhone)",
            value: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"
        ),
    ]
    public var findOpen: Bool = false
    public var findQuery: String = ""
    public var findCount: Int = 0
    public var findActive: Int = 0
    public var focusFindSignal: Int = 0
    public var autofillItems: [AutofillItem] = []

    private var client: UILinkClient?
    private var lastFrameSeq: UInt64 = 0
    private var suggestTask: Task<Void, Never>?
    private var devToolsRefreshTask: Task<Void, Never>?
    private var lastDevToolsTabID: Int = 0
    private var lastDevToolsRev: UInt64 = 0

    private var scrollInFlight: Bool = false
    private var pendingScrollDX: Double = 0
    private var pendingScrollDY: Double = 0
    private var hasPendingScroll: Bool = false

    private var hoverInFlight: Bool = false
    private var pendingHover: (Double, Double)?

    private var resizeInFlight: Bool = false
    private var pendingResize: (Int, Int, Double)?

    public init() {}

    public var activeTab: TabInfo? {
        tabs.first(where: { $0.id == activeTabID })
    }

    public var windowTitle: String {
        let suffix = buildCommit.isEmpty ? "ChromiumGo" : "ChromiumGo [\(buildCommit)]"
        if let t = activeTab, !t.title.isEmpty {
            return "\(t.title) — \(suffix)"
        }
        return suffix
    }

    public func start(initialURL: String = "", width: Int = 1200, height: Int = 760, scale: Double = 2.0) {
        guard client == nil else { return }
        do {
            let link = try UILinkClient.launch(
                initialURL: initialURL,
                width: width,
                height: height,
                scale: scale,
                onNotice: { [weak self] method, data in
                    Task { @MainActor [weak self] in
                        self?.handleNotice(method: method, data: data)
                    }
                },
                onDisconnect: { [weak self] in
                    Task { @MainActor [weak self] in
                        self?.connected = false
                    }
                }
            )
            self.client = link
            Task {
                do {
                    _ = try await link.hello(name: "chromiumgo-mac", version: "0.2.0")
                    self.connected = true
                    self.errorBanner = nil
                    let st: BrowserState = try await link.call(method: HostMethod.stateGet)
                    self.apply(state: st)
                } catch {
                    self.errorBanner = error.localizedDescription
                }
            }
        } catch {
            self.errorBanner = error.localizedDescription
        }
    }

    public func shutdown() {
        suggestTask?.cancel()
        devToolsRefreshTask?.cancel()
        if let link = client {
            client = nil
            link.close()
        }
        connected = false
    }

    private func handleNotice(method: String, data: Data) {
        let dec = JSONDecoder()
        switch method {
        case HostNotice.state:
            if let st = try? dec.decode(BrowserState.self, from: data) {
                apply(state: st)
            }
        case HostNotice.frame:
            if let fr = try? dec.decode(FrameNotice.self, from: data), fr.seq >= lastFrameSeq {
                lastFrameSeq = fr.seq
                loadFrame(fr)
            }
        default:
            break
        }
    }

    private func apply(state: BrowserState) {
        tabs = state.tabs
        activeTabID = state.activeTabID
        hoverURL = state.hoverURL ?? ""
        cursorKind = state.cursor
        pageScale = state.scale
        if let z = state.zoom, z > 0 {
            zoom = z
        }
        if let c = state.buildCommit, !c.isEmpty {
            buildCommit = c
        }
        isBookmarked = state.isBookmarked ?? false
        darkMode = state.darkMode ?? false
        readerMode = state.readerMode ?? false
        adBlock = state.adBlock ?? false
        blockedCount = state.blockedCount ?? 0
        if let ua = state.userAgent, !ua.isEmpty {
            userAgent = ua
        }
        bookmarks = state.bookmarks ?? []
        if !isEditingOmnibox, let active = state.activeTab {
            omniboxText = active.url
        }
        if devToolsOpen, let active = state.activeTab {
            let rev = active.devToolsRev ?? 0
            if active.id != lastDevToolsTabID || rev != lastDevToolsRev || devToolsState == nil {
                lastDevToolsTabID = active.id
                lastDevToolsRev = rev
                refreshDevTools()
            }
        }
    }

    /// Reads the raw RGBA8 pixels written by the Go engine's double-buffered
    /// framebuffer directly into a CoreGraphics CGImage (zero PNG round-trip).
    private func loadFrame(_ fr: FrameNotice) {
        guard fr.width > 0, fr.height > 0, fr.stride >= fr.width * 4 else { return }
        guard let data = try? Data(contentsOf: URL(fileURLWithPath: fr.path), options: .mappedIfSafe),
              data.count >= fr.stride * fr.height else { return }
        guard let provider = CGDataProvider(data: data as CFData) else { return }
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        // Go's image.NRGBA is non-premultiplied RGBA byte order -> .last | .byteOrder32Big.
        let bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.last.rawValue | CGBitmapInfo.byteOrder32Big.rawValue)
        if let img = CGImage(
            width: fr.width,
            height: fr.height,
            bitsPerComponent: 8,
            bitsPerPixel: 32,
            bytesPerRow: fr.stride,
            space: colorSpace,
            bitmapInfo: bitmapInfo,
            provider: provider,
            decode: nil,
            shouldInterpolate: false,
            intent: .defaultIntent
        ) {
            self.pageImage = img
            self.pageScale = fr.scale
        }
    }

    // MARK: - Browser Actions (UI -> Go Engine)

    public func focusOmnibox() {
        focusOmniboxSignal += 1
        isEditingOmnibox = true
        updateSuggestions(query: omniboxText)
    }

    public func submitOmnibox(_ raw: String? = nil) {
        let input = (raw ?? omniboxText).trimmingCharacters(in: .whitespacesAndNewlines)
        isEditingOmnibox = false
        suggestions = []
        guard !input.isEmpty else { return }
        navigate(input)
    }

    public func submitOmniboxInNewTab(_ raw: String? = nil) {
        let input = (raw ?? omniboxText).trimmingCharacters(in: .whitespacesAndNewlines)
        isEditingOmnibox = false
        suggestions = []
        guard !input.isEmpty else { return }
        newTab(url: input, activate: true)
    }

    public func acceptSuggestion(_ s: OmniboxSuggestion) {
        isEditingOmnibox = false
        suggestions = []
        if s.kind == "tab", let tid = s.tabID {
            selectTab(id: tid)
            return
        }
        omniboxText = s.url
        navigate(s.url)
    }

    public func updateSuggestions(query: String) {
        suggestTask?.cancel()
        guard let link = client else { return }
        suggestTask = Task {
            try? await Task.sleep(nanoseconds: 25_000_000)
            guard !Task.isCancelled else { return }
            if let res: SuggestResult = try? await link.call(method: HostMethod.omniboxSuggest, params: SuggestParams(query: query)) {
                self.suggestions = res.suggestions
            }
        }
    }

    public func newTab(url: String = "", activate: Bool = true) {
        guard let link = client else { return }
        Task {
            let _: TabResult? = try? await link.call(method: HostMethod.tabNew, params: TabNewParams(url: url, activate: activate))
            if url.isEmpty && activate {
                self.focusOmnibox()
            }
        }
    }

    public func closeTab(id: Int = 0) {
        guard let link = client else { return }
        Task {
            let _: OKResult? = try? await link.call(method: HostMethod.tabClose, params: TabIDParams(tabID: id))
        }
    }

    public func reopenClosedTab() {
        guard let link = client else { return }
        Task {
            let _: TabResult? = try? await link.call(method: HostMethod.tabReopen)
        }
    }

    public func duplicateTab(id: Int = 0) {
        guard let link = client else { return }
        Task {
            let _: TabResult? = try? await link.call(method: HostMethod.tabDuplicate, params: TabIDParams(tabID: id))
        }
    }

    public func selectTab(id: Int) {
        guard let link = client else { return }
        isEditingOmnibox = false
        suggestions = []
        Task {
            let _: OKResult? = try? await link.call(method: HostMethod.tabSelect, params: TabIDParams(tabID: id))
        }
    }

    public func selectTabIndex(_ index: Int) {
        guard let link = client else { return }
        Task {
            let _: OKResult? = try? await link.call(method: HostMethod.tabSelectIndex, params: TabIndexParams(index: index))
        }
    }

    /// Selects the last open tab (Chrome macOS Cmd+9 behavior).
    public func selectLastTab() {
        guard !tabs.isEmpty else { return }
        selectTabIndex(tabs.count - 1)
    }

    public func nextTab() {
        guard let link = client else { return }
        Task { let _: OKResult? = try? await link.call(method: HostMethod.tabNext) }
    }

    public func prevTab() {
        guard let link = client else { return }
        Task { let _: OKResult? = try? await link.call(method: HostMethod.tabPrev) }
    }

    public func zoomIn() {
        guard let link = client else { return }
        Task {
            if let res: ZoomResult = try? await link.call(method: HostMethod.zoomIn) {
                self.zoom = res.zoom
            }
        }
    }

    public func zoomOut() {
        guard let link = client else { return }
        Task {
            if let res: ZoomResult = try? await link.call(method: HostMethod.zoomOut) {
                self.zoom = res.zoom
            }
        }
    }

    public func zoomReset() {
        guard let link = client else { return }
        Task {
            if let res: ZoomResult = try? await link.call(method: HostMethod.zoomReset) {
                self.zoom = res.zoom
            }
        }
    }

    public func navigate(_ input: String, tabID: Int = 0) {
        guard let link = client else { return }
        Task {
            let _: OKResult? = try? await link.call(method: HostMethod.navGo, params: NavParams(tabID: tabID, input: input))
        }
    }

    public func goHome() {
        navigate("chromiumgo://newtab")
    }

    public func back() {
        guard let link = client else { return }
        Task { let _: OKResult? = try? await link.call(method: HostMethod.navBack, params: TabIDParams(tabID: activeTabID)) }
    }

    public func forward() {
        guard let link = client else { return }
        Task { let _: OKResult? = try? await link.call(method: HostMethod.navForward, params: TabIDParams(tabID: activeTabID)) }
    }

    public func reload() {
        guard let link = client else { return }
        Task { let _: OKResult? = try? await link.call(method: HostMethod.navReload, params: TabIDParams(tabID: activeTabID)) }
    }

    public func stop() {
        guard let link = client else { return }
        Task { let _: OKResult? = try? await link.call(method: HostMethod.navStop, params: TabIDParams(tabID: activeTabID)) }
    }

    public func reloadOrStop() {
        guard let link = client else { return }
        let method = (activeTab?.loading == true) ? HostMethod.navStop : HostMethod.navReload
        Task { let _: OKResult? = try? await link.call(method: method, params: TabIDParams(tabID: activeTabID)) }
    }

    public func resizeViewport(width: Int, height: Int, scale: Double) {
        guard client != nil, width >= 100, height >= 100 else { return }
        pendingResize = (width, height, scale)
        guard !resizeInFlight else { return }
        resizeInFlight = true
        Task { [weak self] in
            await self?.drainResize()
        }
    }

    private func drainResize() async {
        defer { resizeInFlight = false }
        while let (w, h, sc) = pendingResize, let link = client {
            pendingResize = nil
            let _: OKResult? = try? await link.call(
                method: HostMethod.viewportResize,
                params: ResizeParams(width: w, height: h, scale: sc)
            )
        }
    }

    public func click(x: Double, y: Double, button: Int = 1, openInNewTab: Bool = false) {
        isEditingOmnibox = false
        suggestions = []
        guard let link = client else { return }
        Task {
            let _: OKResult? = try? await link.call(method: HostMethod.inputClick, params: ClickParams(x: x, y: y, button: button, openInNewTab: openInNewTab))
            self.refreshAutofill()
        }
    }

    public func hover(x: Double, y: Double) {
        guard client != nil else { return }
        pendingHover = (x, y)
        guard !hoverInFlight else { return }
        hoverInFlight = true
        Task { [weak self] in
            await self?.drainHover()
        }
    }

    private func drainHover() async {
        defer { hoverInFlight = false }
        while let (x, y) = pendingHover, let link = client {
            pendingHover = nil
            if let res: HoverResult = try? await link.call(method: HostMethod.inputHover, params: HoverParams(x: x, y: y)) {
                self.hoverURL = res.linkURL ?? ""
                self.cursorKind = res.cursor
            }
        }
    }

    public func scroll(dx: Double = 0, dy: Double) {
        guard client != nil else { return }
        pendingScrollDX += dx
        pendingScrollDY += dy
        hasPendingScroll = true
        guard !scrollInFlight else { return }
        scrollInFlight = true
        Task { [weak self] in
            await self?.drainScroll()
        }
    }

    private func drainScroll() async {
        defer { scrollInFlight = false }
        while hasPendingScroll, let link = client {
            let dx = pendingScrollDX
            let dy = pendingScrollDY
            pendingScrollDX = 0
            pendingScrollDY = 0
            hasPendingScroll = false
            let _: OKResult? = try? await link.call(method: HostMethod.inputScroll, params: ScrollParams(dx: dx, dy: dy))
        }
    }

    public func keyPress(rune: String? = nil, name: String? = nil, ctrl: Bool = false, alt: Bool = false, shift: Bool = false, meta: Bool = false) {
        guard let link = client else { return }
        Task {
            let _: OKResult? = try? await link.call(method: HostMethod.inputKey, params: KeyParams(rune: rune, name: name, ctrl: ctrl, alt: alt, shift: shift, meta: meta))
            self.refreshAutofill()
        }
    }

    public func paste(text: String) {
        guard let link = client, !text.isEmpty else { return }
        Task {
            let _: OKResult? = try? await link.call(method: HostMethod.inputPaste, params: PasteParams(text: text))
        }
    }

    // MARK: - Developer Mode / DevTools Actions

    public func toggleDevTools(tab: String? = nil) {
        if let tab {
            if devToolsOpen && devToolsTab == tab {
                devToolsOpen = false
                return
            }
            devToolsTab = tab
            devToolsOpen = true
        } else {
            devToolsOpen.toggle()
        }
        if devToolsOpen {
            refreshDevTools()
            if devToolsTab == "elements" {
                queryDOM()
            }
        }
    }

    public func openDevTools(tab: String, focusConsole: Bool = false) {
        devToolsTab = tab
        devToolsOpen = true
        if focusConsole {
            focusConsoleSignal += 1
        }
        refreshDevTools()
        if tab == "elements" {
            queryDOM()
        }
    }

    public func refreshDevTools() {
        guard let link = client else { return }
        let tabID = activeTabID
        devToolsRefreshTask?.cancel()
        devToolsRefreshTask = Task { [weak self] in
            if let st: DevToolsState = try? await link.call(method: HostMethod.devToolsGet, params: TabIDParams(tabID: tabID)) {
                guard !Task.isCancelled, let self else { return }
                self.devToolsState = st
                self.lastDevToolsTabID = st.tabID
                self.lastDevToolsRev = st.rev
            }
        }
    }

    public func evalJS(_ expr: String) {
        let trimmed = expr.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, let link = client else { return }
        let tabID = activeTabID
        Task { [weak self] in
            if let res: DevToolsEvalResult = try? await link.call(
                method: HostMethod.devToolsEval,
                params: DevToolsEvalParams(tabID: tabID, expr: trimmed)
            ) {
                guard let self else { return }
                if var st = self.devToolsState, st.tabID == res.tabID {
                    st.console = res.console
                    st.rev = res.rev
                    self.devToolsState = st
                } else {
                    self.refreshDevTools()
                }
                if self.devToolsTab == "elements" {
                    self.queryDOM()
                }
            }
        }
    }

    public func queryDOM(_ selector: String? = nil) {
        let q = (selector ?? domSelector).trimmingCharacters(in: .whitespacesAndNewlines)
        domSelector = q
        guard let link = client else { return }
        let tabID = activeTabID
        Task { [weak self] in
            if let res: DevToolsDOMResult = try? await link.call(
                method: HostMethod.devToolsDOM,
                params: DevToolsDOMParams(tabID: tabID, selector: q, limit: 80)
            ) {
                self?.devToolsDOM = res
            }
        }
    }

    public func clearDevTools(target: String = "console") {
        guard let link = client else { return }
        let tabID = activeTabID
        Task { [weak self] in
            let _: OKResult? = try? await link.call(
                method: HostMethod.devToolsClear,
                params: DevToolsClearParams(tabID: tabID, target: target)
            )
            self?.refreshDevTools()
        }
    }

    public func fetchDiagnosticsReport() async -> String? {
        guard let link = client else { return nil }
        let res: DevToolsReportResult? = try? await link.call(
            method: HostMethod.devToolsReport,
            params: TabIDParams(tabID: activeTabID)
        )
        return res?.markdown
    }

    public func openFind() {
        findOpen = true
        focusFindSignal += 1
    }

    public func closeFind() {
        findOpen = false
        findQuery = ""
        findCount = 0
        findActive = 0
        find(step: 0)
    }

    public func find(step: Int = 0) {
        guard let link = client else { return }
        let q = findQuery
        Task { [weak self] in
            if let res: FindResult = try? await link.call(
                method: HostMethod.findQuery,
                params: FindQueryParams(query: q, step: step)
            ) {
                self?.findCount = res.count
                self?.findActive = res.active
            }
        }
    }

    public func toggleBookmark() {
        guard let link = client else { return }
        Task { [weak self] in
            if let res: ToggleResult = try? await link.call(method: HostMethod.bookmarkToggle) {
                self?.isBookmarked = res.enabled
            }
        }
    }

    public func toggleDarkMode() {
        guard let link = client else { return }
        Task { [weak self] in
            if let res: ToggleResult = try? await link.call(method: HostMethod.toggleDark) {
                self?.darkMode = res.enabled
            }
        }
    }

    public func toggleReaderMode() {
        guard let link = client else { return }
        Task { [weak self] in
            if let res: ToggleResult = try? await link.call(method: HostMethod.toggleReader) {
                self?.readerMode = res.enabled
            }
        }
    }

    public func toggleAdBlock() {
        guard let link = client else { return }
        Task { [weak self] in
            if let res: ToggleResult = try? await link.call(method: HostMethod.toggleAdBlock) {
                self?.adBlock = res.enabled
            }
        }
    }

    public func setUserAgent(_ ua: String, reload: Bool = false) {
        guard let link = client else { return }
        Task { [weak self] in
            if let res: UserAgentResult = try? await link.call(
                method: HostMethod.setUserAgent,
                params: SetUserAgentParams(userAgent: ua)
            ) {
                self?.userAgent = res.userAgent
                if reload {
                    self?.reload()
                }
            }
        }
    }

    public func refreshAutofill() {
        guard let link = client else { return }
        Task { [weak self] in
            if let items: [AutofillItem] = try? await link.call(method: HostMethod.autofillSuggest) {
                self?.autofillItems = items
            } else {
                self?.autofillItems = []
            }
        }
    }

    public func applyAutofill(_ value: String) {
        guard let link = client else { return }
        autofillItems = []
        Task {
            let _: OKResult? = try? await link.call(
                method: HostMethod.autofillApply,
                params: AutofillApplyParams(value: value)
            )
        }
    }

    public func fetchCopyText() async -> String? {
        guard let link = client else { return nil }
        let res: CopyTextResult? = try? await link.call(method: HostMethod.pageCopyText)
        return res?.text
    }
}
