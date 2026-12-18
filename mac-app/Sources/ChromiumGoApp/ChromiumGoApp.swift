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
                Button("Close Tab") { store.closeTab() }
                    .keyboardShortcut("w", modifiers: .command)
                Divider()
                Button("Open Location…") { store.focusOmnibox() }
                    .keyboardShortcut("l", modifiers: .command)
            }
            CommandMenu("Navigation") {
                Button("Back") { store.back() }
                    .keyboardShortcut("[", modifiers: .command)
                Button("Forward") { store.forward() }
                    .keyboardShortcut("]", modifiers: .command)
                Button("Reload Page") { store.reloadOrStop() }
                    .keyboardShortcut("r", modifiers: .command)
                Divider()
                Button("Show History") { store.newTab(url: "chromiumgo://history") }
                    .keyboardShortcut("y", modifiers: .command)
            }
            CommandMenu("Tabs") {
                Button("Next Tab") { store.nextTab() }
                    .keyboardShortcut("]", modifiers: [.command, .shift])
                Button("Previous Tab") { store.prevTab() }
                    .keyboardShortcut("[", modifiers: [.command, .shift])
                Divider()
                ForEach(1..<10, id: \.self) { n in
                    Button("Tab \(n)") { store.selectTabIndex(n - 1) }
                        .keyboardShortcut(KeyEquivalent(Character("\(n)")), modifiers: .command)
                }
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

    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.regular)
        if let icon = BrandAssets.appIcon {
            NSApp.applicationIconImage = icon
        }
        NSApp.activate(ignoringOtherApps: true)
    }

    func applicationWillTerminate(_ notification: Notification) {
        store?.shutdown()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        true
    }
}
