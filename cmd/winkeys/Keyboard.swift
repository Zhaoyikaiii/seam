// SPDX-License-Identifier: GPL-2.0-only
import Cocoa
import ApplicationServices

final class Keyboard: ObservableObject {
    #if SEAM_EMBEDDED
    // Keep the existing shortcut selections without putting them in Seam's
    // main preferences domain or starting the standalone app.
    static let settings = UserDefaults(suiteName: "app.seam.winkeys") ?? .standard
    #else
    static let settings = UserDefaults.standard
    #endif
    @Published var options = Options(Keyboard.settings) {
        didSet {
            if options.enabled != oldValue.enabled || options.seamOnly != oldValue.seamOnly {
                reset()
            } else if options.disabled != oldValue.disabled {
                remote.cancelTap()
                local.cancelTap()
                if !options.allows("move") { move.clear() }
            }
            options.save(Self.settings)
            checkAccess()
        }
    }
    @Published private(set) var status = "检查权限中"
    @Published private(set) var ready = false
    @Published private(set) var feedback = "等待试按快捷键"
    @Published private(set) var source = ""
    private var tap: CFMachPort?
    private var runSource: CFRunLoopSource?
    private var timer: Timer?
    private var seamPID: Int64 = -1
    private var remote = Mapping()
    private var local = Mapping()
    private var count = 0
    private let stage = StageManager()

    private let windows = WindowActions()
    private let move = FinderMove()

    func start() {
        guard timer == nil else { return }
        checkAccess()
        timer = Timer.scheduledTimer(withTimeInterval: 1.25, repeats: true) { [weak self] _ in self?.checkAccess() }
        #if !SEAM_EMBEDDED
        if options.enabled && !AXIsProcessTrusted() {
            let key = kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String
            _ = AXIsProcessTrustedWithOptions([key: true] as CFDictionary)
        }
        #endif
    }

    func openSettings() {
        let pane = AXIsProcessTrusted() ? "Privacy_ListenEvent" : "Privacy_Accessibility"
        NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.preference.security?" + pane)!)
    }

    private func checkAccess() {
        #if SEAM_EMBEDDED
        if !NSRunningApplication.runningApplications(withBundleIdentifier: "app.seam.winkeys").isEmpty {
            detach()
            update("请先退出独立版 WinKeys", false)
            return
        }
        seamPID = Int64(ProcessInfo.processInfo.processIdentifier)
        #else
        let pid = NSRunningApplication.runningApplications(withBundleIdentifier: "app.seam.desktop").first?.processIdentifier
        if seamPID != Int64(pid ?? -1) {
            reset()
            seamPID = Int64(pid ?? -1)
        }
        #endif
        if !options.enabled || !AXIsProcessTrusted() {
            detach()
            update(options.enabled ? "需要辅助功能权限" : "已暂停", false)
            return
        }
        if tap == nil {
            let kinds: [CGEventType] = [.flagsChanged, .keyDown, .keyUp, .leftMouseDown, .leftMouseUp, .leftMouseDragged, .rightMouseDown, .otherMouseDown, .scrollWheel]
            let mask = kinds.reduce(CGEventMask(0)) { $0 | (CGEventMask(1) << $1.rawValue) }
            // The session tap sees Seam's HID-posted events as well as hardware.
            guard let port = CGEvent.tapCreate(tap: .cgSessionEventTap, place: .headInsertEventTap,
                    options: .defaultTap, eventsOfInterest: mask,
                    callback: { proxy, type, event, context in
                        if let context {
                            let keyboard = Unmanaged<Keyboard>.fromOpaque(context).takeUnretainedValue()
                            if keyboard.receive(proxy, type, event) { return nil }
                        }
                        return Unmanaged.passUnretained(event)
                    }, userInfo: Unmanaged.passUnretained(self).toOpaque()) else {
                update("请检查输入监控权限", false)
                return
            }
            tap = port
            let source = CFMachPortCreateRunLoopSource(nil, port, 0)
            runSource = source
            CFRunLoopAddSource(CFRunLoopGetMain(), source, .commonModes)
            CGEvent.tapEnable(tap: port, enable: true)
        }
        update(options.seamOnly && seamPID < 0 ? "等待 Seam 启动" : "映射已开启", true)
    }

    private func update(_ message: String, _ active: Bool) {
        if status == message && ready == active { return }
        status = message
        ready = active
        // Only persist service health. Shortcut feedback stays in this window.
        Self.settings.set(message, forKey: "serviceStatus")
    }

    private func reset() {
        if remote.switching || local.switching {
            Self.synthetic(55, down: false, flags: [], proxy: nil)
        }
        move.clear()
        remote = Mapping()
        local = Mapping()
    }

    private func detach() {
        guard let tap else { return }
        reset()
        CGEvent.tapEnable(tap: tap, enable: false)
        if let runSource { CFRunLoopRemoveSource(CFRunLoopGetMain(), runSource, .commonModes) }
        CFMachPortInvalidate(tap)
        self.tap = nil
        runSource = nil
    }

    func stop() {
        timer?.invalidate()
        timer = nil
        detach()
        update("已退出", false)
    }

    private static func synthetic(_ code: CGKeyCode, down: Bool, flags: CGEventFlags, proxy: CGEventTapProxy?) {
        guard let key = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: down) else { return }
        key.flags = flags
        key.setIntegerValueField(.eventSourceUserData, value: Mapping.ownMark)
        if let proxy { key.tapPostEvent(proxy) }
        else { key.post(tap: .cgSessionEventTap) }
    }

    // Return true only when replacing the whole chord with an action.
    func receive(_ proxy: CGEventTapProxy, _ type: CGEventType, _ event: CGEvent) -> Bool {
        if type == .tapDisabledByTimeout || type == .tapDisabledByUserInput {
            reset()
            if let tap { CGEvent.tapEnable(tap: tap, enable: true) }
            return false
        }
        let mark = event.getIntegerValueField(.eventSourceUserData)
        guard mark != Mapping.ownMark, options.enabled else { return false }
        #if SEAM_EMBEDDED
        // In-process UI events also have Seam's PID. Only forwarded input
        // carries the marker set by darwinDesktop.Inject.
        let forwarded = mark == Mapping.seamMark
        #else
        let forwarded = mark == Mapping.seamMark ||
            (seamPID > 0 && event.getIntegerValueField(.eventSourceUnixProcessID) == seamPID)
        #endif
        let mouse = type != .flagsChanged && type != .keyDown && type != .keyUp
        if mouse {
            remote.cancelTap()
            local.cancelTap()
        }
        guard forwarded || !options.seamOnly else { return false }
        if mouse && ![.leftMouseDown, .leftMouseDragged, .leftMouseUp].contains(type) { return false }
        let app = type == .keyDown || type == .flagsChanged || type == .leftMouseDown
            ? NSWorkspace.shared.frontmostApplication : nil
        let code = mouse ? 0 : CGKeyCode(truncatingIfNeeded: event.getIntegerValueField(.keyboardEventKeycode))
        let focus = Context.resolve(app, type: type, code: code, flags: event.flags)
        if mouse {
            let enabled = options.allows("click") && !(focus == .remote && options.allows("remote"))
            let flags = forwarded
                ? remote.click(type, flags: event.flags, enabled: enabled)
                : local.click(type, flags: event.flags, enabled: enabled)
            if flags != event.flags {
                event.flags = flags
                if type == .leftMouseDown { report("Ctrl + 左键  →  ⌘ + 左键", forwarded) }
            }
            return false
        }
        let now = ProcessInfo.processInfo.systemUptime
        let pending = focus == .finderFiles && code == 9 && move.pending(forwarded: forwarded)
        let result = forwarded
            ? remote.handle(type, code, event.flags, at: now, options: options, focus: focus, pendingMove: pending)
            : local.handle(type, code, event.flags, at: now, options: options, focus: focus, pendingMove: pending)
        if result.rememberCut { move.begin(forwarded: forwarded) }
        if result.consumeCut || (type == .keyDown && code == 8 && result.flags.contains(.maskCommand)) { move.clear() }
        if let pressed = result.command {
            Self.synthetic(55, down: pressed, flags: result.flags, proxy: proxy)
        }
        if result.flags != event.flags { event.flags = result.flags }
        if result.code != code { event.setIntegerValueField(.keyboardEventKeycode, value: Int64(result.code)) }
        if let label = result.feedback {
            report(label, forwarded, result.action, app?.processIdentifier ?? -1)
        }
        return result.suppress
    }

    private func report(_ label: String, _ forwarded: Bool, _ action: Action? = nil, _ pid: pid_t = -1) {
        // Wait until the original key has left the tap before opening panels.
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            self.count += 1
            self.source = (forwarded ? "Seam" : "本机") + " · " + String(self.count)
            self.feedback = label
            if let action { self.perform(action, pid: pid) }
        }
    }

    private static func send(_ code: CGKeyCode, _ flags: CGEventFlags) {
        synthetic(code, down: true, flags: flags, proxy: nil)
        synthetic(code, down: false, flags: [], proxy: nil)
    }

    private func perform(_ action: Action, pid: pid_t) {
        switch action {
        case .win(.mission), .mission:
            NSWorkspace.shared.open(URL(fileURLWithPath: "/System/Applications/Mission Control.app"))
        case .win(.stage):
            let current = count
            stage.toggle { [weak self] message in
                if self?.count == current { self?.feedback = message }
            }
        case .win(.shortcut): Self.send(1, [.maskControl, .maskAlternate, .maskCommand])
        case .win(.search): Self.send(49, .maskCommand)
        case .finder: NSWorkspace.shared.open(FileManager.default.homeDirectoryForCurrentUser)
        case .monitor: NSWorkspace.shared.open(URL(fileURLWithPath: "/System/Applications/Utilities/Activity Monitor.app"))
        case .history:
            if #available(macOS 26.0, *) {
                if !Self.spotlightVisible() { Self.send(49, .maskCommand) }
                showHistory(attempt: 0, request: count)
            } else { feedback = "系统剪贴板历史需要 macOS 26 或以上版本" }
        case .close, .left, .right, .fill, .restore:
            if !windows.apply(action, pid: pid) { feedback = "当前窗口不支持此操作" }
        }
    }

    private static func spotlightVisible() -> Bool {
        guard let pid = NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.Spotlight").first?.processIdentifier,
              let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID)
                as? [[String: Any]] else { return false }
        return windows.contains { row in
            guard row[kCGWindowOwnerPID as String] as? pid_t == pid,
                  let bounds = row[kCGWindowBounds as String] as? [String: CGFloat] else { return false }
            return (bounds["Width"] ?? 0) > 300 && (bounds["Height"] ?? 0) > 40
        }
    }

    private func showHistory(attempt: Int, request: Int) {
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.08) { [weak self] in
            guard let self, self.count == request, self.options.enabled, self.options.allows("history") else { return }
            if Self.spotlightVisible() {
                Self.send(21, .maskCommand)
            } else if attempt < 8 {
                self.showHistory(attempt: attempt + 1, request: request)
            } else {
                self.feedback = "未检测到聚焦，请检查聚焦快捷键 ⌘Space"
            }
        }
    }
}
