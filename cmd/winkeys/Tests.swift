// SPDX-License-Identifier: GPL-2.0-only
import CoreGraphics
import Foundation

// These tests don't post input or ask for Accessibility privileges.
func testMapping() {
    var state = Mapping()
    var config = Options()
    func send(_ type: CGEventType, _ code: CGKeyCode, _ flags: CGEventFlags, _ time: Double = 1) -> MappedKey {
        state.handle(type, code, flags, at: time, options: config)
    }
    for code: CGKeyCode in [8, 9, 0, 7, 6, 1] {
        precondition(send(.keyDown, code, .maskControl).flags == .maskCommand)
        precondition(send(.keyUp, code, .maskControl).flags == .maskCommand)
    }
    precondition(send(.keyDown, 48, .maskControl).flags == .maskControl)
    precondition(send(.keyDown, 8, [.maskControl, .maskAlternate]).flags == [.maskControl, .maskAlternate])
    precondition(send(.keyDown, 16, .maskControl).code == 6)
    precondition(send(.keyUp, 16, []).code == 6)
    precondition(send(.keyDown, 48, .maskAlternate).command == true)
    precondition(send(.keyUp, 48, .maskAlternate).flags == .maskCommand)
    let reverse = send(.keyDown, 48, [.maskAlternate, .maskShift])
    precondition(reverse.command == nil && reverse.flags == [.maskCommand, .maskShift])
    precondition(send(.flagsChanged, 58, []).command == false)
    precondition(send(.keyUp, 48, []).flags.isEmpty)
    for command: CGKeyCode in [54, 55] {
        _ = send(.flagsChanged, command, .maskCommand)
        precondition(send(.flagsChanged, command, [], 1.1).action == .win(.search))
        _ = send(.flagsChanged, command, .maskCommand)
        let input = send(.keyDown, 49, .maskCommand)
        precondition(input.code == 49 && input.flags == [.maskControl, .maskAlternate])
        _ = send(.keyUp, 49, .maskCommand)
        precondition(send(.flagsChanged, command, [], 1.1).action == nil)
        _ = send(.flagsChanged, command, .maskCommand)
        _ = send(.keyDown, 8, .maskCommand)
        precondition(send(.flagsChanged, command, []).action == nil)
        _ = send(.flagsChanged, command, .maskCommand)
        precondition(send(.flagsChanged, command, [], 2).action == nil)
    }
    config.set(["copy", "altTab"], false)
    precondition(send(.keyDown, 8, .maskControl).flags == .maskControl)
    precondition(send(.keyDown, 48, .maskAlternate).flags == .maskAlternate)
    precondition(send(.keyDown, 9, .maskControl).flags == .maskCommand)
    testChecklist()
    testContexts()
    testPreferences()
    print("WinKeys tests passed for \(Rule.all.count) independent rules")
}

private func testChecklist() {
    precondition(Rule.byID.count == Rule.all.count)
    for rule in Rule.all {
        var options = Options()
        precondition(options.allows(rule.id))
        guard let chord = rule.chord else { continue }
        let flags = CGEventFlags(rawValue: chord.modifiers)
        let focus: Focus = rule.category == .finder ? .finderFiles : .normal
        var state = Mapping()
        let down = state.handle(.keyDown, chord.code, flags, at: 0, options: options, focus: focus)
        precondition(down.feedback != nil, rule.id)
        let up = state.handle(.keyUp, chord.code, [], at: 1, options: options)
        switch rule.effect {
        case .key(let key, let mods):
            precondition(down.code == key && down.flags == mods && up.code == key && up.flags.isEmpty, rule.id)
        case .run(let action):
            precondition(down.action == action && down.suppress && up.suppress && up.action == nil, rule.id)
        case .switcher: precondition(down.command == true)
        case .special: preconditionFailure(rule.id)
        }
        state = Mapping()
        options.set([rule.id], false)
        let off = state.handle(.keyDown, chord.code, flags, at: 0, options: options, focus: focus)
        precondition(off.flags == flags && off.code == chord.code && !off.suppress && off.feedback == nil && off.command == nil, rule.id)
        if focus == .finderFiles {
            let editing = state.handle(.keyDown, chord.code, flags, at: 0, options: Options())
            precondition(editing.code == chord.code && editing.flags == flags && editing.feedback == nil)
        }
    }
    let screen = CGRect(x: -1781, y: 24, width: 1781, height: 1113)
    let left = WindowActions.frame(.left, visible: screen), right = WindowActions.frame(.right, visible: screen)
    precondition(left.maxX == right.minX && left.union(right) == screen)
    precondition(WindowActions.frame(.fill, visible: screen) == screen)
}

private func testContexts() {
    var config = Options()
    func ctrl(_ code: CGKeyCode, _ focus: Focus, move: Bool = false) -> MappedKey {
        var state = Mapping()
        return state.handle(.keyDown, code, .maskControl, at: 1, options: config, focus: focus, pendingMove: move)
    }
    precondition(ctrl(8, .terminal).flags == .maskControl)
    precondition(ctrl(8, .remote).flags == .maskControl)
    precondition(ctrl(7, .finderFiles).rememberCut)
    precondition(ctrl(7, .normal).code == 7)
    precondition(ctrl(9, .finderFiles).flags == .maskCommand)
    precondition(ctrl(9, .finderFiles, move: true).flags == [.maskCommand, .maskAlternate])
    config.set(["move", "terminal", "remote", "win"], false)
    precondition(ctrl(9, .finderFiles, move: true).flags == .maskCommand)
    precondition(ctrl(8, .terminal).flags == .maskCommand && ctrl(8, .remote).flags == .maskCommand)
    var state = Mapping()
    _ = state.handle(.flagsChanged, 55, .maskCommand, at: 1, options: config)
    precondition(state.handle(.flagsChanged, 55, [], at: 1.1, options: config).action == nil)
    _ = state.handle(.flagsChanged, 59, .maskControl, at: 2, options: config)
    precondition(state.click(.leftMouseDown, flags: [], enabled: true) == .maskCommand)
    precondition(state.click(.leftMouseUp, flags: [], enabled: true) == .maskCommand)
    precondition(state.click(.leftMouseDown, flags: .maskControl, enabled: false) == .maskControl)
    _ = state.handle(.flagsChanged, 55, .maskCommand, at: 3, options: Options())
    let action = state.handle(.keyDown, 48, .maskCommand, at: 3.1, options: Options())
    precondition(action.action == .mission && action.suppress)
    precondition(state.handle(.keyDown, 48, .maskCommand, at: 3.2, options: Options()).action == nil)
    precondition(state.handle(.flagsChanged, 55, [], at: 3.3, options: Options()).action == nil)
    precondition(state.handle(.keyUp, 48, [], at: 3.4, options: Options()).suppress)
}

private func testPreferences() {
    let name = "app.seam.winkeys.tests." + UUID().uuidString
    let defaults = UserDefaults(suiteName: name)!
    defer { defaults.removePersistentDomain(forName: name) }
    precondition(Options(defaults).disabled.isEmpty && Options(defaults).startWithSeam)
    precondition(Options(defaults).win == .search)
    defaults.set(WinAction.stage.rawValue, forKey: "win")
    precondition(Options(defaults).win == .stage)
    defaults.set(true, forKey: "keepOptionTab")
    defaults.set("不触发", forKey: "win")
    var value = Options(defaults)
    precondition(value.disabled == ["altTab", "backTab", "win"])
    value.set(["copy", "home"], false)
    value.set(["altTab"], true)
    value.startWithSeam = false
    value.save(defaults)
    let saved = Options(defaults)
    precondition(!saved.startWithSeam && saved.enabled)
    precondition(saved.disabled == ["copy", "home", "backTab", "win"])
    precondition(saved.allows("paste") && saved.allows("altTab"))
}
