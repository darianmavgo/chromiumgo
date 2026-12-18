import AppKit
import ChromiumGoKit
import QuartzCore
import SwiftUI

/// Native AppKit NSView presenting the Go engine's rendered RGBA CGImage at
/// Retina scale and forwarding mouse clicks, Cmd+Click, hover, smooth trackpad
/// scroll, keyboard events, and live resize to the Go process over UILink.
struct PageViewportView: NSViewRepresentable {
    let store: BrowserStore

    func makeNSView(context: Context) -> PageCanvasNSView {
        let view = PageCanvasNSView()
        view.store = store
        return view
    }

    func updateNSView(_ nsView: PageCanvasNSView, context: Context) {
        nsView.store = store
        nsView.updateImage(store.pageImage, scale: store.pageScale)
        nsView.updateCursor(store.cursorKind)
    }
}

final class PageCanvasNSView: NSView {
    weak var store: BrowserStore?
    private var trackingArea: NSTrackingArea?
    private var currentCursor: NSCursor = .arrow
    private var lastSentSize: CGSize = .zero
    private var lastSentScale: CGFloat = 0

    override var isFlipped: Bool { true }
    override var acceptsFirstResponder: Bool { true }

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        wantsLayer = true
        layer?.backgroundColor = NSColor.white.cgColor
        layer?.contentsGravity = .topLeft
        layer?.magnificationFilter = .nearest
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) not supported")
    }

    func updateImage(_ img: CGImage?, scale: Double) {
        guard let layer else { return }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        layer.contents = img
        layer.contentsScale = CGFloat(scale > 0 ? scale : 2.0)
        CATransaction.commit()
    }

    func updateCursor(_ kind: String) {
        let next: NSCursor
        switch kind {
        case "pointer": next = .pointingHand
        case "text": next = .iBeam
        default: next = .arrow
        }
        if next !== currentCursor {
            currentCursor = next
            window?.invalidateCursorRects(for: self)
            next.set()
        }
    }

    override func resetCursorRects() {
        addCursorRect(bounds, cursor: currentCursor)
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let existing = trackingArea { removeTrackingArea(existing) }
        let area = NSTrackingArea(
            rect: bounds,
            options: [.mouseMoved, .mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect],
            owner: self,
            userInfo: nil
        )
        addTrackingArea(area)
        trackingArea = area
    }

    override func setFrameSize(_ newSize: NSSize) {
        super.setFrameSize(newSize)
        notifyResize()
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        notifyResize()
    }

    override func viewDidChangeBackingProperties() {
        super.viewDidChangeBackingProperties()
        notifyResize()
    }

    private func notifyResize() {
        let w = Int(bounds.width.rounded())
        let h = Int(bounds.height.rounded())
        let scale = window?.backingScaleFactor ?? NSScreen.main?.backingScaleFactor ?? 2.0
        guard w >= 100, h >= 100 else { return }
        if CGSize(width: w, height: h) == lastSentSize && scale == lastSentScale { return }
        lastSentSize = CGSize(width: w, height: h)
        lastSentScale = scale
        Task { @MainActor [weak self] in
            self?.store?.resizeViewport(width: w, height: h, scale: Double(scale))
        }
    }

    override func mouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        let pt = convert(event.locationInWindow, from: nil)
        let openNewTab = event.modifierFlags.contains(.command)
        Task { @MainActor [weak self] in
            self?.store?.click(x: Double(pt.x), y: Double(pt.y), button: 1, openInNewTab: openNewTab)
        }
    }

    override func otherMouseDown(with event: NSEvent) {
        if event.buttonNumber == 2 {
            let pt = convert(event.locationInWindow, from: nil)
            Task { @MainActor [weak self] in
                self?.store?.click(x: Double(pt.x), y: Double(pt.y), button: 2, openInNewTab: true)
            }
        }
    }

    override func mouseMoved(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        Task { @MainActor [weak self] in
            self?.store?.hover(x: Double(pt.x), y: Double(pt.y))
        }
    }

    override func mouseExited(with event: NSEvent) {
        Task { @MainActor [weak self] in
            self?.store?.hover(x: -1, y: -1)
        }
    }

    override func scrollWheel(with event: NSEvent) {
        // Precise trackpad deltas come in points; notched mice use line units.
        let dy: Double
        if event.hasPreciseScrollingDeltas {
            dy = Double(-event.scrollingDeltaY)
        } else {
            dy = Double(-event.scrollingDeltaY) * 24.0
        }
        guard abs(dy) > 0.1 else { return }
        Task { @MainActor [weak self] in
            self?.store?.scroll(dx: Double(-event.scrollingDeltaX), dy: dy)
        }
    }

    @objc func paste(_ sender: Any?) {
        if let text = NSPasteboard.general.string(forType: .string), !text.isEmpty {
            Task { @MainActor [weak self] in
                self?.store?.paste(text: text)
            }
        }
    }

    override func keyDown(with event: NSEvent) {
        let mods = event.modifierFlags
        let ctrl = mods.contains(.control)
        let alt = mods.contains(.option)
        let shift = mods.contains(.shift)
        let meta = mods.contains(.command)

        if meta && !ctrl && !alt && event.charactersIgnoringModifiers?.lowercased() == "v" {
            if let text = NSPasteboard.general.string(forType: .string), !text.isEmpty {
                Task { @MainActor [weak self] in
                    self?.store?.paste(text: text)
                }
            }
            return
        }

        let name: String?
        switch event.keyCode {
        case 36, 76: name = "Enter"
        case 51: name = "Backspace"
        case 117: name = "Delete"
        case 53: name = "Escape"
        case 48: name = "Tab"
        case 123: name = "Left"
        case 124: name = "Right"
        case 125: name = "Down"
        case 126: name = "Up"
        case 115: name = "Home"
        case 119: name = "End"
        case 116: name = "PageUp"
        case 121: name = "PageDown"
        case 96: name = "F5"
        default: name = nil
        }

        let rune: String? = (name == nil) ? ((ctrl || meta) ? event.charactersIgnoringModifiers : event.characters) : nil
        Task { @MainActor [weak self] in
            self?.store?.keyPress(rune: rune, name: name, ctrl: ctrl, alt: alt, shift: shift, meta: meta)
        }
    }
}
