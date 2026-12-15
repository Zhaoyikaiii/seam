// SPDX-License-Identifier: GPL-2.0-only
import Cocoa
import ApplicationServices

// Use the user's Control Center toggle. No preference writes, process
// restarts, or simulated clicks at fixed screen coordinates.
final class StageManager {
    private var busy = false

    func toggle(done: @escaping (String) -> Void) {
        guard !busy else { return }
        busy = true
        DispatchQueue.global(qos: .userInitiated).async {
            let result = self.pressToggle()
            DispatchQueue.main.async {
                self.busy = false
                done(result ? "Win  →  已点按台前调度" : "未找到台前调度，请改用自定快捷键")
            }
        }
    }

    private func attribute(_ element: AXUIElement, _ name: String) -> CFTypeRef? {
        var value: CFTypeRef?
        guard AXUIElementCopyAttributeValue(element, name as CFString, &value) == .success else { return nil }
        return value
    }

    private func text(_ element: AXUIElement, _ key: String) -> String {
        attribute(element, key) as? String ?? ""
    }

    private func identifier(_ element: AXUIElement) -> String {
        text(element, "AXIdentifier").lowercased().filter { $0.isLetter }
    }

    private func press(_ element: AXUIElement) -> Bool {
        AXUIElementPerformAction(element, kAXPressAction as CFString) == .success
    }

    private func findToggle(_ root: AXUIElement, depth: Int = 0) -> AXUIElement? {
        guard depth < 12 else { return nil }
        if ["AXButton", "AXCheckBox", "AXSwitch"].contains(text(root, "AXRole")) {
            let id = identifier(root)
            if id.contains("stagemanager") && !id.contains("settings") && !id.contains("disclosure") {
                return root
            }
            for key in ["AXTitle", "AXDescription", "AXLabel"] {
                let title = text(root, key).lowercased().filter { !$0.isWhitespace }
                if ["台前调度", "幕前調度", "stagemanager"].contains(title) { return root }
            }
        }
        for child in attribute(root, "AXChildren") as? [AXUIElement] ?? [] {
            if let toggle = findToggle(child, depth: depth + 1) { return toggle }
        }
        return nil
    }

    private func pressToggle() -> Bool {
        guard let pid = NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.controlcenter").first?.processIdentifier else { return false }
        let center = AXUIElementCreateApplication(pid)
        AXUIElementSetMessagingTimeout(center, 0.4)
        guard let extra = attribute(center, "AXExtrasMenuBar"), CFGetTypeID(extra) == AXUIElementGetTypeID(),
              let items = attribute(extra as! AXUIElement, "AXChildren") as? [AXUIElement],
              let menu = items.first(where: {
                  self.identifier($0).hasSuffix("menuextracontrolcenter") ||
                  ["Control Center", "Control Centre", "控制中心"].contains(self.text($0, "AXDescription"))
              }) else { return false }
        func windows() -> [AXUIElement] { attribute(center, "AXWindows") as? [AXUIElement] ?? [] }
        for window in windows() {
            if let toggle = findToggle(window) { return press(toggle) }
        }
        guard press(menu) else { return false }
        for _ in 0..<10 {
            Thread.sleep(forTimeInterval: 0.07)
            for window in windows() {
                if let toggle = findToggle(window) {
                    let result = press(toggle)
                    Thread.sleep(forTimeInterval: 0.1)
                    if windows().contains(where: { CFEqual(window, $0) }) { _ = press(menu) }
                    return result
                }
            }
        }
        if !windows().isEmpty { _ = press(menu) }
        return false
    }
}
