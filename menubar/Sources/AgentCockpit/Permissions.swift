import AppKit
import Carbon
import Security
import SwiftUI
import UserNotifications

/// What macOS asks the person before cockpit can do its work: read the folders sessions run in, reach
/// their Terminal and iTerm2 tabs, and notify. Asked on demand, these come one dialog at a time, whenever
/// something first touches them; here they are asked together, one after the other, once.
enum Permission: Hashable {
    case folder(String)              // under the home folder: Desktop, Documents, Downloads
    case automation(String, String)  // app name, bundle id
    case notifications

    var title: String {
        switch self {
        case .folder(let name): return name + " folder"
        case .automation(let name, _): return "Control " + name
        case .notifications: return "Notifications"
        }
    }

    var why: String {
        switch self {
        case .folder: return "Sessions and panes that work in it"
        case .automation: return "Go to a session's tab (o) and name the tabs"
        case .notifications: return "Tell you when a session waits or finishes"
        }
    }
}

enum Grant: String, Codable {
    case unknown, allowed, denied, notRunning

    var label: String {
        switch self {
        case .unknown: return "not asked"
        case .allowed: return "allowed"
        case .denied: return "denied"
        case .notRunning: return "open the app to ask"
        }
    }
}

final class Permissions: ObservableObject {
    @Published var grants: [Permission: Grant] = [:]
    @Published var asking = false
    @Published var fullDiskAccess = false
    let all: [Permission]
    private let home = FileManager.default.homeDirectoryForCurrentUser

    init() {
        var list: [Permission] = ["Desktop", "Documents", "Downloads"].map { .folder($0) }
        list.append(.automation("Terminal", "com.apple.Terminal"))
        if NSWorkspace.shared.urlForApplication(withBundleIdentifier: "com.googlecode.iterm2") != nil {
            list.append(.automation("iTerm2", "com.googlecode.iterm2"))
        }
        list.append(.notifications)
        all = list
        refresh()
    }

    /// The app's identity as macOS keeps permissions for it: its designated requirement. An ad-hoc
    /// signature names one build's hash, so each rebuild is a new app that has been granted nothing.
    static var identity: String {
        var code: SecCode?
        var staticCode: SecStaticCode?
        var req: SecRequirement?
        var text: CFString?
        guard SecCodeCopySelf([], &code) == errSecSuccess, let code,
              SecCodeCopyStaticCode(code, [], &staticCode) == errSecSuccess, let staticCode,
              SecCodeCopyDesignatedRequirement(staticCode, [], &req) == errSecSuccess, let req,
              SecRequirementCopyString(req, [], &text) == errSecSuccess, let text else { return "" }
        return text as String
    }

    static var adHoc: Bool { identity.hasPrefix("cdhash") }

    private static let offeredKey = "permissionsOfferedFor"

    /// Whether to offer the permissions at launch: once for each identity the app has had.
    static var shouldOffer: Bool { UserDefaults.standard.string(forKey: offeredKey) != identity }

    static func markOffered() { UserDefaults.standard.set(identity, forKey: offeredKey) }

    /// Reads what can be known without asking: notifications, automation, and Full Disk Access, which
    /// covers every folder. Whether a folder is allowed cannot be read without asking for it.
    func refresh() {
        fullDiskAccess = FileManager.default.isReadableFile(
            atPath: home.appendingPathComponent("Library/Application Support/com.apple.TCC/TCC.db").path)
        for p in all {
            switch p {
            case .folder:
                if fullDiskAccess { grants[p] = .allowed } else if grants[p] == nil { grants[p] = .unknown }
            case .automation(_, let id):
                let g = automation(id, ask: false)
                grants[p] = g
            case .notifications:
                UNUserNotificationCenter.current().getNotificationSettings { s in
                    let g: Grant = switch s.authorizationStatus {
                    case .authorized, .provisional: .allowed
                    case .denied: .denied
                    default: .unknown
                    }
                    DispatchQueue.main.async { self.grants[.notifications] = g }
                }
            }
        }
    }

    /// Asks for everything not yet allowed, one after the other: macOS shows a dialog for each and the
    /// next waits for the answer to the last.
    func askAll(done: @escaping () -> Void = {}) {
        guard !asking else { return }
        asking = true
        let pending = all.filter { grants[$0] != .allowed }
        log("Allow All: asking for \(pending.map(\.title).joined(separator: ", "))")
        DispatchQueue.global(qos: .userInitiated).async {
            for p in pending {
                let g = self.ask(p)
                DispatchQueue.main.async { self.grants[p] = g }
            }
            DispatchQueue.main.async {
                self.asking = false
                Permissions.markOffered()
                done()
            }
        }
    }

    private func ask(_ p: Permission) -> Grant {
        switch p {
        case .folder(let name):
            do {
                _ = try FileManager.default.contentsOfDirectory(atPath: home.appendingPathComponent(name).path)
                log("\(p.title): allowed")
                return .allowed
            } catch let e as NSError where e.domain == NSCocoaErrorDomain && e.code == NSFileReadNoSuchFileError {
                log("\(p.title): no such folder")
                return .allowed // nothing there to protect
            } catch {
                log("\(p.title): \(error)")
                return .denied
            }
        case .automation(let name, let id):
            // macOS asks only while the app runs: one that is not running is started hidden, asked, and
            // quit again.
            var started: NSRunningApplication?
            if automation(id, ask: false) == .notRunning {
                started = launchHidden(id)
                log("Control \(name): started it hidden: \(started != nil)")
            }
            let g = automation(id, ask: true)
            started?.terminate()
            return g
        case .notifications:
            let done = DispatchSemaphore(value: 0)
            var ok = false
            UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { granted, _ in
                ok = granted
                done.signal()
            }
            done.wait()
            log("Notifications: \(ok)")
            return ok ? .allowed : .denied
        }
    }

    /// Starts the app with bundle id `id` without bringing it forward, and waits until it can take
    /// Apple events. Nil when it could not be started.
    private func launchHidden(_ id: String) -> NSRunningApplication? {
        guard let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: id) else { return nil }
        let config = NSWorkspace.OpenConfiguration()
        config.activates = false
        config.hides = true
        let done = DispatchSemaphore(value: 0)
        var app: NSRunningApplication?
        NSWorkspace.shared.openApplication(at: url, configuration: config) { a, _ in
            app = a
            done.signal()
        }
        guard done.wait(timeout: .now() + 10) == .success, let app else { return nil }
        for _ in 0..<50 where !app.isFinishedLaunching {
            Thread.sleep(forTimeInterval: 0.1)
        }
        return app
    }

    /// Notes each answer in ~/Library/Logs/AgentCockpit/permissions.log: macOS keeps its own record of
    /// them out of reach, and this is what shows why one did not come out as expected.
    private func log(_ line: String) {
        let dir = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Logs/AgentCockpit")
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appendingPathComponent("permissions.log")
        let text = ISO8601DateFormatter().string(from: Date()) + " " + line + "\n"
        if let h = try? FileHandle(forWritingTo: file) {
            h.seekToEndOfFile()
            h.write(Data(text.utf8))
            try? h.close()
        } else {
            try? text.write(to: file, atomically: true, encoding: .utf8)
        }
    }

    /// Whether the app may send Apple events to the app with bundle id `id`. macOS can only ask while
    /// that app runs, and only about a given event, never a wildcard: this asks about "get data", which
    /// the scripts that find and name the tabs send. Blocks while the dialog is up.
    private func automation(_ id: String, ask: Bool) -> Grant {
        var target = AEAddressDesc()
        let made = id.withCString { AECreateDesc(DescType(typeApplicationBundleID), $0, strlen($0), &target) }
        guard made == noErr else { return .unknown }
        defer { AEDisposeDesc(&target) }
        let status = AEDeterminePermissionToAutomateTarget(&target, AEEventClass(kCoreEventClass), AEEventID(kAEGetData), ask)
        if ask { log("Control \(id): OSStatus \(status)") }
        switch status {
        case noErr: return .allowed
        case OSStatus(errAEEventNotPermitted): return .denied
        case OSStatus(procNotFound): return .notRunning
        default: return .unknown
        }
    }

    func openFullDiskAccess() {
        open("x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles")
    }

    /// The pane of System Settings where a denied permission is turned back on.
    func openSettings(for p: Permission) {
        switch p {
        case .folder: open("x-apple.systempreferences:com.apple.preference.security?Privacy_FilesAndFolders")
        case .automation: open("x-apple.systempreferences:com.apple.preference.security?Privacy_Automation")
        case .notifications: open("x-apple.systempreferences:com.apple.preference.notifications")
        }
    }

    private func open(_ url: String) {
        if let u = URL(string: url) { NSWorkspace.shared.open(u) }
    }
}

/// The Permissions window: what cockpit needs, whether each is allowed, and one button to ask for all.
final class PermissionsWindow: NSObject, NSWindowDelegate {
    let model = Permissions()
    private var window: NSWindow?
    /// Runs once when the window closes, so what waited for the answers (the dashboard) can start.
    var onClose: (() -> Void)?

    func show() {
        model.refresh()
        if window == nil {
            let view = PermissionsView(model: model, close: { [weak self] in self?.window?.close() })
            let w = NSWindow(contentViewController: NSHostingController(rootView: view))
            w.title = "Agent Cockpit Permissions"
            w.styleMask = [.titled, .closable]
            w.isReleasedWhenClosed = false
            w.delegate = self
            w.center()
            window = w
        }
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }

    func windowWillClose(_ n: Notification) {
        Permissions.markOffered()
        let run = onClose
        onClose = nil
        run?()
    }
}

struct PermissionsView: View {
    @ObservedObject var model: Permissions
    let close: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Agent Cockpit asks for these together, now, instead of one at a time while you work. macOS shows a dialog for each; answer them in turn.")
                .fixedSize(horizontal: false, vertical: true)
            VStack(spacing: 0) {
                ForEach(model.all, id: \.self) { p in
                    row(p)
                    if p != model.all.last { Divider() }
                }
            }
            .background(RoundedRectangle(cornerRadius: 8).fill(Color(nsColor: .controlBackgroundColor)))
            HStack {
                Button("Use Full Disk Access instead…") { model.openFullDiskAccess() }
                    .help("One switch in System Settings that covers every folder, instead of a dialog for each")
                Spacer()
                Button("Later", action: close).keyboardShortcut(.cancelAction)
                Button(model.asking ? "Asking…" : "Allow All") { model.askAll() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.asking || model.all.allSatisfy { model.grants[$0] == .allowed })
            }
            if Permissions.adHoc {
                Text("This build is signed ad hoc, so macOS forgets these answers when it is rebuilt. Installing with scripts/install.sh signs it with a local certificate that keeps them.")
                    .font(.footnote)
                    .foregroundColor(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(20)
        .frame(width: 500)
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            if !model.asking { model.refresh() } // back from System Settings
        }
    }

    @ViewBuilder func row(_ p: Permission) -> some View {
        let g = model.grants[p] ?? .unknown
        HStack(spacing: 10) {
            Image(systemName: symbol(g)).foregroundColor(color(g)).frame(width: 18)
            VStack(alignment: .leading, spacing: 2) {
                Text(p.title)
                Text(p.why).font(.caption).foregroundColor(.secondary)
            }
            Spacer()
            if g == .denied {
                Button("Open Settings") { model.openSettings(for: p) }.controlSize(.small)
            } else {
                Text(g.label).font(.caption).foregroundColor(.secondary)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
    }

    func symbol(_ g: Grant) -> String {
        switch g {
        case .allowed: return "checkmark.circle.fill"
        case .denied: return "xmark.circle.fill"
        case .notRunning: return "pause.circle"
        case .unknown: return "circle"
        }
    }

    func color(_ g: Grant) -> Color {
        switch g {
        case .allowed: return .green
        case .denied: return .red
        default: return .secondary
        }
    }
}
