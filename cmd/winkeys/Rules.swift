// SPDX-License-Identifier: GPL-2.0-only
import Foundation
import CoreGraphics

enum Category: String, CaseIterable, Identifiable {
    case common = "常用快捷键", window = "窗口管理", system = "系统操作"
    case edit = "文字编辑", apps = "应用与标签", finder = "访达", context = "兼容性"
    var id: String { rawValue }
    var icon: String {
        switch self {
        case .common: return "command"
        case .window: return "macwindow.on.rectangle"
        case .system: return "desktopcomputer"
        case .edit: return "text.cursor"
        case .apps: return "square.on.square"
        case .finder: return "folder"
        case .context: return "terminal"
        }
    }
}

enum WinAction: String, CaseIterable {
    case stage = "台前调度", mission = "调度中心", search = "聚焦搜索", shortcut = "自定快捷键 ⌃⌥⌘S"
}

enum Action: Equatable {
    case win(WinAction), mission, finder, monitor, history
    case left, right, fill, restore, close
}

struct Chord: Hashable {
    let code: CGKeyCode
    let modifiers: UInt64
    init(_ code: CGKeyCode, _ flags: CGEventFlags) {
        self.code = code
        modifiers = flags.intersection([.maskControl, .maskAlternate, .maskCommand, .maskShift]).rawValue
    }
}

enum Effect {
    case key(CGKeyCode, CGEventFlags)
    case run(Action)
    case switcher, special
}

// Stable, nonlocalized IDs double as preference keys. Each input chord has
// exactly one owner except for the Finder and terminal context overrides.
struct Rule: Identifiable {
    let id: String
    let category: Category
    let keys: String
    let title: String
    let target: String
    let chord: Chord?
    let effect: Effect

    init(_ id: String, _ category: Category, _ keys: String, _ title: String, _ target: String,
         _ chord: Chord? = nil, _ effect: Effect = .special) {
        self.id = id
        self.category = category
        self.keys = keys
        self.title = title
        self.target = target
        self.chord = chord
        self.effect = effect
    }

    static let all: [Rule] = {
        let ctrl = CGEventFlags.maskControl, alt = CGEventFlags.maskAlternate
        let win = CGEventFlags.maskCommand, shift = CGEventFlags.maskShift
        var list = [
            Rule("win", .window, "Win", "单按 Win", WinAction.search.rawValue),
            Rule("altTab", .window, "Alt + Tab", "切换应用", "⌘Tab", Chord(48, alt), .switcher),
            Rule("backTab", .window, "Alt + Shift + Tab", "反向切换应用", "⇧⌘Tab", Chord(48, [alt, shift]), .switcher),
            Rule("sameApp", .window, "Alt + " + "\u{60}", "切换同一应用的窗口", "⌘" + "\u{60}", Chord(50, alt), .key(50, win)),
            Rule("close", .window, "Alt + F4", "关闭当前窗口", "关闭按钮", Chord(118, alt), .run(.close)),
            Rule("overview", .window, "Win + Tab", "查看所有窗口", "调度中心", Chord(48, win), .run(.mission)),
            Rule("left", .window, "Win + ←", "靠左半屏", "左半屏", Chord(123, win), .run(.left)),
            Rule("right", .window, "Win + →", "靠右半屏", "右半屏", Chord(124, win), .run(.right)),
            Rule("fill", .window, "Win + ↑", "最大化窗口", "填充桌面", Chord(126, win), .run(.fill)),
            Rule("restore", .window, "Win + ↓", "还原或最小化", "先还原，再最小化", Chord(125, win), .run(.restore)),
            Rule("desktop", .window, "Win + D", "显示桌面", "F11", Chord(2, win), .key(103, .maskSecondaryFn)),
            Rule("explore", .system, "Win + E", "打开访达", "个人文件夹", Chord(14, win), .run(.finder)),
            Rule("search", .system, "Win + S", "打开搜索", "⌘Space", Chord(1, win), .key(49, win)),
            Rule("history", .system, "Win + V", "剪贴板历史", "聚焦  ·  macOS 26+", Chord(9, win), .run(.history)),
            Rule("screen", .system, "Win + Shift + S", "区域截图到剪贴板", "⌃⇧⌘4", Chord(1, [win, shift]), .key(21, [ctrl, win, shift])),
            Rule("input", .system, "Win + Space", "切换输入法", "⌃⌥Space", Chord(49, win), .key(49, [ctrl, alt])),
            Rule("monitor", .system, "Ctrl + Shift + Esc", "任务管理器", "活动监视器", Chord(53, [ctrl, shift]), .run(.monitor)),
            Rule("move", .finder, "Ctrl + X → Ctrl + V", "剪切后移动文件", "⌘C → ⌥⌘V"),
            Rule("rename", .finder, "F2", "重命名", "Return", Chord(120, []), .key(36, [])),
            Rule("open", .finder, "Enter", "打开所选项目", "⌘O", Chord(36, []), .key(31, win)),
            Rule("trash", .finder, "Delete", "移到废纸篓", "⌘Delete", Chord(117, []), .key(51, win)),
            Rule("terminal", .context, "终端", "保留 Ctrl+C 等控制键", "Ctrl+Shift+C 复制"),
            Rule("remote", .context, "远程桌面 / 虚拟机", "跳过快捷键转换", "保留原始按键")
        ]
        var common: [Rule] = []
        func command(_ id: String, _ key: String, _ code: CGKeyCode, _ title: String, _ group: Category = .common) -> Rule {
            Rule(id, group, "Ctrl + " + key, title, "⌘" + key, Chord(code, ctrl), .key(code, win))
        }
        common += [
            command("copy", "C", 8, "复制"), command("paste", "V", 9, "粘贴"),
            command("cut", "X", 7, "剪切"), command("all", "A", 0, "全选"),
            command("undo", "Z", 6, "撤销"),
            Rule("redo", .common, "Ctrl + Y", "重做", "⇧⌘Z", Chord(16, ctrl), .key(6, [win, shift])),
            Rule("redoShift", .common, "Ctrl + Shift + Z", "重做", "⇧⌘Z", Chord(6, [ctrl, shift]), .key(6, [win, shift])),
            command("save", "S", 1, "保存"), command("find", "F", 3, "查找"),
            Rule("plain", .common, "Ctrl + Shift + V", "粘贴并匹配目标格式", "⌥⇧⌘V", Chord(9, [ctrl, shift]), .key(9, [alt, shift, win])),
            Rule("click", .common, "Ctrl + 左键", "多选或在新标签中打开", "⌘ + 左键")
        ]
        list += [
            command("bold", "B", 11, "粗体", .edit), command("italic", "I", 34, "斜体", .edit),
            command("underline", "U", 32, "下划线", .edit), command("link", "K", 40, "插入链接", .edit)
        ]
        let moves: [(String,String,CGKeyCode,CGEventFlags,String,String,CGKeyCode,CGEventFlags)] = [
            ("home","Home",115,[],"到行首","⌘←",123,win),
            ("end","End",119,[],"到行尾","⌘→",124,win),
            ("top","Home",115,ctrl,"到文档开头","⌘↑",126,win),
            ("bottom","End",119,ctrl,"到文档末尾","⌘↓",125,win),
            ("prevWord","←",123,ctrl,"向前一个词","⌥←",123,alt),
            ("nextWord","→",124,ctrl,"向后一个词","⌥→",124,alt)
        ]
        for (id,key,code,mods,title,target,out,flags) in moves {
            let prefix = mods.isEmpty ? "" : "Ctrl + "
            list.append(Rule(id, .edit, prefix + key, title, target, Chord(code, mods), .key(out, flags)))
            list.append(Rule(id + "Select", .edit, prefix + "Shift + " + key, "选择" + title, "⇧" + target,
                             Chord(code, mods.union(shift)), .key(out, flags.union(shift))))
        }
        list += [
            Rule("delWord", .edit, "Ctrl + Backspace", "删除前一个词", "⌥Delete", Chord(51, ctrl), .key(51, alt)),
            Rule("delNext", .edit, "Ctrl + Delete", "删除后一个词", "⌥⌦", Chord(117, ctrl), .key(117, alt)),
            command("newTab", "T", 17, "新建标签页", .apps), command("closeTab", "W", 13, "关闭标签页或文稿", .apps),
            command("address", "L", 37, "定位地址栏", .apps), command("reload", "R", 15, "刷新", .apps),
            command("bookmark", "D", 2, "收藏当前页面", .apps), command("nextFind", "G", 5, "查找下一个", .apps),
            command("new", "N", 45, "新建窗口或文稿", .apps), command("file", "O", 31, "打开文件", .apps),
            command("print", "P", 35, "打印", .apps), command("zoomIn", "=", 24, "放大", .apps),
            command("zoomOut", "-", 27, "缩小", .apps), command("zoomReset", "0", 29, "恢复默认缩放", .apps)
        ]
        let shifted: [(String,CGKeyCode,String)] = [("T",17,"重新打开标签页"),("N",45,"新建窗口或文件夹"),
            ("S",1,"另存为"),("P",35,"命令面板"),("R",15,"强制刷新"),("+",24,"放大")]
        for (key,code,title) in shifted {
            list.append(Rule("shift" + key, .apps, "Ctrl + Shift + " + key, title, "⇧⌘" + key,
                             Chord(code, [ctrl, shift]), .key(code, [win, shift])))
        }
        for (i, code) in ([18,19,20,21,23,22,26,28,25] as [CGKeyCode]).enumerated() {
            let number = String(i+1)
            list.append(command("tab" + number, number, code, "切换标签页 " + number, .apps))
        }
        return common + list
    }()
    static let chords = Dictionary(uniqueKeysWithValues: all.compactMap { rule in rule.chord.map { ($0, rule) } })
    static let byID = Dictionary(uniqueKeysWithValues: all.map { ($0.id, $0) })
}

struct Options {
    var enabled = true
    var startWithSeam = true
    var seamOnly = true
    var win = WinAction.search
    var disabled: Set<String> = []

    init() {}
    init(_ defaults: UserDefaults) {
        enabled = !defaults.bool(forKey: "paused")
        startWithSeam = (defaults.object(forKey: "startWithSeam") as? Bool) ?? true
        seamOnly = !defaults.bool(forKey: "includeLocal")
        let savedWin = defaults.string(forKey: "win")
        if let action = savedWin.flatMap(WinAction.init) { win = action }
        if let saved = defaults.stringArray(forKey: "disabledRules") {
            disabled = Set(saved)
        } else {
            if savedWin == "不触发" { disabled.insert("win") }
            if defaults.bool(forKey: "keepOptionTab") { disabled.formUnion(["altTab","backTab"]) }
            if defaults.bool(forKey: "keepControl") {
                for rule in Rule.all where [.common, .apps, .edit].contains(rule.category) && rule.keys.hasPrefix("Ctrl") {
                    disabled.insert(rule.id)
                }
            }
        }
    }

    func allows(_ id: String) -> Bool { !disabled.contains(id) }
    mutating func set(_ ids: [String], _ on: Bool) {
        if on { disabled.subtract(ids) } else { disabled.formUnion(ids) }
    }
    func save(_ defaults: UserDefaults) {
        defaults.set(!enabled, forKey: "paused")
        defaults.set(startWithSeam, forKey: "startWithSeam")
        defaults.set(!seamOnly, forKey: "includeLocal")
        defaults.set(win.rawValue, forKey: "win")
        defaults.set(disabled.sorted(), forKey: "disabledRules")
    }
}
