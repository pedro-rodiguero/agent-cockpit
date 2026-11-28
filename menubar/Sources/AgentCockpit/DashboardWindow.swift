import AppKit
import SwiftTerm

/// The dashboard in a window of its own: a terminal view running `cockpit`, so the dashboard is an app
/// with its own Dock icon and ⌘Tab entry instead of one more Terminal tab.
///
/// While the window is open the app is a regular app; when it closes the app goes back to living only
/// in the menu bar. Closing the window stops the dashboard but not the panes, which belong to
/// `cockpit serve`.
final class DashboardWindow: NSObject, NSWindowDelegate, LocalProcessTerminalViewDelegate {
    private let cockpit: String
    private let settings: CockpitSettings
    private var window: NSWindow?
    private var terminal: LocalProcessTerminalView?
    private var blur: NSVisualEffectView?
    /// The strip behind the title bar, tinted like the terminal's background so a translucent window
    /// reads as one surface.
    private var titleTint: NSView?
    private var appearanceObservation: NSKeyValueObservation?
    /// What the dashboard was last told about where the window is, so each change is sent once.
    private var toldPlace: WindowPlace = .front

    init(cockpit: String, settings: CockpitSettings) {
        self.cockpit = cockpit
        self.settings = settings
    }

    var isOpen: Bool { window != nil }

    /// Whether the window is the one taking keys.
    var isKey: Bool { window?.isKeyWindow ?? false }

    /// Brings the window to the front, starting the dashboard if it is not running. A session to select
    /// goes to a dashboard started now; a running one is told with `cockpit select`.
    func show(select session: String? = nil) {
        if window == nil {
            open(select: session)
        }
        NSApp.setActivationPolicy(.regular)
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }

    /// Starts the dashboard again, for settings it reads only at startup (accounts, sources). Panes are
    /// unaffected: they live in the pane server.
    func restart() {
        guard let w = window, let old = terminal else { return }
        old.processDelegate = nil
        old.terminate()
        let t = makeTerminal(frame: old.frame)
        old.removeFromSuperview()
        place(t, in: w)
        terminal = t
        apply()
        start(t)
        toldPlace = .front
        w.makeFirstResponder(t)
    }

    private func open(select session: String?) {
        let frame = NSRect(x: 0, y: 0, width: 1440, height: 880)
        // Full-size content: the blur runs under the title bar too, so a translucent window has no bare
        // strip of desktop at the top.
        let w = NSWindow(contentRect: frame, styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
                         backing: .buffered, defer: false)
        w.title = "Agent Cockpit"
        w.isReleasedWhenClosed = false
        w.titlebarAppearsTransparent = true
        w.delegate = self
        w.center()
        w.setFrameAutosaveName("Dashboard")

        // Behind the terminal, a blur of the desktop, seen where the terminal's background is translucent.
        let container = NSView(frame: frame)
        let effect = NSVisualEffectView(frame: frame)
        effect.autoresizingMask = [.width, .height]
        effect.blendingMode = .behindWindow
        effect.material = .underWindowBackground
        effect.state = .active
        container.addSubview(effect)
        let tint = NSView()
        tint.wantsLayer = true
        tint.translatesAutoresizingMaskIntoConstraints = false
        container.addSubview(tint)
        w.contentView = container
        if let guide = w.contentLayoutGuide as? NSLayoutGuide {
            NSLayoutConstraint.activate([
                tint.topAnchor.constraint(equalTo: container.topAnchor),
                tint.leadingAnchor.constraint(equalTo: container.leadingAnchor),
                tint.trailingAnchor.constraint(equalTo: container.trailingAnchor),
                tint.bottomAnchor.constraint(equalTo: guide.topAnchor),
            ])
        }
        let t = makeTerminal(frame: frame)
        place(t, in: w)
        titleTint = tint

        window = w
        terminal = t
        blur = effect
        apply()
        appearanceObservation = NSApp.observe(\.effectiveAppearance) { [weak self] _, _ in
            DispatchQueue.main.async { self?.apply() }
        }
        start(t, select: session)
        w.makeFirstResponder(t)
    }

    /// Puts the terminal in the window below the title bar.
    private func place(_ t: LocalProcessTerminalView, in w: NSWindow) {
        guard let container = w.contentView, let guide = w.contentLayoutGuide as? NSLayoutGuide else { return }
        t.translatesAutoresizingMaskIntoConstraints = false
        container.addSubview(t)
        NSLayoutConstraint.activate([
            t.topAnchor.constraint(equalTo: guide.topAnchor),
            t.leadingAnchor.constraint(equalTo: container.leadingAnchor),
            t.trailingAnchor.constraint(equalTo: container.trailingAnchor),
            t.bottomAnchor.constraint(equalTo: container.bottomAnchor),
        ])
        // The GPU draws the dashboard. SwiftTerm's CoreGraphics renderer redraws every row between the
        // first and last that changed, so a frame touching the clock and a card near the bottom
        // repainted the whole window on the CPU: most of a core while agents print. Without Metal the
        // view keeps that renderer.
        do {
            try t.setUseMetal(true)
        } catch {
            NSLog("Agent Cockpit: Metal rendering unavailable, drawing on the CPU: \(error)")
        }
    }

    private func makeTerminal(frame: NSRect) -> LocalProcessTerminalView {
        let t = DropTerminalView(frame: frame)
        t.autoresizingMask = [.width, .height]
        t.processDelegate = self
        t.optionAsMetaKey = false // option types accented characters, as in any Mac text field
        return t
    }

    private func start(_ t: LocalProcessTerminalView, select session: String? = nil) {
        // A login shell gives cockpit the PATH the person's shell has (agents, external sources),
        // which an app started by launchd does not.
        let shell = ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh"
        var command = "exec \(shellQuoted(cockpit))"
        if let session { command += " -select \(shellQuoted(session))" }
        t.startProcess(executable: shell, args: ["-l", "-c", command],
                       environment: environment(), execName: "-" + (shell as NSString).lastPathComponent)
    }

    /// Applies the appearance settings: theme colors, background opacity and blur, font. cockpit itself
    /// picks the theme up on its next collection pass.
    func apply() {
        guard let w = window, let t = terminal else { return }
        let theme = Theme.current(settings.theme)
        let opacity = settings.opacity
        w.appearance = NSAppearance(named: theme.dark ? .darkAqua : .aqua)
        w.isOpaque = opacity >= 1
        w.backgroundColor = opacity >= 1 ? theme.background : .clear
        blur?.isHidden = opacity >= 1 || !settings.blur
        titleTint?.layer?.backgroundColor = theme.background.withAlphaComponent(min(opacity, 1)).cgColor
        t.nativeForegroundColor = theme.ink
        t.nativeBackgroundColor = theme.background
        t.backgroundOpacity = opacity
        t.caretColor = theme.gold
        let size = CGFloat(settings.fontSize)
        let font = settings.font.isEmpty ? nil : NSFont(name: settings.font, size: size)
        let wanted = font ?? NSFont.monospacedSystemFont(ofSize: size, weight: .regular)
        if t.font != wanted { t.font = wanted }
    }

    /// The dashboard's environment: the app's own, with what a terminal would announce. TERM_PROGRAM
    /// tells cockpit it may use 24-bit color, and that a translucent window is this one.
    private func environment() -> [String] {
        var env = ProcessInfo.processInfo.environment
        env["TERM"] = "xterm-256color"
        env["COLORTERM"] = "truecolor"
        env["TERM_PROGRAM"] = "agent-cockpit"
        env["LANG"] = env["LANG"] ?? "en_US.UTF-8"
        return env.map { "\($0.key)=\($0.value)" }
    }

    // MARK: Where the window is

    /// Where the window is, as the dashboard draws for it: at full rate in front, slowly when it shows
    /// behind other windows, and not at all when nobody can see it. SwiftTerm lays out every row between
    /// the first and the last that changed for each frame, which for the dashboard (a header at the top,
    /// cards everywhere) is nearly the whole window, ten times a second while agents print. A window
    /// left open behind others or minimized kept a core busy and the Mac hot for hours.
    enum WindowPlace: String {
        case front = "\u{1b}[I"     // focus in, as xterm reports it
        case behind = "\u{1b}[O"    // focus out
        case hidden = "\u{1b}[1O"   // cockpit's own variant: nobody can see the window
    }

    /// Tells the dashboard where the window is now, when that changed. The bytes go to cockpit's input
    /// directly, not through the view, which would treat them as typing.
    private func tellPlace() {
        guard let w = window, let t = terminal, t.process?.running == true else { return }
        let place: WindowPlace
        if w.isMiniaturized || !w.occlusionState.contains(.visible) {
            place = .hidden
        } else if w.isKeyWindow {
            place = .front
        } else {
            place = .behind
        }
        guard place != toldPlace else { return }
        toldPlace = place
        t.process.send(data: ArraySlice(Array(place.rawValue.utf8)))
    }

    func windowDidChangeOcclusionState(_ notification: Notification) { tellPlace() }
    func windowDidBecomeKey(_ notification: Notification) { tellPlace() }
    func windowDidResignKey(_ notification: Notification) { tellPlace() }
    func windowDidMiniaturize(_ notification: Notification) { tellPlace() }
    func windowDidDeminiaturize(_ notification: Notification) { tellPlace() }

    // MARK: NSWindowDelegate

    func windowWillClose(_ notification: Notification) {
        appearanceObservation = nil
        terminal?.processDelegate = nil
        terminal?.terminate()
        terminal = nil
        toldPlace = .front
        blur = nil
        titleTint = nil
        window = nil
        NSApp.setActivationPolicy(.accessory)
    }

    // MARK: LocalProcessTerminalViewDelegate

    func sizeChanged(source: LocalProcessTerminalView, newCols: Int, newRows: Int) {}

    func setTerminalTitle(source: LocalProcessTerminalView, title: String) {}

    func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}

    /// The dashboard quit (q): the window has nothing left to show.
    func processTerminated(source: TerminalView, exitCode: Int32?) {
        DispatchQueue.main.async { [weak self] in self?.window?.close() }
    }
}

/// The dashboard's own colors (internal/tui/theme.go), so the window around the terminal matches it.
struct Theme {
    let dark: Bool
    let background, ink, gold: NSColor

    static let darkTheme = Theme(dark: true, background: rgb(0x14, 0x11, 0x0c), ink: rgb(0xe9, 0xdf, 0xc9), gold: rgb(0xc0, 0x8a, 0x2e))
    static let lightTheme = Theme(dark: false, background: rgb(0xf6, 0xf1, 0xe6), ink: rgb(0x2a, 0x23, 0x18), gold: rgb(0x96, 0x64, 0x10))

    /// The theme a setting names; "system" follows the system's appearance.
    static func current(_ setting: String) -> Theme {
        switch setting {
        case "light": return lightTheme
        case "system":
            return NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? darkTheme : lightTheme
        default: return darkTheme
        }
    }

    private static func rgb(_ r: Int, _ g: Int, _ b: Int) -> NSColor {
        NSColor(srgbRed: CGFloat(r) / 255, green: CGFloat(g) / 255, blue: CGFloat(b) / 255, alpha: 1)
    }
}

/// s quoted for a POSIX shell.
func shellQuoted(_ s: String) -> String {
    "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'"
}
