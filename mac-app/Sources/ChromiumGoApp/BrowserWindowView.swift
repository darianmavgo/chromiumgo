import AppKit
import ChromiumGoKit
import SwiftUI

struct BrowserWindowView: View {
    @Bindable var store: BrowserStore
    @FocusState private var omniboxFocused: Bool
    @FocusState private var findFocused: Bool
    @State private var selectedSuggestion: Int = -1
    @State private var devToolsHeight: CGFloat = 280
    @State private var customUAInput: String = ""
    @State private var reloadOnUAAply: Bool = true

    var body: some View {
        VStack(spacing: 0) {
            tabBar
            Divider()
            toolbar
            if !store.bookmarks.isEmpty {
                Divider()
                bookmarksBar
            }
            Divider()
            ZStack(alignment: .topLeading) {
                PageViewportView(store: store)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)

                if store.pageImage == nil {
                    launchScreen
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .transition(.opacity)
                }

                if omniboxFocused && !store.suggestions.isEmpty {
                    omniboxSuggestionsOverlay
                        .padding(.horizontal, 92)
                        .padding(.top, 4)
                }

                if let err = store.errorBanner {
                    HStack {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .foregroundStyle(.yellow)
                        Text(err)
                            .font(.callout)
                            .lineLimit(2)
                        Spacer()
                    }
                    .padding(10)
                    .background(.ultraThickMaterial)
                }

                if store.findOpen {
                    VStack {
                        HStack {
                            Spacer()
                            findInPageOverlay
                                .padding(10)
                        }
                        Spacer()
                    }
                }

                if !store.autofillItems.isEmpty {
                    VStack {
                        Spacer()
                        autofillBar
                            .padding(10)
                    }
                }

                if !store.hoverURL.isEmpty {
                    VStack {
                        Spacer()
                        HStack {
                            Text(store.hoverURL)
                                .font(.system(size: 11, design: .monospaced))
                                .lineLimit(1)
                                .truncationMode(.middle)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 4)
                                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 6))
                                .shadow(radius: 2)
                                .padding(8)
                            Spacer()
                        }
                    }
                    .allowsHitTesting(false)
                }
            }

            if store.devToolsOpen {
                devToolsResizeHandle
                DevToolsView(store: store)
                    .frame(height: devToolsHeight)
            }
        }
        .onChange(of: store.userAgentSheetOpen) { _, open in
            if open {
                customUAInput = store.userAgent
            }
        }
        .sheet(isPresented: $store.userAgentSheetOpen) {
            userAgentSheet
        }
        .onChange(of: store.focusFindSignal) { _, _ in
            findFocused = true
        }
        .onChange(of: store.focusOmniboxSignal) { _, _ in
            omniboxFocused = true
            selectedSuggestion = -1
            DispatchQueue.main.async {
                NSApp.sendAction(#selector(NSText.selectAll(_:)), to: nil, from: nil)
            }
        }
        .onChange(of: store.isEditingOmnibox) { _, editing in
            if !editing && omniboxFocused {
                omniboxFocused = false
            }
        }
        .onChange(of: omniboxFocused) { _, focused in
            store.isEditingOmnibox = focused
            if focused {
                store.updateSuggestions(query: store.omniboxText)
            } else {
                store.suggestions = []
                selectedSuggestion = -1
                if let active = store.activeTab {
                    store.omniboxText = active.url
                }
            }
        }
    }

    private var userAgentSheet: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("User-Agent")
                    .font(.headline)
                Spacer()
                Button("Reset to Default") {
                    store.setUserAgent("default", reload: reloadOnUAAply)
                    store.userAgentSheetOpen = false
                }
                .buttonStyle(.link)
            }

            Text("Choose a preset or enter a custom User-Agent string reported to servers and navigator.userAgent.")
                .font(.callout)
                .foregroundStyle(.secondary)

            VStack(alignment: .leading, spacing: 6) {
                Text("Presets")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 6) {
                    ForEach(BrowserStore.userAgentPresets) { preset in
                        let selected = customUAInput.trimmingCharacters(in: .whitespacesAndNewlines) == preset.value
                        Button {
                            customUAInput = preset.value
                        } label: {
                            HStack {
                                Text(preset.label)
                                    .font(.system(size: 12, weight: selected ? .semibold : .regular))
                                Spacer()
                                if selected {
                                    Image(systemName: "checkmark")
                                        .font(.system(size: 10, weight: .bold))
                                }
                            }
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .background(
                                RoundedRectangle(cornerRadius: 6)
                                    .fill(selected ? Color.accentColor.opacity(0.16) : Color.primary.opacity(0.05))
                            )
                        }
                        .buttonStyle(.plain)
                    }
                }
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("Custom User-Agent String")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                TextField("Mozilla/5.0 ...", text: $customUAInput, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                    .lineLimit(2...4)
            }

            Toggle("Reload current tab after applying", isOn: $reloadOnUAAply)
                .font(.callout)

            HStack {
                Spacer()
                Button("Cancel") {
                    store.userAgentSheetOpen = false
                }
                .keyboardShortcut(.cancelAction)
                Button("Apply") {
                    store.setUserAgent(customUAInput, reload: reloadOnUAAply)
                    store.userAgentSheetOpen = false
                }
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 520)
    }

    // MARK: - Native macOS Tab Strip

    private var tabBar: some View {
        HStack(spacing: 4) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 4) {
                    ForEach(store.tabs) { tab in
                        tabItem(tab)
                    }
                }
                .padding(.horizontal, 8)
            }
            Button {
                store.newTab()
            } label: {
                Image(systemName: "plus")
                    .font(.system(size: 12, weight: .semibold))
                    .frame(width: 26, height: 24)
            }
            .buttonStyle(.borderless)
            .help("New Tab (⌘T)")
            .padding(.trailing, 8)
        }
        .frame(height: 36)
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private func tabItem(_ tab: TabInfo) -> some View {
        let active = tab.id == store.activeTabID
        return HStack(spacing: 6) {
            if tab.loading {
                ProgressView()
                    .controlSize(.mini)
                    .frame(width: 12, height: 12)
            } else if tab.url.hasPrefix("chromiumgo://"), let logo = BrandAssets.logo {
                Image(nsImage: logo)
                    .resizable()
                    .interpolation(.high)
                    .scaledToFit()
                    .frame(width: 15, height: 15)
            } else {
                Image(systemName: tabIcon(for: tab.url))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
            Text(tab.title.isEmpty ? "New Tab" : tab.title)
                .font(.system(size: 12, weight: active ? .medium : .regular))
                .lineLimit(1)
                .truncationMode(.tail)
                .frame(maxWidth: 160, alignment: .leading)
            Button {
                store.closeTab(id: tab.id)
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(.secondary)
                    .frame(width: 16, height: 16)
            }
            .buttonStyle(.plain)
            .help("Close Tab (⌘W)")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .background(
            RoundedRectangle(cornerRadius: 7)
                .fill(active ? Color(nsColor: .controlBackgroundColor) : Color.clear)
                .shadow(color: active ? .black.opacity(0.08) : .clear, radius: 1, y: 1)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 7)
                .stroke(active ? Color.primary.opacity(0.12) : Color.clear, lineWidth: 1)
        )
        .contentShape(Rectangle())
        .onTapGesture {
            store.selectTab(id: tab.id)
        }
    }

    // MARK: - Toolbar & Omnibox

    private var toolbar: some View {
        HStack(spacing: 6) {
            Button { store.back() } label: {
                Image(systemName: "chevron.left")
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.borderless)
            .disabled(!(store.activeTab?.canGoBack ?? false))
            .help("Back (⌘[ or ⌘←)")

            Button { store.forward() } label: {
                Image(systemName: "chevron.right")
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.borderless)
            .disabled(!(store.activeTab?.canGoForward ?? false))
            .help("Forward (⌘] or ⌘→)")

            Button { store.reloadOrStop() } label: {
                Image(systemName: store.activeTab?.loading == true ? "xmark" : "arrow.clockwise")
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.borderless)
            .help(store.activeTab?.loading == true ? "Stop (⌘. or Esc)" : "Reload (⌘R)")

            // Omnibox
            HStack(spacing: 6) {
                if store.omniboxText.hasPrefix("chromiumgo://"), let logo = BrandAssets.logo {
                    Image(nsImage: logo)
                        .resizable()
                        .interpolation(.high)
                        .scaledToFit()
                        .frame(width: 15, height: 15)
                } else {
                    Image(systemName: omniboxBadge(for: store.omniboxText))
                        .font(.system(size: 11))
                        .foregroundStyle(store.omniboxText.hasPrefix("https://") ? .green : .secondary)
                }

                TextField("Search or enter website name", text: $store.omniboxText)
                    .textFieldStyle(.plain)
                    .font(.system(size: 13))
                    .focused($omniboxFocused)
                    .onChange(of: store.omniboxText) { _, newValue in
                        if omniboxFocused {
                            selectedSuggestion = -1
                            store.updateSuggestions(query: newValue)
                        }
                    }
                    .onSubmit {
                        if selectedSuggestion >= 0 && selectedSuggestion < store.suggestions.count {
                            store.acceptSuggestion(store.suggestions[selectedSuggestion])
                        } else {
                            store.submitOmnibox()
                        }
                        omniboxFocused = false
                    }
                    .onKeyPress(.escape) {
                        omniboxFocused = false
                        return .handled
                    }
                    .onKeyPress(.downArrow) {
                        if !store.suggestions.isEmpty {
                            selectedSuggestion = min(selectedSuggestion + 1, store.suggestions.count - 1)
                            return .handled
                        }
                        return .ignored
                    }
                    .onKeyPress(.upArrow) {
                        if !store.suggestions.isEmpty {
                            selectedSuggestion = max(selectedSuggestion - 1, -1)
                            return .handled
                        }
                        return .ignored
                    }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(
                RoundedRectangle(cornerRadius: 8)
                    .fill(Color(nsColor: .textBackgroundColor))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 8)
                    .stroke(omniboxFocused ? Color.accentColor : Color.primary.opacity(0.15), lineWidth: omniboxFocused ? 2 : 1)
            )

            Button {
                store.toggleBookmark()
            } label: {
                Image(systemName: store.isBookmarked ? "star.fill" : "star")
                    .font(.system(size: 12))
                    .foregroundStyle(store.isBookmarked ? .yellow : .secondary)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.borderless)
            .help("Bookmark This Page (⌘D)")

            Button {
                store.toggleReaderMode()
            } label: {
                Image(systemName: store.readerMode ? "book.fill" : "book")
                    .font(.system(size: 12))
                    .foregroundStyle(store.readerMode ? Color.accentColor : .secondary)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.borderless)
            .help("Toggle Reader Mode (⌥⌘R)")

            Button {
                store.toggleDarkMode()
            } label: {
                Image(systemName: store.darkMode ? "moon.fill" : "moon")
                    .font(.system(size: 12))
                    .foregroundStyle(store.darkMode ? Color.accentColor : .secondary)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.borderless)
            .help("Toggle Dark Mode (⇧⌘K)")

            Button {
                store.toggleAdBlock()
            } label: {
                HStack(spacing: 2) {
                    Image(systemName: store.adBlock ? "shield.fill" : "shield")
                        .font(.system(size: 12))
                        .foregroundStyle(store.adBlock ? .green : .secondary)
                    if store.adBlock && store.blockedCount > 0 {
                        Text("\(store.blockedCount)")
                            .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                            .foregroundStyle(.green)
                    }
                }
                .padding(.horizontal, 4)
                .frame(height: 24)
            }
            .buttonStyle(.borderless)
            .help("Toggle Tracker Blocker (⇧⌘B)")

            if abs(store.zoom - 1.0) > 0.005 {
                Button {
                    store.zoomReset()
                } label: {
                    Text("\(Int((store.zoom * 100).rounded()))%")
                        .font(.system(size: 11, weight: .medium, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 4)
                        .background(
                            RoundedRectangle(cornerRadius: 6)
                                .fill(Color.primary.opacity(0.06))
                        )
                }
                .buttonStyle(.plain)
                .help("Reset Zoom to 100% (⌘0)")
            }

            if !store.buildCommit.isEmpty {
                Text(store.buildCommit)
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 4)
                    .background(
                        RoundedRectangle(cornerRadius: 6)
                            .fill(Color.primary.opacity(0.06))
                    )
                    .help("ChromiumGo build commit")
            }

            let errCount = (store.activeTab?.consoleErrors ?? 0) + (store.activeTab?.networkErrors ?? 0)
            Button {
                store.toggleDevTools()
            } label: {
                HStack(spacing: 4) {
                    Image(systemName: "chevron.left.forwardslash.chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                    if errCount > 0 {
                        Text("\(errCount)")
                            .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                            .foregroundStyle(.white)
                            .padding(.horizontal, 4)
                            .padding(.vertical, 1)
                            .background(Capsule().fill(Color.red))
                    }
                }
                .padding(.horizontal, 7)
                .padding(.vertical, 4)
                .background(
                    RoundedRectangle(cornerRadius: 6)
                        .fill(store.devToolsOpen ? Color.accentColor.opacity(0.18) : Color.primary.opacity(0.06))
                )
                .foregroundStyle(store.devToolsOpen ? Color.accentColor : Color.secondary)
            }
            .buttonStyle(.plain)
            .help("Toggle Developer Tools (⌥⌘I)")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(Color(nsColor: .underPageBackgroundColor))
    }

    private var bookmarksBar: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(store.bookmarks) { bm in
                    Button {
                        store.navigate(bm.url)
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "bookmark.fill")
                                .font(.system(size: 9))
                                .foregroundStyle(.secondary)
                            Text(bm.title)
                                .font(.system(size: 11))
                                .lineLimit(1)
                                .frame(maxWidth: 140, alignment: .leading)
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.05)))
                    }
                    .buttonStyle(.plain)
                    .help(bm.url)
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
        }
        .background(Color(nsColor: .controlBackgroundColor))
    }

    private var findInPageOverlay: some View {
        HStack(spacing: 6) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
            TextField("Find in page (or /regex/)", text: $store.findQuery)
                .textFieldStyle(.plain)
                .font(.system(size: 12))
                .frame(width: 190)
                .focused($findFocused)
                .onChange(of: store.findQuery) { _, _ in
                    store.find(step: 0)
                }
                .onSubmit {
                    store.find(step: 1)
                }
                .onKeyPress(.escape) {
                    store.closeFind()
                    return .handled
                }
            Text(store.findCount > 0 ? "\(store.findActive)/\(store.findCount)" : (store.findQuery.isEmpty ? "" : "0/0"))
                .font(.system(size: 11, design: .monospaced))
                .foregroundStyle(.secondary)
                .frame(minWidth: 34)
            Button { store.find(step: -1) } label: { Image(systemName: "chevron.up").font(.system(size: 11)) }
                .buttonStyle(.borderless)
                .disabled(store.findCount == 0)
            Button { store.find(step: 1) } label: { Image(systemName: "chevron.down").font(.system(size: 11)) }
                .buttonStyle(.borderless)
                .disabled(store.findCount == 0)
            Button { store.closeFind() } label: { Image(systemName: "xmark").font(.system(size: 10)) }
                .buttonStyle(.borderless)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).stroke(Color.primary.opacity(0.15), lineWidth: 1))
        .shadow(radius: 4)
    }

    private var autofillBar: some View {
        HStack(spacing: 6) {
            Image(systemName: "text.cursor")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
            Text("Autofill:")
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(.secondary)
            ForEach(store.autofillItems) { item in
                Button {
                    store.applyAutofill(item.value)
                } label: {
                    Text(item.value)
                        .font(.system(size: 11))
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(RoundedRectangle(cornerRadius: 6).fill(Color.accentColor.opacity(0.14)))
                }
                .buttonStyle(.plain)
            }
            Spacer()
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8))
        .shadow(radius: 3)
    }

    private var devToolsResizeHandle: some View {
        ZStack {
            Color(nsColor: .separatorColor)
                .frame(height: 1)
            Capsule()
                .fill(Color.secondary.opacity(0.45))
                .frame(width: 36, height: 3)
        }
        .frame(height: 7)
        .frame(maxWidth: .infinity)
        .background(Color(nsColor: .windowBackgroundColor))
        .contentShape(Rectangle())
        .gesture(
            DragGesture(minimumDistance: 1)
                .onChanged { value in
                    let next = devToolsHeight - value.translation.height
                    devToolsHeight = min(max(next, 150), 540)
                }
        )
    }

    private var omniboxSuggestionsOverlay: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(store.suggestions.enumerated()), id: \.element.id) { idx, sug in
                let highlighted = idx == selectedSuggestion
                HStack(spacing: 8) {
                    Image(systemName: suggestionIcon(for: sug.kind))
                        .font(.system(size: 12))
                        .foregroundStyle(highlighted ? .white : .secondary)
                        .frame(width: 16)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(sug.title)
                            .font(.system(size: 13, weight: .medium))
                            .foregroundStyle(highlighted ? .white : .primary)
                            .lineLimit(1)
                        Text(sug.url)
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(highlighted ? .white.opacity(0.85) : .secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    Spacer()
                    if sug.kind == "tab" {
                        Text("Switch")
                            .font(.caption2)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(Color.accentColor.opacity(0.2), in: Capsule())
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 7)
                .background(highlighted ? Color.accentColor : Color.clear)
                .contentShape(Rectangle())
                .onTapGesture {
                    omniboxFocused = false
                    store.acceptSuggestion(sug)
                }
            }
        }
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(Color.primary.opacity(0.14), lineWidth: 1))
        .shadow(color: .black.opacity(0.18), radius: 10, y: 4)
        .frame(maxWidth: 760)
    }

    // MARK: - Launch / Load Screen

    private var launchScreen: some View {
        ZStack {
            LinearGradient(
                colors: [
                    Color(red: 0.059, green: 0.090, blue: 0.165),
                    Color(red: 0.043, green: 0.067, blue: 0.125),
                ],
                startPoint: .top,
                endPoint: .bottom
            )
            RadialGradient(
                colors: [
                    Color(red: 0.220, green: 0.741, blue: 0.973).opacity(0.16),
                    Color.clear,
                ],
                center: .center,
                startRadius: 10,
                endRadius: 260
            )
            VStack(spacing: 16) {
                if let logo = BrandAssets.logo {
                    Image(nsImage: logo)
                        .resizable()
                        .interpolation(.high)
                        .scaledToFit()
                        .frame(width: 156, height: 156)
                        .shadow(color: .black.opacity(0.35), radius: 18, y: 8)
                }
                Text("ChromiumGo")
                    .font(.system(size: 28, weight: .bold, design: .rounded))
                    .foregroundStyle(Color(red: 0.973, green: 0.980, blue: 0.988))
                HStack(spacing: 8) {
                    ProgressView()
                        .controlSize(.small)
                        .environment(\.colorScheme, .dark)
                    Text(store.connected ? "Rendering page…" : "Starting pure-Go browser engine…")
                        .font(.system(size: 13))
                        .foregroundStyle(Color(red: 0.580, green: 0.639, blue: 0.722))
                }
                if abs(store.zoom - 1.0) > 0.005 {
                Button {
                    store.zoomReset()
                } label: {
                    Text("\(Int((store.zoom * 100).rounded()))%")
                        .font(.system(size: 11, weight: .medium, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 4)
                        .background(
                            RoundedRectangle(cornerRadius: 6)
                                .fill(Color.primary.opacity(0.06))
                        )
                }
                .buttonStyle(.plain)
                .help("Reset Zoom to 100% (⌘0)")
            }

            if !store.buildCommit.isEmpty {
                    Text("commit \(store.buildCommit)")
                        .font(.system(size: 11, weight: .medium, design: .monospaced))
                        .foregroundStyle(Color(red: 0.490, green: 0.827, blue: 0.988).opacity(0.85))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 4)
                        .background(
                            Capsule()
                                .fill(Color.white.opacity(0.06))
                        )
                }
            }
        }
    }

    private func tabIcon(for url: String) -> String {
        if url.hasPrefix("chromiumgo://") { return "sparkles" }
        if url.hasPrefix("https://") { return "globe" }
        if url.hasPrefix("file://") { return "doc" }
        return "network"
    }

    private func omniboxBadge(for text: String) -> String {
        if text.hasPrefix("https://") { return "lock.fill" }
        if text.hasPrefix("chromiumgo://") { return "sparkles" }
        return "magnifyingglass"
    }

    private func suggestionIcon(for kind: String) -> String {
        switch kind {
        case "search": return "magnifyingglass"
        case "tab": return "macwindow"
        case "history": return "clock"
        case "builtin": return "sparkles"
        default: return "globe"
        }
    }
}
