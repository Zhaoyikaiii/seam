import { useEffect, useRef, useState, type FormEvent } from "react";
import {
  ArrowDown, ArrowUp, Command as CommandIcon, Pencil, Pin, Play, Plus, RotateCcw, Trash2, X,
} from "lucide-react";
import type { KeyBinding, Keymap, LayoutPreset, Preset } from "./generated";
import { Keys } from "./CommandPalette";
import { formatRouteTarget } from "./RoutingMatrix";

export const ACTION_OPTIONS = [
  { id: "set_pointer", label: "切换指针来源（边缘跨屏）" },
  { id: "set_audio", label: "切换声音汇聚输出" },
  { id: "toggle_audio", label: "开关声音汇聚" },
  { id: "apply_layout", label: "切换屏幕相对位置" },
  { id: "apply_preset", label: "切换路由配置方案" },
  { id: "set_keyboard", label: "切换键盘来源（跟随指针）" },
  { id: "reclaim_all", label: "全部收回本机" },
  { id: "open_panel", label: "唤起命令面板" },
] as const;

type DeviceRef = { name: string; local: boolean };

type Props = {
  keymap: Keymap;
  presets: Preset[];
  layoutPresets: LayoutPreset[];
  devices: DeviceRef[];
  localName: string;
  onSaveKeymap: (next: Keymap) => void;
  onResetKeymap: () => void;
  onRunBinding: (id: string) => void;
};

export function formatBindingKeys(binding: KeyBinding, leader: string): string[] {
  if (!binding.sequence.trim()) return [];
  if (binding.mode === "chord") {
    return binding.sequence.split("+").filter(Boolean);
  }
  const seq = binding.sequence.trim().split(/\s+/).map((tok) => tok.length === 1 ? tok.toUpperCase() : tok);
  return [leader ? "Leader" : "Seq", ...seq];
}

export function describeBindingAction(b: KeyBinding, presets: Preset[], localName: string, layoutPresets: LayoutPreset[] = []): string {
  switch (b.action) {
    case "apply_preset": {
      const p = presets.find((item) => item.id === b.target);
      return `切换配置 · ${p ? p.name : b.target || "未选择"}`;
    }
    case "apply_layout": {
      const lp = layoutPresets.find((item) => item.id === b.target);
      return `相对位置 · ${lp ? lp.name : b.target || "未选择"}`;
    }
    case "set_pointer": {
      const src = formatRouteTarget(b.source || "any", localName);
      if (!b.target || b.target === "edge") return `${src}指针 · 边缘跨屏`;
      return `指针 ${src} → ${formatRouteTarget(b.target, localName)}`;
    }
    case "set_keyboard": {
      const src = formatRouteTarget(b.source || "any", localName);
      if (b.source === "off") return "键盘各自独立";
      if (!b.target || b.target === "follow") return `${src}键盘 · 跟随指针`;
      return `键盘 ${src} → ${formatRouteTarget(b.target, localName)}`;
    }
    case "set_audio":
      return b.target === "off" || !b.target ? "声音各自播放（关闭汇聚）" : `所有声音汇聚 → ${formatRouteTarget(b.target, localName)}`;
    case "toggle_audio":
      return "开关音频汇聚";
    case "cycle_pointer":
      return "循环切换指针目标";
    case "cycle_keyboard":
      return "循环切换键盘目标";
    case "cycle_audio":
      return "循环切换音频目标";
    case "reclaim_all":
      return "全部收回本机";
    case "open_panel":
      return "唤起命令面板";
    default:
      return b.action;
  }
}

function keyEventToToken(event: KeyboardEvent): string {
  const k = event.key;
  if (["Control", "Alt", "Shift", "Meta"].includes(k)) return "";
  if (k === " ") return "Space";
  if (k === "Escape") return "Esc";
  if (k === "ArrowUp") return "Up";
  if (k === "ArrowDown") return "Down";
  if (k === "ArrowLeft") return "Left";
  if (k === "ArrowRight") return "Right";
  if (k.length === 1) return k.toUpperCase();
  return k;
}

function keyEventToChord(event: KeyboardEvent): string {
  const tok = keyEventToToken(event);
  if (!tok) return "";
  const parts: string[] = [];
  if (event.ctrlKey) parts.push("Ctrl");
  if (event.altKey) parts.push("Alt");
  if (event.shiftKey) parts.push("Shift");
  if (event.metaKey) parts.push("Super");
  parts.push(tok);
  return parts.join("+");
}

export function KeymapEditor({ keymap, presets, layoutPresets, devices, localName, onSaveKeymap, onResetKeymap, onRunBinding }: Props) {
  const [recordingLeader, setRecordingLeader] = useState(false);
  const [editing, setEditing] = useState<KeyBinding | null>(null);
  const [creating, setCreating] = useState(false);

  useEffect(() => {
    if (!recordingLeader) return;
    function onKeyDown(event: KeyboardEvent) {
      event.preventDefault();
      event.stopPropagation();
      if (event.key === "Escape" && !event.ctrlKey && !event.altKey && !event.shiftKey && !event.metaKey) {
        setRecordingLeader(false);
        return;
      }
      const chord = keyEventToChord(event);
      if (!chord) return;
      onSaveKeymap({ ...keymap, leader: chord });
      setRecordingLeader(false);
    }
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [recordingLeader, keymap, onSaveKeymap]);

  function moveBinding(index: number, delta: number) {
    const target = index + delta;
    if (target < 0 || target >= keymap.bindings.length) return;
    const next = keymap.bindings.slice();
    const [item] = next.splice(index, 1);
    next.splice(target, 0, item);
    onSaveKeymap({ ...keymap, bindings: next });
  }

  function togglePin(id: string) {
    const next = keymap.bindings.map((b) => (b.id === id ? { ...b, pinned: !b.pinned } : b));
    onSaveKeymap({ ...keymap, bindings: next });
  }

  function removeBinding(id: string) {
    onSaveKeymap({ ...keymap, bindings: keymap.bindings.filter((b) => b.id !== id) });
  }

  function upsertBinding(binding: KeyBinding) {
    const exists = keymap.bindings.some((b) => b.id === binding.id);
    const next = exists
      ? keymap.bindings.map((b) => (b.id === binding.id ? binding : b))
      : [binding, ...keymap.bindings];
    onSaveKeymap({ ...keymap, bindings: next });
    setEditing(null);
    setCreating(false);
  }

  function startCreate() {
    const firstRemote = devices.find((d) => !d.local)?.name ?? localName;
    setCreating(true);
    setEditing({
      id: `bind-${Date.now()}`,
      label: "",
      mode: "leader",
      sequence: "",
      action: "set_pointer",
      target: "edge",
      source: firstRemote,
      pinned: true,
    });
  }

  return (
    <div className="keymap-view">
      {/* Leader Key Configuration Bar */}
      <section className="panel leader-bar">
        <div className="leader-info">
          <span className="channel-icon"><CommandIcon size={14} /></span>
          <div>
            <div className="leader-title-row">
              <h2>Leader 前导键</h2>
              {keymap.leader ? <Keys items={keymap.leader.split("+")} /> : <span className="muted-inline">未设置</span>}
            </div>
            <p>按下 Leader 键后，继续按任意键序（如 <code>p r</code> / <code>k l</code> / <code>1</code>）即可全局触发指令</p>
          </div>
        </div>
        <div className="leader-controls">
          <button
            type="button"
            className={`button compact ${recordingLeader ? "stop-action" : "secondary"}`}
            onClick={() => setRecordingLeader((v) => !v)}
          >
            {recordingLeader ? "请按下组合键… (Esc取消)" : "录制 Leader 键"}
          </button>
          <select
            className="compact-select"
            aria-label="Leader 等待超时"
            value={keymap.timeoutMs || 1500}
            onChange={(e) => onSaveKeymap({ ...keymap, timeoutMs: Number(e.target.value) })}
          >
            <option value={800}>800ms</option>
            <option value={1500}>1.5s</option>
            <option value={2500}>2.5s</option>
          </select>
          <button type="button" className="button primary compact" onClick={startCreate}>
            <Plus size={13} /> 新增指令
          </button>
        </div>
      </section>

      {/* Ordered Bindings List */}
      <section className="panel bindings-panel" aria-label="快捷指令列表">
        <div className="panel-header">
          <div className="panel-title">
            <h2>自定义快捷指令与顺序</h2>
            <span className="count-badge">{keymap.bindings.length} 条</span>
          </div>
          <div className="panel-actions">
            <button type="button" className="button ghost compact" title="恢复为精简默认的指针与声音指令" onClick={onResetKeymap}>
              <RotateCcw size={12} /> 恢复精简默认
            </button>
          </div>
        </div>

        <div className="bindings-list">
          {keymap.bindings.map((binding, index) => {
            const keys = formatBindingKeys(binding, keymap.leader);
            return (
              <div key={binding.id} className="binding-row">
                <div className="binding-order">
                  <button
                    type="button"
                    className="icon-button tiny"
                    disabled={index === 0}
                    title="上移"
                    aria-label="上移指令"
                    onClick={() => moveBinding(index, -1)}
                  >
                    <ArrowUp size={12} />
                  </button>
                  <button
                    type="button"
                    className="icon-button tiny"
                    disabled={index === keymap.bindings.length - 1}
                    title="下移"
                    aria-label="下移指令"
                    onClick={() => moveBinding(index, 1)}
                  >
                    <ArrowDown size={12} />
                  </button>
                </div>

                <button
                  type="button"
                  className={`icon-button tiny pin-btn ${binding.pinned ? "pinned" : ""}`}
                  title={binding.pinned ? "取消置顶" : "置顶到命令面板顶部"}
                  aria-label="置顶指令"
                  onClick={() => togglePin(binding.id)}
                >
                  <Pin size={12} />
                </button>

                <div className="binding-copy">
                  <strong>{binding.label || describeBindingAction(binding, presets, localName, layoutPresets)}</strong>
                  <span>{describeBindingAction(binding, presets, localName, layoutPresets)}</span>
                </div>

                <div className="binding-keys">
                  {keys.length > 0 ? <Keys items={keys} /> : <span className="muted-inline">无快捷键</span>}
                </div>

                <div className="binding-actions">
                  <button type="button" className="icon-button tiny" title="立即执行" aria-label="执行指令" onClick={() => onRunBinding(binding.id)}>
                    <Play size={12} />
                  </button>
                  <button type="button" className="icon-button tiny" title="编辑" aria-label="编辑指令" onClick={() => { setCreating(false); setEditing(binding); }}>
                    <Pencil size={12} />
                  </button>
                  <button type="button" className="icon-button tiny danger-icon" title="删除" aria-label="删除指令" onClick={() => removeBinding(binding.id)}>
                    <Trash2 size={12} />
                  </button>
                </div>
              </div>
            );
          })}
          {keymap.bindings.length === 0 && (
            <div className="empty-activity">
              <CommandIcon size={22} strokeWidth={1.6} />
              <h3>暂无自定义指令</h3>
              <p>点击右上角「新增指令」，绑定任意 Leader 键序或全局组合键。</p>
            </div>
          )}
        </div>
      </section>

      {editing && (
        <BindingModal
          initial={editing}
          isNew={creating}
          leader={keymap.leader}
          presets={presets}
          layoutPresets={layoutPresets}
          devices={devices}
          localName={localName}
          onClose={() => { setEditing(null); setCreating(false); }}
          onSave={upsertBinding}
        />
      )}
    </div>
  );
}

function BindingModal({ initial, isNew, leader, presets, layoutPresets, devices, localName, onClose, onSave }: {
  initial: KeyBinding;
  isNew: boolean;
  leader: string;
  presets: Preset[];
  layoutPresets: LayoutPreset[];
  devices: DeviceRef[];
  localName: string;
  onClose: () => void;
  onSave: (binding: KeyBinding) => void;
}) {
  const [form, setForm] = useState<KeyBinding>(initial);
  const [recording, setRecording] = useState(false);
  const [error, setError] = useState("");
  const dialogRef = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const el = dialogRef.current;
    if (el && !el.open) el.showModal();
  }, []);

  useEffect(() => {
    if (!recording) return;
    function onKeyDown(event: KeyboardEvent) {
      event.preventDefault();
      event.stopPropagation();
      if (event.key === "Escape" && !event.ctrlKey && !event.altKey && !event.shiftKey && !event.metaKey) {
        setRecording(false);
        return;
      }
      if (form.mode === "chord") {
        const chord = keyEventToChord(event);
        if (!chord) return;
        setForm((cur) => ({ ...cur, sequence: chord }));
        setRecording(false);
      } else {
        if (event.key === "Enter") {
          setRecording(false);
          return;
        }
        const tok = keyEventToToken(event);
        if (!tok) return;
        const lower = tok.toLowerCase();
        setForm((cur) => ({
          ...cur,
          sequence: cur.sequence ? `${cur.sequence} ${lower}` : lower,
        }));
      }
    }
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [recording, form.mode]);

  function handleActionChange(action: string) {
    const firstRemote = devices.find((d) => !d.local)?.name ?? localName;
    let target = form.target;
    let source = form.source;
    if (action === "apply_preset") {
      target = presets[0]?.id ?? "";
      source = "";
    } else if (action === "apply_layout") {
      target = layoutPresets[0]?.id ?? "";
      source = "";
    } else if (action === "set_pointer") {
      source = firstRemote;
      target = "edge";
    } else if (action === "set_keyboard") {
      source = "any";
      target = "follow";
    } else if (action === "set_audio") {
      source = "";
      target = localName;
    } else {
      source = "";
      target = "";
    }
    setForm((cur) => ({ ...cur, action, source, target }));
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    const label = form.label.trim() || describeBindingAction(form, presets, localName, layoutPresets);
    if ((form.action === "apply_preset" || form.action === "apply_layout") && !form.target) {
      setError("请选择目标方案");
      return;
    }
    onSave({ ...form, label, sequence: form.sequence.trim() });
  }

  return (
    <dialog
      ref={dialogRef}
      className="modal modal-wide"
      aria-label={isNew ? "新增快捷指令" : "编辑快捷指令"}
      onCancel={(e) => { e.preventDefault(); if (!recording) onClose(); }}
    >
      <div className="modal-header">
        <h2>{isNew ? "新增快捷指令" : "编辑快捷指令"}</h2>
        <button type="button" className="icon-button" aria-label="关闭窗口" onClick={onClose}><X size={15} /></button>
      </div>
      <form onSubmit={submit} className="binding-form">
        <label className="field">
          指令名称（可选，留空自动生成）
          <input
            value={form.label}
            placeholder={describeBindingAction(form, presets, localName, layoutPresets)}
            onChange={(e) => setForm({ ...form, label: e.target.value })}
          />
        </label>

        <div className="field-row-2">
          <label className="field">
            触发方式
            <select
              className="form-select"
              value={form.mode}
              onChange={(e) => { setRecording(false); setForm({ ...form, mode: e.target.value, sequence: "" }); }}
            >
              <option value="leader">Leader 组合序列 ({leader || "Leader"} + …)</option>
              <option value="chord">全局直接快捷键</option>
            </select>
          </label>

          <label className="field">
            {form.mode === "leader" ? "按键序列（空格分隔，如 p r 或 1）" : "全局组合键（如 Ctrl+Alt+K）"}
            <div className="inline-edit">
              <input
                value={form.sequence}
                placeholder={form.mode === "leader" ? "例如 k m 或 1" : "例如 Ctrl+Alt+K"}
                onChange={(e) => setForm({ ...form, sequence: e.target.value })}
              />
              <button
                type="button"
                className={`button compact ${recording ? "stop-action" : "subtle"}`}
                onClick={() => {
                  if (!recording && form.mode === "leader") setForm((cur) => ({ ...cur, sequence: "" }));
                  setRecording((v) => !v);
                }}
              >
                {recording ? (form.mode === "leader" ? "完成" : "按键…") : "录制"}
              </button>
            </div>
          </label>
        </div>

        <label className="field">
          执行动作
          <select className="form-select" value={form.action} onChange={(e) => handleActionChange(e.target.value)}>
            {ACTION_OPTIONS.map((opt) => <option key={opt.id} value={opt.id}>{opt.label}</option>)}
          </select>
        </label>

        {form.action === "apply_preset" && (
          <label className="field">
            目标配置方案
            <select className="form-select" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })}>
              {presets.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </select>
          </label>
        )}

        {form.action === "apply_layout" && (
          <label className="field">
            目标相对位置方案
            <select className="form-select" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })}>
              {layoutPresets.map((lp) => <option key={lp.id} value={lp.id}>{lp.name}</option>)}
            </select>
          </label>
        )}

        {(form.action === "set_pointer" || form.action === "set_keyboard") && (
          <div className="field-row-2">
            <label className="field">
              输入源设备
              <select className="form-select" value={form.source || "any"} onChange={(e) => setForm({ ...form, source: e.target.value })}>
                <option value="any">任意设备</option>
                {devices.map((d) => <option key={d.name} value={d.name}>{d.name}{d.local ? " (本机)" : ""}</option>)}
              </select>
            </label>
            <label className="field">
              输出目标设备
              <select className="form-select" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })}>
                {form.action === "set_pointer"
                  ? <option value="edge">边缘跨屏</option>
                  : <option value="follow">跟随指针</option>}
                {devices.map((d) => <option key={d.name} value={d.name}>{d.name}{d.local ? " (本机)" : ""}</option>)}
              </select>
            </label>
          </div>
        )}

        {form.action === "set_audio" && (
          <label className="field">
            音频汇聚播放设备
            <select className="form-select" value={form.target || "off"} onChange={(e) => setForm({ ...form, target: e.target.value })}>
              <option value="off">关闭音频汇聚</option>
              {devices.map((d) => <option key={d.name} value={d.name}>{d.name}{d.local ? " (本机扬声器)" : ""}</option>)}
            </select>
          </label>
        )}

        <div className="inline-toggle">
          <span>置顶到命令面板顶部（按列表顺序展示）</span>
          <button
            type="button"
            className="switch compact-switch"
            role="switch"
            aria-checked={form.pinned}
            onClick={() => setForm({ ...form, pinned: !form.pinned })}
          >
            <span />
          </button>
        </div>

        {error && <p className="field-error" role="alert">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="button secondary" onClick={onClose}>取消</button>
          <button type="submit" className="button primary">保存指令</button>
        </div>
      </form>
    </dialog>
  );
}
