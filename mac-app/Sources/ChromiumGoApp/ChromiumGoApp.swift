import AppKit
import ChromiumGoKit
import SwiftUI

@main
struct ChromiumGoApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var appDelegate
    @State private var store = BrowserStore()

    var body: some Scene {
        WindowGroup {
            BrowserWindowView(store: store)
                .frame(minWidth: 760, minHeight: 520)
                .navigationTitle(store.windowTitle)
                .onAppear {
                    appDelegate.store = store
                    let args = Array(CommandLine.arguments.dropFirst()).filter { !$0.hasPrefix("-") }
                    let initialURL = args.first ?? ""
                    let scale = NSScreen.main?.backingScaleFactor ?? 2.0
                    store.start(initialURL: initialURL, width: 1200, height: 760, scale: Double(scale))
                }
        }
        .defaultSize(width: 1200, height: 840)
        .commands {
            CommandGroup(replacing: .newItem) {
                Button("New Tab") { store.newTab() }
                    .keyboardShortcut("t", modifiers: .command)
                Button("Reopen Closed Tab") { store.reopenClosedTab() }
                    .keyboardShortcut("t", modifiers: [.command, .shift])
                Divider()
                Button("Open Location…") { store.focusOmnibox() }
                    .keyboardShortcut("l", modifiers: .command)
                Button("Find in Page…") { store.openFind() }
                    .keyboardShortcut("f", modifiers: .command)
                Button("Bookmark This Page") { store.toggleBookmark() }
                    .keyboardShortcut("d", modifiers: .command)
                Divider()
                Button("Close Tab") { store.closeTab() }
                    .keyboardShortcut("w", modifiers: .command)
                Button("Close Window") { NSApp.keyWindow?.performClose(nil) }
                    .keyboardShortcut("w", modifiers: [.command, .shift])
            }
            CommandGroup(after: .toolbar) {
                Button("Stop") { store.stop() }
                    .keyboardShortcut(".", modifiers: .command)
                Button("Reload This Page") { store.reload() }
                    .keyboardShortcut("r", modifiers: .command)
                Button("Force Reload This Page") { store.reload() }
                    .keyboardShortcut("r", modifiers: [.command, .shift])
                Divider()
                Button("Actual Size") { store.zoomReset() }
                    .keyboardShortcut("0", modifiers: .command)
                Button("Zoom In") { store.zoomIn() }
                    .keyboardShortcut("=", modifiers: .command)
                Button("Zoom Out") { store.zoomOut() }
                    .keyboardShortcut("-", modifiers: .command)
                Divider()
                Button("Toggle Reader Mode") { store.toggleReaderMode() }
                    .keyboardShortcut("r", modifiers: [.command, .option])
                Button("Toggle Dark Mode") { store.toggleDarkMode() }
                    .keyboardShortcut("k", modifiers: [.command, .shift])
                Button("Toggle Tracker Blocker") { store.toggleAdBlock() }
                    .keyboardShortcut("b", modifiers: [.command, .shift])
                Button("Copy Focused / Page Text") {
                    Task {
                        if let txt = await store.fetchCopyText(), !txt.isEmpty {
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(txt, forType: .string)
                        }
                    }
                }
                .keyboardShortcut("c", modifiers: [.command, .shift])
            }
            CommandMenu("History") {
                Button("Home") { store.goHome() }
                    .keyboardShortcut("h", modifiers: [.command, .shift])
                Button("Back") { store.back() }
                    .keyboardShortcut("[", modifiers: .command)
                Button("Forward") { store.forward() }
                    .keyboardShortcut("]", modifiers: .command)
                Divider()
                Button("Reopen Closed Tab") { store.reopenClosedTab() }
                Button("Show Full History") { store.newTab(url: "chromiumgo://history") }
                    .keyboardShortcut("y", modifiers: .command)
            }
            CommandMenu("Tab") {
                Button("Select Next Tab") { store.nextTab() }
                    .keyboardShortcut(.rightArrow, modifiers: [.command, .option])
                Button("Select Previous Tab") { store.prevTab() }
                    .keyboardShortcut(.leftArrow, modifiers: [.command, .option])
                Button("Duplicate Tab") { store.duplicateTab() }
                Divider()
                ForEach(1..<9, id: \.self) { n in
                    Button("Tab \(n)") { store.selectTabIndex(n - 1) }
                        .keyboardShortcut(KeyEquivalent(Character("\(n)")), modifiers: .command)
                }
                Button("Last Tab") { store.selectLastTab() }
                    .keyboardShortcut("9", modifiers: .command)
            }
            CommandMenu("Developer") {
                Button("Toggle Developer Tools") { store.toggleDevTools() }
                    .keyboardShortcut("i", modifiers: [.command, .option])
                Button("JavaScript Console") { store.openDevTools(tab: "console", focusConsole: true) }
                    .keyboardShortcut("j", modifiers: [.command, .option])
                Button("Inspect Elements") { store.openDevTools(tab: "elements") }
                    .keyboardShortcut("c", modifiers: [.command, .option])
                Button("Network Inspector") { store.openDevTools(tab: "network") }
                    .keyboardShortcut("e", modifiers: [.command, .option])
                Divider()
                Menu("User Agent") {
                    ForEach(BrowserStore.userAgentPresets) { preset in
                        Button {
                            store.setUserAgent(preset.id == "chromiumgo" ? "default" : preset.id, reload: true)
                        } label: {
                            if store.userAgent == preset.value {
                                Label(preset.label, systemImage: "checkmark")
                            } else {
                                Text(preset.label)
                            }
                        }
                    }
                    Divider()
                    Button("Custom User Agent…") {
                        store.userAgentSheetOpen = true
                    }
                }
                Button("Configure User Agent…") {
                    store.userAgentSheetOpen = true
                }
                .keyboardShortcut("u", modifiers: [.command, .option])
                Divider()
                Button("Copy Diagnostics Report") {
                    Task {
                        if let md = await store.fetchDiagnosticsReport() {
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(md, forType: .string)
                        }
                    }
                }
                .keyboardShortcut("d", modifiers: [.command, .shift])
            }
        }
    }
}

@MainActor
enum BrandAssets {
    static let appIcon: NSImage? = loadImage(named: "AppIcon", ext: "icns") ?? loadImage(named: "logo", ext: "png")
    static let logo: NSImage? = loadImage(named: "logo", ext: "png") ?? loadImage(named: "AppIcon", ext: "icns")

    private static func loadImage(named name: String, ext: String) -> NSImage? {
        if let url = Bundle.main.url(forResource: name, withExtension: ext),
           let img = NSImage(contentsOf: url) {
            return img
        }
        let fileName = "\(name).\(ext)"
        let fm = FileManager.default
        let cwd = URL(fileURLWithPath: fm.currentDirectoryPath)
        var candidates: [URL] = [
            cwd.appendingPathComponent("mac-app/Resources/\(fileName)"),
            cwd.appendingPathComponent("Resources/\(fileName)"),
        ]
        var dir = Bundle.main.bundleURL
        for _ in 0..<5 {
            candidates.append(dir.appendingPathComponent("Resources/\(fileName)"))
            candidates.append(dir.appendingPathComponent("mac-app/Resources/\(fileName)"))
            dir.deleteLastPathComponent()
        }
        for url in candidates where fm.fileExists(atPath: url.path) {
            if let img = NSImage(contentsOf: url) {
                return img
            }
        }
        return nil
    }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    weak var store: BrowserStore?
    private var keyMonitor: Any?

    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.regular)
        if let icon = BrandAssets.appIcon {
            NSApp.applicationIconImage = icon
        }
        installChromeKeyMonitor()
        NSApp.activate(ignoringOtherApps: true)
    }

    func applicationWillTerminate(_ notification: Notification) {
        if let keyMonitor {
            NSEvent.removeMonitor(keyMonitor)
            self.keyMonitor = nil
        }
        store?.shutdown()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        true
    }

    /// Handles Chrome-on-macOS alternate shortcuts that cannot share a single
    /// menu item keyEquivalent (Ctrl+Tab, Ctrl+Shift+Tab, Cmd+Shift+[/],
    /// Ctrl+PageUp/PageDown, Opt+Cmd+F, Cmd++ / numpad zoom, F12, Opt+Return
    /// in Omnibox, Cmd+K in Console, and Cmd+Arrow when not editing text).
    private func installChromeKeyMonitor() {
        keyMonitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            guard let self, let store = self.store else { return event }
            return self.handleChromeKeyEvent(event, store: store) ? nil : event
        }
    }

    private func handleChromeKeyEvent(_ event: NSEvent, store: BrowserStore) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .option, .control, .shift])
        let chars = event.charactersIgnoringModifiers?.lowercased() ?? ""
        let responder = event.window?.firstResponder
        let isEditingText = responder is NSTextView
        let isPageCanvas = responder is PageCanvasNSView

        // Ctrl+Tab / Ctrl+Shift+Tab -> Next / Previous Tab
        if event.keyCode == 48 {
            if flags == .control {
                store.nextTab()
                return true
            }
            if flags == [.control, .shift] {
                store.prevTab()
                return true
            }
        }

        // Ctrl+PageDown / Ctrl+PageUp -> Next / Previous Tab
        if flags == .control {
            if event.keyCode == 121 { // PageDown
                store.nextTab()
                return true
            }
            if event.keyCode == 116 { // PageUp
                store.prevTab()
                return true
            }
        }

        // Cmd+Shift+] / Cmd+Shift+[ -> Next / Previous Tab (Chrome + Safari Mac)
        if flags == [.command, .shift] {
            if chars == "]" || chars == "}" {
                store.nextTab()
                return true
            }
            if chars == "[" || chars == "{" {
                store.prevTab()
                return true
            }
        }

        // Opt+Cmd+F -> Focus Omnibox (Chrome Mac "Search the Web")
        if flags == [.command, .option] && chars == "f" {
            store.focusOmnibox()
            return true
        }

        // Cmd++ (Shift+Cmd+=) or Numpad Cmd++ / Cmd+- / Cmd+0 -> Zoom
        if flags == [.command, .shift] && (chars == "+" || chars == "=") {
            store.zoomIn()
            return true
        }
        if flags == .command {
            switch event.keyCode {
            case 69: // Numpad +
                store.zoomIn()
                return true
            case 78: // Numpad -
                store.zoomOut()
                return true
            case 82: // Numpad 0
                store.zoomReset()
                return true
            default:
                break
            }
        }

        // F12 -> Toggle Developer Tools
        if event.keyCode == 111 && flags.isEmpty {
            store.toggleDevTools()
            return true
        }

        // Opt+Return in Omnibox -> Open URL/search in new tab
        if (event.keyCode == 36 || event.keyCode == 76) && flags == .option && store.isEditingOmnibox {
            store.submitOmniboxInNewTab()
            return true
        }

        // Cmd+K in DevTools Console -> Clear Console
        if flags == .command && chars == "k" && store.devToolsOpen && store.devToolsTab == "console" && !store.isEditingOmnibox {
            store.clearDevTools(target: "console")
            return true
        }

        // When neither an NSTextView nor PageCanvasNSView has focus, handle Cmd+Arrow & Esc directly.
        if !isEditingText && !isPageCanvas {
            if flags == .command {
                switch event.keyCode {
                case 123: // Left
                    store.back()
                    return true
                case 124: // Right
                    store.forward()
                    return true
                case 126: // Up
                    store.keyPress(name: "Home")
                    return true
                case 125: // Down
                    store.keyPress(name: "End")
                    return true
                default:
                    break
                }
            }
            if event.keyCode == 53 && flags.isEmpty && store.activeTab?.loading == true {
                store.stop()
                return true
            }
        }

        return false
    }
}
