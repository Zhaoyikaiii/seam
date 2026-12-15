// SPDX-License-Identifier: GPL-2.0-only
import CoreGraphics
import Foundation

enum Focus { case normal, finderFiles, terminal, remote, browser }

struct MappedKey {
    var code: CGKeyCode
    var flags: CGEventFlags
    var command: Bool?
    var action: Action?
    var feedback: String?
    var suppress = false
    var rememberCut = false
    var consumeCut = false
}

// One state per input source. Pair replacements with their original physical
// key so an early modifier release or a focus change cannot leak a key-up.
struct Mapping {
    static let seamMark: Int64 = 0x4466476f
    static let ownMark: Int64 = 0x574b4559
    var switching = false
    private var winDown: (code: CGKeyCode, time: TimeInterval)?
    private var replacements: [CGKeyCode: (CGKeyCode, CGEventFlags)] = [:]
    private var suppressed = Set<CGKeyCode>()
    private var controlHeld = false
    private var commandClick = false

    mutating func cancelTap() { winDown = nil }

    mutating func click(_ type: CGEventType, flags: CGEventFlags, enabled: Bool) -> CGEventFlags {
        cancelTap()
        if type == .leftMouseDown {
            commandClick = enabled && (controlHeld || flags.contains(.maskControl))
        }
        guard commandClick, [.leftMouseDown, .leftMouseDragged, .leftMouseUp].contains(type) else { return flags }
        if type == .leftMouseUp { commandClick = false }
        return flags.subtracting(.maskControl).union(.maskCommand)
    }

    mutating func handle(_ type: CGEventType, _ code: CGKeyCode, _ flags: CGEventFlags,
                         at now: TimeInterval, options: Options, focus: Focus = .normal,
                         pendingMove: Bool = false) -> MappedKey {
        var out = MappedKey(code: code, flags: flags)
        guard options.enabled else { return out }
        let mods = flags.intersection([.maskControl, .maskAlternate, .maskCommand, .maskShift])
        let skip = focus == .remote && options.allows("remote")
        if type == .flagsChanged && (code == 59 || code == 62) {
            controlHeld = mods.contains(.maskControl)
        }
        if switching && !mods.contains(.maskAlternate) {
            out.command = false
            switching = false
        }
        if type == .flagsChanged && (code == 55 || code == 54) {
            if mods == .maskCommand && winDown == nil && !switching && !skip {
                winDown = (code, now)
            } else {
                if let held = winDown, held.code == code, mods.isEmpty,
                   now - held.time < 0.65, options.allows("win"), !skip {
                    out.action = .win(options.win)
                    out.feedback = "Win  →  " + options.win.rawValue
                }
                cancelTap()
            }
            return out
        }
        cancelTap()
        if type == .keyUp {
            if suppressed.remove(code) != nil { out.suppress = true }
            if let (target, targetFlags) = replacements.removeValue(forKey: code) {
                out.code = target
                if !mods.isEmpty { out.flags = Self.replace(flags, with: targetFlags) }
                return out
            }
        } else if type == .keyDown && suppressed.contains(code) {
            out.suppress = true
        }
        if out.suppress { return out }
        if switching {
            if type == .keyDown && code == 48 && !options.allows(mods.contains(.maskShift) ? "backTab" : "altTab") {
                // End the previous switch before passing through an unchecked chord.
                out.command = false
                switching = false
                return out
            }
            out.flags = flags.subtracting(.maskAlternate).union(.maskCommand)
            if type == .keyDown && code == 48 {
                out.feedback = mods.contains(.maskShift) ? "Alt + Shift + Tab  →  ⇧⌘Tab" : "Alt + Tab  →  ⌘Tab"
            }
            return out
        }
        guard !skip, type == .keyDown else { return out }
        if let (target, targetFlags) = replacements[code] {
            out.code = target
            out.flags = Self.replace(flags, with: targetFlags)
            return out
        }

        func change(_ target: CGKeyCode, _ modifiers: CGEventFlags, _ feedback: String) {
            replacements[code] = (target, modifiers)
            out.flags = Self.replace(flags, with: modifiers)
            out.code = target
            out.feedback = feedback
        }
        if focus == .terminal, options.allows("terminal") {
            if mods == [.maskControl,.maskShift] && code == 8 {
                change(8, .maskCommand, "Ctrl + Shift + C  →  ⌘C")
                return out
            }
            if mods == [.maskControl,.maskShift] && code == 9 && options.allows("plain") {
                change(9, .maskCommand, "Ctrl + Shift + V  →  ⌘V")
                return out
            }
            if mods == .maskControl && code != 9 { return out }
        }
        if focus == .finderFiles, options.allows("move"), mods == .maskControl {
            if code == 7 {
                change(8, .maskCommand, "Ctrl + X  →  准备移动文件")
                out.rememberCut = true
                return out
            }
            if code == 9 && pendingMove {
                change(9, [.maskCommand,.maskAlternate], "Ctrl + V  →  移动文件")
                out.consumeCut = true
                return out
            }
        }
        guard let rule = Rule.chords[Chord(code, flags)], options.allows(rule.id),
              rule.category != .finder || focus == .finderFiles else { return out }
        let feedback = rule.keys + "  →  " + rule.target
        switch rule.effect {
        case .switcher:
            switching = true
            out.command = true
            out.flags = flags.subtracting(.maskAlternate).union(.maskCommand)
            out.feedback = feedback
        case .key(let target, let targetFlags):
            if rule.id == "plain" && focus == .browser {
                change(9, [.maskCommand,.maskShift], rule.keys + "  →  ⇧⌘V")
            } else {
                change(target, targetFlags, feedback)
            }
        case .run(let action):
            suppressed.insert(code)
            out.action = action
            out.suppress = true
            out.feedback = feedback
        case .special: break
        }
        return out
    }

    private static func replace(_ flags: CGEventFlags, with replacement: CGEventFlags) -> CGEventFlags {
        // Arrow and function keys carry Fn/numeric-pad flags even when
        // generated by the keyboard. Don't carry those over to a letter.
        flags.intersection([.maskAlphaShift, .maskNonCoalesced]).union(replacement)
    }
}
