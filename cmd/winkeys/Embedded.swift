// SPDX-License-Identifier: GPL-2.0-only
#if SEAM_EMBEDDED
import AppKit
import SwiftUI

// Seam owns NSApplication, the menu bar, and the main run loop. This module
// owns just the optional keyboard mapping and its preferences window.
@MainActor
private final class EmbeddedWinKeys {
    static let shared = EmbeddedWinKeys()
    private var keyboard: Keyboard?
    private var window: NSWindow?

    func start(show: Bool) {
        guard show || Options(Keyboard.settings).startWithSeam else { return }
        if keyboard == nil {
            let service = Keyboard()
            keyboard = service
            service.start()
        }
        guard show, let keyboard else { return }
        if window == nil {
            let panel = Panel(keyboard: keyboard) { [weak self] in self?.window?.performClose(nil) }
            let host = NSHostingController(rootView: panel)
            host.sizingOptions = [.minSize]
            let w = NSWindow(contentViewController: host)
            w.title = "Seam · WinKeys"
            w.styleMask = [.titled, .closable, .miniaturizable, .resizable]
            w.setContentSize(NSSize(width: 744, height: 610))
            w.isReleasedWhenClosed = false
            w.center()
            window = w
        }
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }

    func stop() {
        keyboard?.stop()
        window?.close()
        window = nil
        keyboard = nil
    }
}

// Called only on AppKit's main thread via mygo.RunOnMain.
@MainActor
@_cdecl("seam_winkeys")
public func seamWinKeys(_ command: Int32) {
    switch command {
    case 0: EmbeddedWinKeys.shared.start(show: false)
    case 1: EmbeddedWinKeys.shared.start(show: true)
    case 2: EmbeddedWinKeys.shared.stop()
    default: break
    }
}
#endif
