// SPDX-License-Identifier: GPL-2.0-only
import Cocoa
import SwiftUI

final class AppDelegate: NSObject, NSApplicationDelegate {
    let keyboard = Keyboard()
    var window: NSWindow!
    var statusItem: NSStatusItem!

    func applicationDidFinishLaunching(_ notification: Notification) {
        let main = NSMenu()
        let file = NSMenu()
        file.addItem(withTitle: "关闭窗口", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        file.addItem(withTitle: "退出 WinKeys", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        main.addItem(withTitle: "WinKeys", action: nil, keyEquivalent: "").submenu = file
        let edit = NSMenu(title: "编辑")
        for (name, selector, key) in [("剪切", "cut:", "x"), ("复制", "copy:", "c"), ("粘贴", "paste:", "v"),
                                      ("全选", "selectAll:", "a"), ("撤销", "undo:", "z")] {
            edit.addItem(withTitle: name, action: NSSelectorFromString(selector), keyEquivalent: key)
        }
        main.addItem(withTitle: "编辑", action: nil, keyEquivalent: "").submenu = edit
        NSApp.mainMenu = main

        let view = NSHostingController(rootView: Panel(keyboard: keyboard))
        view.sizingOptions = [.minSize]
        window = NSWindow(contentViewController: view)
        window.title = "WinKeys"
        window.styleMask = [.titled, .closable, .miniaturizable, .resizable]
        window.setContentSize(NSSize(width: 744, height: 610))
        window.isReleasedWhenClosed = false
        window.center()
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        statusItem.button?.image = NSImage(systemSymbolName: "keyboard", accessibilityDescription: "WinKeys")
        statusItem.button?.toolTip = "WinKeys"
        statusItem.button?.target = self
        statusItem.button?.action = #selector(show)
        if !backgroundLaunch { show() }
        keyboard.start()
    }

    @objc func show() {
        NSApp.activate(ignoringOtherApps: true)
        window.makeKeyAndOrderFront(nil)
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        show()
        return true
    }

    func applicationWillTerminate(_ notification: Notification) { keyboard.stop() }
}

if CommandLine.arguments.contains("--self-test") {
    testMapping()
    exit(0)
}
let backgroundLaunch = CommandLine.arguments.contains("--seam-start")
if backgroundLaunch && !Options(Keyboard.settings).startWithSeam { exit(0) }
// A separately installed copy and Seam's helper share one mapping service.
if let running = NSRunningApplication.runningApplications(withBundleIdentifier: "app.seam.winkeys")
    .first(where: { $0.processIdentifier != ProcessInfo.processInfo.processIdentifier && !$0.isTerminated }) {
    if !backgroundLaunch, let url = running.bundleURL {
        NSWorkspace.shared.open(url)
    }
    exit(0)
}
let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.run()
