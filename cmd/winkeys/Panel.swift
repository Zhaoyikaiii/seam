// SPDX-License-Identifier: GPL-2.0-only
import SwiftUI

struct Panel: View {
    @ObservedObject var keyboard: Keyboard
    #if SEAM_EMBEDDED
    let closeWindow: () -> Void
    #endif
    @State private var sample = "选中这一行，试试 Ctrl+C 和 Ctrl+V"
    @State private var selected: Category?
    @State private var search = ""

    private var filters: [Category?] { [nil] + Category.allCases.map { Optional($0) } }
    private func rules(_ group: Category?) -> [Rule] {
        Rule.all.filter { group == nil || $0.category == group }
    }
    private var results: [Rule] {
        let term = search.filter { !$0.isWhitespace }.lowercased()
        if term.isEmpty { return rules(selected) }
        return Rule.all.filter { rule in
            [rule.keys, rule.title, rule.target, rule.category.rawValue].contains {
                $0.filter { !$0.isWhitespace }.lowercased().contains(term)
            }
        }
    }

    private func total(_ items: [Rule]) -> Int {
        items.filter { keyboard.options.allows($0.id) }.count
    }

    private var header: some View {
        HStack(spacing: 12) {
            Image(systemName: "keyboard.fill").font(.system(size: 23)).foregroundStyle(.tint)
            VStack(alignment: .leading, spacing: 3) {
                Text("WinKeys").font(.title2.bold())
                HStack(spacing: 5) {
                    Circle().fill(keyboard.ready ? Color.green : (keyboard.options.enabled ? .orange : .secondary)).frame(width: 7, height: 7)
                    Text(keyboard.status).font(.callout).foregroundStyle(.secondary)
                }
            }
            Spacer()
            Picker("键盘来源", selection: $keyboard.options.seamOnly) {
                Text("仅 Seam 转发").tag(true)
                Text("包括本机键盘").tag(false)
            }.pickerStyle(.segmented).labelsHidden().fixedSize()
            Divider().frame(height: 20)
            Toggle("启用映射", isOn: $keyboard.options.enabled).toggleStyle(.switch).labelsHidden()
        }.padding(.horizontal, 20).padding(.vertical, 13)
    }

    private var sidebar: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("快捷键清单").font(.caption).foregroundStyle(.secondary).padding(.leading, 9).padding(.bottom, 4)
            ForEach(filters, id: \.self) { group in
                let chosen = selected == group && search.isEmpty
                let items = rules(group)
                Button {
                    selected = group
                    search = ""
                } label: {
                    HStack(spacing: 7) {
                        Image(systemName: group?.icon ?? "square.grid.2x2").frame(width: 16)
                            .foregroundStyle(chosen ? Color.accentColor : .secondary)
                        Text(group?.rawValue ?? "全部")
                        Spacer(minLength: 2)
                        Text("\(total(items))/\(items.count)").font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                    }
                    .padding(.horizontal, 9).frame(height: 32)
                    .background(chosen ? Color.accentColor.opacity(0.13) : Color.clear, in: RoundedRectangle(cornerRadius: 7))
                    .contentShape(Rectangle())
                }.buttonStyle(.plain)
            }
            Spacer(minLength: 6)
            Toggle("随 Seam 启动", isOn: $keyboard.options.startWithSeam)
                .toggleStyle(.checkbox).padding(.horizontal, 9).padding(.bottom, 5)
                .help("下次打开 Mac 版 Seam 时，在后台启动 WinKeys")
            Divider()
            Button("恢复 Windows 默认") {
                keyboard.options.disabled.removeAll()
            }.buttonStyle(.link).padding(.horizontal, 9).padding(.top, 7)
            Text("勾选全部项目，保留键盘来源和单按 Win 的选择。")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 9)
        }.frame(width: 162).padding(.horizontal, 10).padding(.vertical, 14)
    }

    private func row(_ rule: Rule) -> some View {
        let active = keyboard.options.allows(rule.id)
        let state = Binding(get: { keyboard.options.allows(rule.id) },
                            set: { keyboard.options.set([rule.id], $0) })
        return HStack(spacing: 8) {
            Toggle(isOn: state) {
                HStack(spacing: 8) {
                    Text(rule.keys).font(.system(size: 12, weight: .medium, design: .monospaced))
                        .frame(width: 152, alignment: .leading)
                    Text(rule.title).frame(maxWidth: .infinity, alignment: .leading)
                }.foregroundStyle(active ? Color.primary : .secondary)
                    .contentShape(Rectangle())
            }.toggleStyle(.checkbox)
            if rule.id == "win" {
                Picker("单按 Win", selection: $keyboard.options.win) {
                    ForEach(WinAction.allCases, id: \.self) { action in Text(action.rawValue).tag(action) }
                }.labelsHidden().frame(width: 144).disabled(!active)
            } else {
                Text(rule.target).font(.callout).foregroundStyle(.secondary)
                    .multilineTextAlignment(.trailing).fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(minHeight: 38).padding(.horizontal, 16)
        .background(active ? Color.clear : Color.secondary.opacity(0.04))
        .overlay(alignment: .bottom) { Divider().padding(.leading, 16) }
    }

    private var checklist: some View {
        let items = results
        let count = total(items)
        return VStack(spacing: 0) {
            HStack(spacing: 9) {
                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                    TextField("搜索按键或功能", text: $search).textFieldStyle(.plain)
                    if !search.isEmpty {
                        Button { search = "" } label: { Image(systemName: "xmark.circle.fill") }
                            .buttonStyle(.plain).foregroundStyle(.secondary)
                    }
                }.padding(.vertical, 6).padding(.horizontal, 8)
                    .background(.quaternary, in: RoundedRectangle(cornerRadius: 7))
                Text("已选 \(count)/\(items.count)").font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                Button("全选") { keyboard.options.set(items.map(\.id), true) }.disabled(count == items.count)
                Button("全不选") { keyboard.options.set(items.map(\.id), false) }.disabled(count == 0)
            }.padding(.horizontal, 16).padding(.vertical, 11)
            Divider()
            if items.isEmpty {
                Text("没有匹配的快捷键").foregroundStyle(.secondary).frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(spacing: 0, pinnedViews: [.sectionHeaders]) {
                        ForEach(Category.allCases) { category in
                            let group = items.filter { $0.category == category }
                            if !group.isEmpty {
                                Section {
                                    ForEach(group) { rule in
                                        row(rule)
                                        if rule.id == "win" && keyboard.options.win == .shortcut && keyboard.options.allows("win") {
                                            Text("在 Mac 键盘设置中将台前调度绑定为 Control + Option + Command + S。")
                                                .font(.caption).foregroundStyle(.secondary).padding(9)
                                        }
                                    }
                                } header: {
                                    HStack {
                                        Label(category.rawValue, systemImage: category.icon).fontWeight(.medium)
                                        Spacer()
                                        Text(hint(category)).foregroundStyle(.secondary)
                                    }.font(.caption).padding(.horizontal, 16).frame(height: 28)
                                        .background(.regularMaterial)
                                }
                            }
                        }
                    }
                }.id((selected?.id ?? "") + search)
            }
        }.frame(maxWidth: .infinity, maxHeight: .infinity).background(.background)
    }

    private func hint(_ group: Category) -> String {
        switch group {
        case .common: return "勾选即生效，自动保存"
        case .window: return "按住 Alt 连按 Tab，松开确认"
        case .finder: return "仅在访达文件列表或图标区域生效"
        case .context: return "勾选后优先保留这些应用的原生操作"
        case .system: return "系统保留键需由 Windows 端成功转发"
        default: return ""
        }
    }

    var body: some View {
        VStack(spacing: 0) {
            header
            if keyboard.options.enabled && !keyboard.ready {
                HStack {
                    #if SEAM_EMBEDDED
                    Text(keyboard.status == "请先退出独立版 WinKeys"
                        ? "请退出独立运行的 WinKeys，Seam 将自动接管快捷键。"
                        : "请在系统设置中允许 Seam 使用辅助功能，授权后会自动重试。").font(.callout)
                    #else
                    Text("请在系统设置中允许 WinKeys 控制电脑，授权后会自动重试。").font(.callout)
                    #endif
                    Spacer()
                    Button("打开系统设置", action: keyboard.openSettings).buttonStyle(.borderedProminent)
                }.padding(12).background(.orange.opacity(0.10))
            }
            Divider()
            HStack(spacing: 0) { sidebar; Divider(); checklist }
            Divider()
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(keyboard.feedback).font(.callout.weight(.medium)).lineLimit(2)
                    Text(keyboard.source.isEmpty ? "取消勾选即可恢复原按键" : keyboard.source)
                        .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                }.frame(width: 238, alignment: .leading)
                TextField("在这里试按快捷键", text: $sample).textFieldStyle(.roundedBorder)
                #if SEAM_EMBEDDED
                Button("完成", action: closeWindow)
                #else
                Button("退出 WinKeys") { NSApp.terminate(nil) }
                #endif
            }.padding(.horizontal, 16).frame(height: 60)
        }.frame(minWidth: 710, minHeight: 565)
    }
}
