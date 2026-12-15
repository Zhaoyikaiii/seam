// SPDX-License-Identifier: GPL-2.0-only
import Cocoa
import ApplicationServices

private func ax(_ item: AXUIElement, _ key: String) -> CFTypeRef? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(item, key as CFString, &value) == .success else { return nil }
    return value
}

private func element(_ item: AXUIElement, _ key: String) -> AXUIElement? {
    guard let result = ax(item, key), CFGetTypeID(result) == AXUIElementGetTypeID() else { return nil }
    return (result as! AXUIElement)
}

enum Context {
    static let terminals: Set<String> = ["com.apple.Terminal", "com.googlecode.iterm2", "dev.warp.Warp-Stable",
        "com.mitchellh.ghostty", "net.kovidgoyal.kitty", "org.alacritty", "com.github.wez.wezterm"]
    static let remote: Set<String> = ["com.microsoft.rdc.macos", "com.microsoft.rdc.mac", "com.vmware.fusion",
        "com.parallels.desktop.console", "org.virtualbox.app.VirtualBoxVM", "com.apple.ScreenSharing",
        "com.utmapp.UTM", "com.todesk.mac", "com.anydesk.Anydesk", "com.teamviewer.TeamViewer"]
    static let browsers: Set<String> = ["com.google.Chrome", "com.microsoft.edgemac", "org.mozilla.firefox",
        "com.brave.Browser", "company.thebrowser.Browser", "com.vivaldi.Vivaldi"]
    static let editors: Set<String> = ["com.microsoft.VSCode", "com.microsoft.VSCodeInsiders", "com.todesktop.230313mzl4w4u92"]

    static func resolve(_ app: NSRunningApplication?, type: CGEventType, code: CGKeyCode, flags: CGEventFlags) -> Focus {
        guard let app, let id = app.bundleIdentifier else { return .normal }
        if remote.contains(id) { return .remote }
        if terminals.contains(id) { return .terminal }
        if browsers.contains(id) { return .browser }
        guard type == .keyDown else { return .normal }
        let finder = id == "com.apple.finder" && [7,9,36,117,120].contains(code)
        let editor = editors.contains(id) && flags.contains(.maskControl)
        guard finder || editor else { return .normal }
        let root = AXUIElementCreateApplication(app.processIdentifier)
        AXUIElementSetMessagingTimeout(root, 0.025)
        guard let focus = element(root, "AXFocusedUIElement") else { return .normal }
        if finder {
            // Refuse to translate Return/Delete in a text field, dialog, sheet
            // or unknown control. Only a Finder file view may move files.
            guard let window = element(root, "AXFocusedWindow"),
                  ax(window, "AXSubrole") as? String == "AXStandardWindow",
                  (ax(window, "AXSheets") as? [AXUIElement] ?? []).isEmpty,
                  let role = ax(focus, "AXRole") as? String,
                  ["AXOutline","AXList","AXTable","AXBrowser","AXScrollArea","AXCell","AXRow",
                   "AXLayoutArea","AXGrid","AXGroup","AXImage"].contains(role) else { return .normal }
            return .finderFiles
        }
        let classes = ax(focus, "AXDOMClassList") as? [String] ?? []
        if classes.contains(where: { $0.hasPrefix("xterm") }) { return .terminal }
        let label = (ax(focus, "AXDescription") as? String ?? "").lowercased()
        return label.contains("terminal") || label.contains("终端") ? .terminal : .normal
    }
}

// Finder moves only files copied by the matching Ctrl+X. Track pasteboard
// generations and formats, never the URLs or contents.
final class FinderMove {
    private var original: Int?
    private var copied: Int?
    private var source: Bool?
    private var expires: TimeInterval = 0

    func clear() { original = nil; copied = nil; source = nil }

    func begin(forwarded: Bool) {
        clear()
        original = NSPasteboard.general.changeCount
        source = forwarded
        expires = ProcessInfo.processInfo.systemUptime + 0.8
        for delay in [0.04, 0.12, 0.4, 0.8] {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in self?.checkCopy() }
        }
    }

    private func checkCopy() {
        guard let original else { return }
        let board = NSPasteboard.general
        if ProcessInfo.processInfo.systemUptime > expires { clear(); return }
        if board.changeCount != original {
            if board.types?.contains(.fileURL) == true { copied = board.changeCount }
            self.original = nil
        }
    }

    func pending(forwarded: Bool) -> Bool {
        checkCopy()
        guard let copied, source == forwarded else { return false }
        if copied != NSPasteboard.general.changeCount { clear(); return false }
        return true
    }
}

final class WindowActions {
    private var previous: [(AXUIElement, CGRect)] = []

    static func frame(_ action: Action, visible: CGRect) -> CGRect {
        switch action {
        case .left: return visible.divided(atDistance: floor(visible.width/2), from: .minXEdge).slice
        case .right: return visible.divided(atDistance: floor(visible.width/2), from: .minXEdge).remainder
        default: return visible
        }
    }

    func apply(_ action: Action, pid: pid_t) -> Bool {
        guard pid > 0 else { return false }
        let app = AXUIElementCreateApplication(pid)
        AXUIElementSetMessagingTimeout(app, 0.1)
        guard let window = element(app, "AXFocusedWindow") else { return false }
        if action == .close {
            guard let button = element(window, "AXCloseButton") else { return false }
            return AXUIElementPerformAction(button, kAXPressAction as CFString) == .success
        }
        guard ax(window, "AXFullScreen") as? Bool != true else { return false }
        let index = previous.firstIndex { CFEqual($0.0, window) }
        if action == .restore && index == nil {
            return AXUIElementSetAttributeValue(window, "AXMinimized" as CFString, kCFBooleanTrue) == .success
        }
        guard let p = ax(window, "AXPosition"), let s = ax(window, "AXSize"),
              CFGetTypeID(p) == AXValueGetTypeID(), CFGetTypeID(s) == AXValueGetTypeID() else { return false }
        var pos = CGPoint.zero, size = CGSize.zero
        guard AXValueGetValue(p as! AXValue, .cgPoint, &pos), AXValueGetValue(s as! AXValue, .cgSize, &size) else { return false }
        let old = CGRect(origin: pos, size: size)
        let target: CGRect
        if action == .restore, let index {
            target = previous[index].1
        } else {
            // Accessibility uses a top-left origin on the primary display.
            guard let primary = NSScreen.screens.first else { return false }
            func flip(_ r: CGRect) -> CGRect {
                CGRect(x: r.minX, y: primary.frame.maxY - r.maxY, width: r.width, height: r.height)
            }
            func overlap(_ screen: NSScreen) -> CGFloat {
                let intersection = old.intersection(flip(screen.frame))
                return intersection.width * intersection.height
            }
            let display = NSScreen.screens.max { overlap($0) < overlap($1) } ?? primary
            target = Self.frame(action, visible: flip(display.visibleFrame))
        }
        var origin = target.origin, dimensions = target.size
        guard let position = AXValueCreate(.cgPoint, &origin), let newSize = AXValueCreate(.cgSize, &dimensions) else { return false }
        let resized = AXUIElementSetAttributeValue(window, "AXSize" as CFString, newSize)
        let moved = AXUIElementSetAttributeValue(window, "AXPosition" as CFString, position)
        // Some apps constrain size before the move to a new origin.
        let finalSize = AXUIElementSetAttributeValue(window, "AXSize" as CFString, newSize)
        if action != .restore && index == nil && (resized == .success || moved == .success) {
            if previous.count == 32 { previous.removeFirst() }
            previous.append((window, old))
        }
        guard moved == .success, finalSize == .success else { return false }
        if action == .restore, let index { previous.remove(at: index) }
        return true
    }
}
