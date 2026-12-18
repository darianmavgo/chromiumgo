import AppKit
import ChromiumGoKit
import SwiftUI

/// Native macOS Developer Tools drawer: live JavaScript console + REPL,
/// Network request/response inspector, DOM/CSS selector inspector with layout
/// rects & computed styles, and Storage/Diagnostics with one-click copy.
struct DevToolsView: View {
    @Bindable var store: BrowserStore

    @State private var consoleFilter: String = "all" // "all", "error", "warn"
    @State private var consoleSearch: String = ""
    @State private var replInput: String = ""
    @State private var replHistory: [String] = []
    @State private var replHistoryIndex: Int = -1
    @FocusState private var replFocused: Bool

    @State private var selectedNetworkID: Int?
    @State private var networkSearch: String = ""

    @State private var selectorInput: String = ""
    @State private var copiedBadge: Bool = false

    private var consoleEntries: [ConsoleEntry] {
        let raw = store.devToolsState?.console ?? []
        return raw.filter { entry in
            switch consoleFilter {
            case "error":
                if entry.level != "error" { return false }
            case "warn":
                if entry.level != "error" && entry.level != "warn" { return false }
            default:
                break
            }
            if !consoleSearch.isEmpty {
                return entry.text.localizedCaseInsensitiveContains(consoleSearch)
            }
            return true
        }
    }

    private var networkEntries: [NetworkEntry] {
        let raw = store.devToolsState?.network ?? []
        if networkSearch.isEmpty { return raw }
        return raw.filter {
            $0.url.localizedCaseInsensitiveContains(networkSearch)
                || $0.kind.localizedCaseInsensitiveContains(networkSearch)
                || $0.method.localizedCaseInsensitiveContains(networkSearch)
        }
    }

    private var consoleErrorCount: Int {
        store.activeTab?.consoleErrors ?? 0
    }

    private var networkErrorCount: Int {
        store.activeTab?.networkErrors ?? 0
    }

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider()
            switch store.devToolsTab {
            case "network":
                networkPane
            case "elements":
                elementsPane
            case "storage":
                storagePane
            default:
                consolePane
            }
        }
        .background(Color(nsColor: .textBackgroundColor))
        .onAppear {
            selectorInput = store.domSelector
            store.refreshDevTools()
            if store.devToolsTab == "elements" {
                store.queryDOM(selectorInput)
            }
        }
        .onChange(of: store.focusConsoleSignal) { _, _ in
            replFocused = true
        }
        .onChange(of: store.devToolsTab) { _, tab in
            store.refreshDevTools()
            if tab == "elements" {
                store.queryDOM(selectorInput)
            }
        }
    }

    // MARK: - Top Tab Bar

    private var headerBar: some View {
        HStack(spacing: 4) {
            tabButton(id: "console", title: "Console", icon: "terminal", badge: consoleErrorCount)
            tabButton(id: "network", title: "Network", icon: "network", badge: networkErrorCount)
            tabButton(id: "elements", title: "Elements", icon: "chevron.left.forwardslash.chevron.right", badge: 0)
            tabButton(id: "storage", title: "Diagnostics", icon: "internaldrive", badge: 0)

            Spacer()

            Button {
                copyReport()
            } label: {
                HStack(spacing: 4) {
                    Image(systemName: copiedBadge ? "checkmark" : "doc.on.doc")
                        .font(.system(size: 10, weight: .semibold))
                    Text(copiedBadge ? "Copied Report" : "Copy Report")
                        .font(.system(size: 11, weight: .medium))
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 3)
                .background(
                    RoundedRectangle(cornerRadius: 5)
                        .fill(copiedBadge ? Color.green.opacity(0.18) : Color.primary.opacity(0.07))
                )
            }
            .buttonStyle(.plain)
            .help("Copy Markdown diagnostics report (⇧⌘D)")

            Button {
                store.refreshDevTools()
                if store.devToolsTab == "elements" {
                    store.queryDOM(selectorInput)
                }
            } label: {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 11))
                    .frame(width: 22, height: 22)
            }
            .buttonStyle(.borderless)
            .help("Refresh DevTools")

            Button {
                store.devToolsOpen = false
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 11, weight: .semibold))
                    .frame(width: 22, height: 22)
            }
            .buttonStyle(.borderless)
            .help("Close Developer Tools (⌥⌘I)")
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 5)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private func tabButton(id: String, title: String, icon: String, badge: Int) -> some View {
        let active = store.devToolsTab == id
        return Button {
            store.devToolsTab = id
        } label: {
            HStack(spacing: 5) {
                Image(systemName: icon)
                    .font(.system(size: 11))
                Text(title)
                    .font(.system(size: 11, weight: active ? .semibold : .regular))
                if badge > 0 {
                    Text("\(badge)")
                        .font(.system(size: 9, weight: .bold, design: .monospaced))
                        .foregroundStyle(.white)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(Capsule().fill(Color.red))
                }
            }
            .padding(.horizontal, 9)
            .padding(.vertical, 4)
            .background(
                RoundedRectangle(cornerRadius: 6)
                    .fill(active ? Color.accentColor.opacity(0.16) : Color.clear)
            )
            .foregroundStyle(active ? Color.accentColor : Color.primary)
        }
        .buttonStyle(.plain)
    }

    // MARK: - Console & Interactive JS REPL

    private var consolePane: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Button {
                    store.clearDevTools(target: "console")
                } label: {
                    Image(systemName: "slash.circle")
                        .font(.system(size: 12))
                }
                .buttonStyle(.borderless)
                .help("Clear console")

                Picker("", selection: $consoleFilter) {
                    Text("All").tag("all")
                    Text("Errors").tag("error")
                    Text("Warn+Err").tag("warn")
                }
                .pickerStyle(.segmented)
                .frame(width: 190)

                HStack(spacing: 4) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 10))
                        .foregroundStyle(.secondary)
                    TextField("Filter console…", text: $consoleSearch)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11))
                }
                .padding(.horizontal, 6)
                .padding(.vertical, 3)
                .background(RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.05)))
                .frame(maxWidth: 240)

                Spacer()

                Text("\(consoleEntries.count) entries")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(Color(nsColor: .underPageBackgroundColor))

            Divider()

            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if consoleEntries.isEmpty {
                            Text("No console messages yet. Type JavaScript below and press Return.")
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .padding(10)
                        } else {
                            ForEach(consoleEntries) { entry in
                                consoleRow(entry)
                                    .id(entry.id)
                                Divider().opacity(0.35)
                            }
                        }
                    }
                }
                .onChange(of: consoleEntries.last?.id) { _, lastID in
                    if let lastID {
                        proxy.scrollTo(lastID, anchor: .bottom)
                    }
                }
            }

            Divider()

            // Interactive JS REPL prompt
            HStack(spacing: 6) {
                Image(systemName: "chevron.right")
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(Color.accentColor)

                TextField("Evaluate JavaScript (e.g. document.title, window.location.href)…", text: $replInput)
                    .textFieldStyle(.plain)
                    .font(.system(size: 12, design: .monospaced))
                    .focused($replFocused)
                    .onSubmit {
                        submitREPL()
                    }
                    .onKeyPress(.upArrow) {
                        guard !replHistory.isEmpty else { return .ignored }
                        if replHistoryIndex < 0 {
                            replHistoryIndex = replHistory.count - 1
                        } else if replHistoryIndex > 0 {
                            replHistoryIndex -= 1
                        }
                        replInput = replHistory[replHistoryIndex]
                        return .handled
                    }
                    .onKeyPress(.downArrow) {
                        guard !replHistory.isEmpty, replHistoryIndex >= 0 else { return .ignored }
                        if replHistoryIndex < replHistory.count - 1 {
                            replHistoryIndex += 1
                            replInput = replHistory[replHistoryIndex]
                        } else {
                            replHistoryIndex = -1
                            replInput = ""
                        }
                        return .handled
                    }

                Button("Run") {
                    submitREPL()
                }
                .controlSize(.small)
                .disabled(replInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(Color(nsColor: .controlBackgroundColor))
        }
    }

    private func submitREPL() {
        let code = replInput.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !code.isEmpty else { return }
        if replHistory.last != code {
            replHistory.append(code)
            if replHistory.count > 100 { replHistory.removeFirst() }
        }
        replHistoryIndex = -1
        replInput = ""
        store.evalJS(code)
    }

    private func consoleRow(_ entry: ConsoleEntry) -> some View {
        let (icon, tint, bg): (String, Color, Color) = {
            switch entry.level {
            case "error": return ("xmark.circle.fill", .red, Color.red.opacity(0.08))
            case "warn": return ("exclamationmark.triangle.fill", .orange, Color.orange.opacity(0.08))
            case "eval": return ("chevron.right", .accentColor, Color.accentColor.opacity(0.05))
            case "result": return ("arrow.turn.down.right", .green, Color.clear)
            case "info": return ("info.circle", .blue, Color.clear)
            default: return ("circle.fill", .secondary, Color.clear)
            }
        }()
        return HStack(alignment: .top, spacing: 6) {
            Image(systemName: icon)
                .font(.system(size: entry.level == "log" ? 5 : 10, weight: .semibold))
                .foregroundStyle(tint)
                .frame(width: 14, height: 14)
                .padding(.top, 1)

            Text(entry.text)
                .font(.system(size: 11.5, design: .monospaced))
                .foregroundStyle(entry.level == "error" ? .red : .primary)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)

            Button {
                copyString(entry.text)
            } label: {
                Image(systemName: "doc.on.doc")
                    .font(.system(size: 9))
                    .foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
            .help("Copy line")
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .background(bg)
    }

    // MARK: - Network Inspector

    private var networkPane: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Button {
                    store.clearDevTools(target: "network")
                    selectedNetworkID = nil
                } label: {
                    Image(systemName: "slash.circle")
                        .font(.system(size: 12))
                }
                .buttonStyle(.borderless)
                .help("Clear network log")

                HStack(spacing: 4) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 10))
                        .foregroundStyle(.secondary)
                    TextField("Filter URLs / methods…", text: $networkSearch)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11))
                }
                .padding(.horizontal, 6)
                .padding(.vertical, 3)
                .background(RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.05)))
                .frame(maxWidth: 260)

                Spacer()

                Text("\(networkEntries.count) requests")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(Color(nsColor: .underPageBackgroundColor))

            Divider()

            HStack(spacing: 0) {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if networkEntries.isEmpty {
                            Text("No network requests recorded on this tab yet.")
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .padding(10)
                        } else {
                            ForEach(networkEntries) { req in
                                networkRow(req)
                                Divider().opacity(0.35)
                            }
                        }
                    }
                }
                .frame(maxWidth: .infinity)

                if let selID = selectedNetworkID,
                   let req = networkEntries.first(where: { $0.id == selID }) {
                    Divider()
                    networkDetail(req)
                        .frame(width: 380)
                }
            }
        }
    }

    private func networkRow(_ req: NetworkEntry) -> some View {
        let isErr = (req.error != nil && !(req.error?.isEmpty ?? true)) || req.status >= 400 || req.status == 0
        let statusColor: Color = {
            if isErr { return .red }
            if req.status >= 300 { return .blue }
            return .green
        }()
        let selected = selectedNetworkID == req.id
        return HStack(spacing: 8) {
            Text(req.status > 0 ? "\(req.status)" : "ERR")
                .font(.system(size: 10, weight: .bold, design: .monospaced))
                .foregroundStyle(.white)
                .padding(.horizontal, 5)
                .padding(.vertical, 1)
                .background(RoundedRectangle(cornerRadius: 4).fill(statusColor))
                .frame(width: 38)

            Text(req.method)
                .font(.system(size: 10.5, weight: .semibold, design: .monospaced))
                .frame(width: 40, alignment: .leading)

            Text(req.kind)
                .font(.system(size: 10, design: .monospaced))
                .foregroundStyle(.secondary)
                .frame(width: 62, alignment: .leading)

            Text(req.url)
                .font(.system(size: 11, design: .monospaced))
                .lineLimit(1)
                .truncationMode(.middle)
                .frame(maxWidth: .infinity, alignment: .leading)

            Text(formatBytes(req.bytes))
                .font(.system(size: 10, design: .monospaced))
                .foregroundStyle(.secondary)
                .frame(width: 58, alignment: .trailing)

            Text("\(req.durationMS)ms")
                .font(.system(size: 10, design: .monospaced))
                .foregroundStyle(.secondary)
                .frame(width: 52, alignment: .trailing)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .background(selected ? Color.accentColor.opacity(0.16) : (isErr ? Color.red.opacity(0.06) : Color.clear))
        .contentShape(Rectangle())
        .onTapGesture {
            selectedNetworkID = (selectedNetworkID == req.id) ? nil : req.id
        }
    }

    private func networkDetail(_ req: NetworkEntry) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Text("\(req.method) \(req.status > 0 ? "\(req.status)" : "ERR") · \(req.kind)")
                        .font(.system(size: 11, weight: .bold, design: .monospaced))
                    Spacer()
                    Button {
                        copyString(req.url)
                    } label: {
                        Text("Copy URL")
                            .font(.system(size: 10))
                    }
                    .controlSize(.mini)
                    Button {
                        selectedNetworkID = nil
                    } label: {
                        Image(systemName: "xmark")
                            .font(.system(size: 10))
                    }
                    .buttonStyle(.borderless)
                }

                Text(req.url)
                    .font(.system(size: 10.5, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)

                if let err = req.error, !err.isEmpty {
                    Text("Error: \(err)")
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(.red)
                        .textSelection(.enabled)
                }

                if let body = req.reqBody, !body.isEmpty {
                    VStack(alignment: .leading, spacing: 3) {
                        HStack {
                            Text("Request Body")
                                .font(.system(size: 10, weight: .semibold))
                                .foregroundStyle(.secondary)
                            Spacer()
                            Button("Copy") { copyString(body) }.controlSize(.mini)
                        }
                        Text(body)
                            .font(.system(size: 10.5, design: .monospaced))
                            .textSelection(.enabled)
                            .padding(6)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.05)))
                    }
                }

                if let body = req.resBody, !body.isEmpty {
                    VStack(alignment: .leading, spacing: 3) {
                        HStack {
                            Text("Response Preview")
                                .font(.system(size: 10, weight: .semibold))
                                .foregroundStyle(.secondary)
                            Spacer()
                            Button("Copy") { copyString(body) }.controlSize(.mini)
                        }
                        Text(body)
                            .font(.system(size: 10.5, design: .monospaced))
                            .textSelection(.enabled)
                            .padding(6)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.05)))
                    }
                }
            }
            .padding(10)
        }
        .background(Color(nsColor: .controlBackgroundColor))
    }

    // MARK: - Elements / DOM Inspector

    private var elementsPane: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                HStack(spacing: 4) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 10))
                        .foregroundStyle(.secondary)
                    TextField("CSS selector (e.g. input, button, #identifierId — empty for full DOM)", text: $selectorInput)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11.5, design: .monospaced))
                        .onSubmit {
                            store.queryDOM(selectorInput)
                        }
                }
                .padding(.horizontal, 7)
                .padding(.vertical, 4)
                .background(RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.05)))

                Button("Inspect") {
                    store.queryDOM(selectorInput)
                }
                .controlSize(.small)

                if let dom = store.devToolsDOM {
                    Text("\(dom.total) matched")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 5)
            .background(Color(nsColor: .underPageBackgroundColor))

            Divider()

            if let err = store.devToolsDOM?.error, !err.isEmpty {
                Text(err)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.red)
                    .padding(10)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            } else {
                HStack(spacing: 0) {
                    // Left: matched elements with live rects + computed styles
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 6) {
                            ForEach(Array((store.devToolsDOM?.elements ?? []).enumerated()), id: \.offset) { _, el in
                                elementCard(el)
                            }
                        }
                        .padding(8)
                    }
                    .frame(maxWidth: .infinity)

                    Divider()

                    // Right: live DOM tree preview
                    ScrollView {
                        Text(store.devToolsDOM?.tree ?? "Loading DOM…")
                            .font(.system(size: 10.5, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(8)
                    }
                    .frame(width: 420)
                    .background(Color(nsColor: .controlBackgroundColor))
                }
            }
        }
    }

    private func elementCard(_ el: DevToolsElement) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Text("<\(el.tag)\(el.idAttr.map { $0.isEmpty ? "" : "#\($0)" } ?? "")>")
                    .font(.system(size: 11.5, weight: .bold, design: .monospaced))
                    .foregroundStyle(Color.accentColor)
                if let cls = el.classes, !cls.isEmpty {
                    Text(".\(cls.split(separator: " ").prefix(3).joined(separator: "."))")
                        .font(.system(size: 10.5, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
                Spacer()
                if let r = el.rect {
                    Text("(\(Int(r.x)), \(Int(r.y))) \(Int(r.w))×\(Int(r.h))")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundStyle(.secondary)
                }
            }
            if let text = el.text, !text.isEmpty {
                Text("\"\(text)\"")
                    .font(.system(size: 10.5, design: .monospaced))
                    .lineLimit(1)
            }
            if let comp = el.computed, !comp.isEmpty {
                let summary = comp.keys.sorted().map { "\($0): \(comp[$0] ?? "")" }.joined(separator: " · ")
                Text(summary)
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }
        }
        .padding(7)
        .background(RoundedRectangle(cornerRadius: 6).fill(Color.primary.opacity(0.04)))
    }

    // MARK: - Storage & Diagnostics

    private var storagePane: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let st = store.devToolsState {
                    HStack(spacing: 12) {
                        statPill("Commit", st.buildCommit ?? "dev")
                        statPill("DOM", "\(st.domNodes)")
                        statPill("Boxes", "\(st.layoutBoxes)")
                        statPill("Scripts", "\(st.scriptsRun)")
                        statPill("JS Errs", "\(st.jsErrorCount)")
                        statPill("Viewport", "\(st.viewportW)×\(st.viewportH)")
                        Spacer()
                    }

                    VStack(alignment: .leading, spacing: 4) {
                        Text("CLI Live Attach")
                            .font(.system(size: 11, weight: .semibold))
                        Text("go run ./cmd/chromiumgo-uictl --attach --console --network --eval 'document.title'")
                            .font(.system(size: 11, design: .monospaced))
                            .textSelection(.enabled)
                            .padding(6)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.05)))
                    }

                    keyValueSection(title: "Cookies (\(st.cookies.count))", items: st.cookies)
                    keyValueSection(title: "localStorage (\(st.localStorage.count))", items: st.localStorage)

                    if let warns = st.warnings, !warns.isEmpty {
                        VStack(alignment: .leading, spacing: 4) {
                            Text("Engine Warnings (\(warns.count))")
                                .font(.system(size: 11, weight: .semibold))
                            ForEach(Array(warns.prefix(30).enumerated()), id: \.offset) { _, w in
                                Text(w)
                                    .font(.system(size: 10.5, design: .monospaced))
                                    .foregroundStyle(.orange)
                                    .textSelection(.enabled)
                            }
                        }
                    }
                } else {
                    Text("Loading page diagnostics…")
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(.secondary)
                }
            }
            .padding(10)
        }
    }

    private func statPill(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label)
                .font(.system(size: 9.5))
                .foregroundStyle(.secondary)
            Text(value)
                .font(.system(size: 11.5, weight: .semibold, design: .monospaced))
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 5)
        .background(RoundedRectangle(cornerRadius: 6).fill(Color.primary.opacity(0.05)))
    }

    private func keyValueSection(title: String, items: [String: String]) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
                .font(.system(size: 11, weight: .semibold))
            if items.isEmpty {
                Text("None")
                    .font(.system(size: 10.5, design: .monospaced))
                    .foregroundStyle(.secondary)
            } else {
                ForEach(items.keys.sorted(), id: \.self) { k in
                    HStack(alignment: .top, spacing: 8) {
                        Text(k)
                            .font(.system(size: 10.5, weight: .semibold, design: .monospaced))
                            .frame(width: 160, alignment: .leading)
                        Text(items[k] ?? "")
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                            .lineLimit(2)
                    }
                }
            }
        }
    }

    private func copyReport() {
        Task {
            if let md = await store.fetchDiagnosticsReport() {
                copyString(md)
                copiedBadge = true
                try? await Task.sleep(for: .seconds(1.5))
                copiedBadge = false
            }
        }
    }

    private func copyString(_ s: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(s, forType: .string)
    }

    private func formatBytes(_ n: Int) -> String {
        if n < 1024 { return "\(n) B" }
        if n < 1024 * 1024 { return String(format: "%.1f KB", Double(n) / 1024.0) }
        return String(format: "%.1f MB", Double(n) / (1024.0 * 1024.0))
    }
}
