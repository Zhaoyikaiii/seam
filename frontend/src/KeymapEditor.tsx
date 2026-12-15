import { useEffect, useRef, useState, type FormEvent } from "react";
import {
  ArrowDown, ArrowUp, Command as CommandIcon, Keyboard as KeyboardIcon, Pencil, Pin, Play, Plus, RotateCcw, Sparkles, Trash2, X,
} from "lucide-react";
import type { KeyBinding, Keymap, LayoutPreset, Preset } from "./generated";
import { Keys, type Command } from "./CommandPalette";
import { useI18n, type TranslationKey } from "./i18n";
import { formatChordText, formatChordTokens } from "./keys";
import { formatRouteTarget } from "./RoutingMatrix";

export const ACTION_IDS = [
  "set_pointer",
  "set_audio",
  "toggle_audio",
  "apply_layout",
  "apply_preset",
  "set_keyboard",
  "reclaim_all",
  "open_panel",
] as const;

type DeviceRef = { name: string; local: boolean };

type Props = {
  keymap: Keymap;
  panelShortcut: string;
  presets: Preset[];
  layoutPresets: LayoutPreset[];
  devices: DeviceRef[];
  localName: string;
  mac: boolean;
  windows: boolean;
  winKeys: Command[];
  onSaveKeymap: (next: Keymap) => void;
  onSavePanelShortcut: (chord: string) => void;
  onResetKeymap: () => void;
  onRunBinding: (id: string) => void;
};

export function formatBindingKeys(binding: KeyBinding, leader: string, mac = false): string[] {
  if (!binding.sequence.trim()) return [];
  if (binding.mode === "chord") {
    return formatChordTokens(binding.sequence, mac);
  }
  const seq = binding.sequence.trim().split(/\s+/).map((tok) => tok.length === 1 ? tok.toUpperCase() : tok);
  return [leader ? "Leader" : "Seq", ...seq];
}

export function describeBindingAction(
  b: KeyBinding,
  presets: Preset[],
  localName: string,
  t: (key: TranslationKey, params?: Record<string, string | number>) => string,
  layoutPresets: LayoutPreset[] = [],
): string {
  switch (b.action) {
    case "apply_preset": {
      const p = presets.find((item) => item.id === b.target);
      return t("action.desc.preset", { name: p ? p.name : b.target || t("common.none") });
    }
    case "apply_layout": {
      const lp = layoutPresets.find((item) => item.id === b.target);
      return t("action.desc.layout", { name: lp ? lp.name : b.target || t("common.none") });
    }
    case "set_pointer": {
      const src = formatRouteTarget(b.source || "any", localName, t);
      if (!b.target || b.target === "edge") return t("action.desc.ptrEdge", { src });
      return t("action.desc.ptrDirect", { src, dst: formatRouteTarget(b.target, localName, t) });
    }
    case "set_keyboard": {
      if (b.source === "off") return t("action.desc.keyOff");
      const src = formatRouteTarget(b.source || "any", localName, t);
      if (!b.target || b.target === "follow") return t("action.desc.keyFollow", { src });
      return t("action.desc.keyDirect", { src, dst: formatRouteTarget(b.target, localName, t) });
    }
    case "set_audio":
      return b.target === "off" || !b.target
        ? t("action.desc.audOff")
        : t("action.desc.audTo", { dst: formatRouteTarget(b.target, localName, t) });
    case "toggle_audio":
      return t("action.desc.toggleAudio");
    case "cycle_pointer":
      return t("action.desc.cyclePtr");
    case "cycle_keyboard":
      return t("action.desc.cycleKey");
    case "cycle_audio":
      return t("action.desc.cycleAud");
    case "reclaim_all":
      return t("action.desc.reclaim");
    case "open_panel":
      return t("action.desc.openPanel");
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

export function KeymapEditor({ keymap, panelShortcut, presets, layoutPresets, devices, localName, mac, windows, winKeys, onSaveKeymap, onSavePanelShortcut, onResetKeymap, onRunBinding }: Props) {
  const { t } = useI18n();
  const shortcuts = keymap.macShortcuts;
  const shortcutsTitle = t(mac ? "keymap.macLocal" : "keymap.macRemote");
  const [recordingLeader, setRecordingLeader] = useState(false);
  const [recordingSummon, setRecordingSummon] = useState(false);
  const [editing, setEditing] = useState<KeyBinding | null>(null);
  const [creating, setCreating] = useState(false);

  useEffect(() => {
    if (!recordingLeader && !recordingSummon) return;
    function onKeyDown(event: KeyboardEvent) {
      event.preventDefault();
      event.stopPropagation();
      if (event.key === "Escape" && !event.ctrlKey && !event.altKey && !event.shiftKey && !event.metaKey) {
        setRecordingLeader(false);
        setRecordingSummon(false);
        return;
      }
      const chord = keyEventToChord(event);
      if (!chord) return;
      if (recordingSummon) {
        onSavePanelShortcut(chord);
        setRecordingSummon(false);
      } else {
        onSaveKeymap({ ...keymap, leader: chord });
        setRecordingLeader(false);
      }
    }
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [recordingLeader, recordingSummon, keymap, onSaveKeymap, onSavePanelShortcut]);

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
      {/* Global Summon Shortcut + Leader Key Row */}
      <div className="keymap-top-grid">
        <section className="panel key-setting-card">
          <div className="leader-info">
            <span className="channel-icon"><Sparkles size={14} /></span>
            <div>
              <div className="leader-title-row">
                <h2>{t("keymap.summonTitle")}</h2>
                {panelShortcut ? <Keys items={formatChordTokens(panelShortcut, mac)} /> : <span className="muted-inline">{t("common.none")}</span>}
              </div>
              <p>{t("keymap.summonDesc")}</p>
            </div>
          </div>
          <div className="leader-controls">
            <button
              type="button"
              className={`button compact ${recordingSummon ? "stop-action" : "secondary"}`}
              onClick={() => { setRecordingLeader(false); setRecordingSummon((v) => !v); }}
            >
              {recordingSummon ? t("keymap.recordingLeader") : t("keymap.recordSummon")}
            </button>
          </div>
        </section>

        <section className="panel key-setting-card">
          <div className="leader-info">
            <span className="channel-icon"><CommandIcon size={14} /></span>
            <div>
              <div className="leader-title-row">
                <h2>{t("keymap.leaderTitle")}</h2>
                {keymap.leader ? <Keys items={formatChordTokens(keymap.leader, mac)} /> : <span className="muted-inline">{t("common.none")}</span>}
              </div>
              <p>{t("keymap.leaderDesc")}</p>
            </div>
          </div>
          <div className="leader-controls">
            <button
              type="button"
              className={`button compact ${recordingLeader ? "stop-action" : "secondary"}`}
              onClick={() => { setRecordingSummon(false); setRecordingLeader((v) => !v); }}
            >
              {recordingLeader ? t("keymap.recordingLeader") : t("keymap.recordLeader")}
            </button>
            <select
              className="compact-select"
              aria-label="Leader timeout"
              value={keymap.timeoutMs || 1500}
              onChange={(e) => onSaveKeymap({ ...keymap, timeoutMs: Number(e.target.value) })}
            >
              <option value={800}>800ms</option>
              <option value={1500}>1.5s</option>
              <option value={2500}>2.5s</option>
            </select>
          </div>
        </section>
      </div>

      {winKeys.map((cmd) => (
        <section key={cmd.id} className="panel mac-shortcuts">
          <div className="key-setting-card">
            <div className="leader-info">
              <span className="channel-icon"><KeyboardIcon size={15} /></span>
              <div><h2>{cmd.title}</h2><p>{cmd.hint}</p></div>
            </div>
            <button type="button" className="button secondary compact" onClick={cmd.run}>
              {t("keymap.openWinKeys")}
            </button>
          </div>
        </section>
      ))}
      {(mac || windows) && winKeys.length === 0 && (
        <section className="panel mac-shortcuts">
          <div className="key-setting-card">
            <div className="leader-info">
              <span className="channel-icon"><KeyboardIcon size={15} /></span>
              <div>
                <h2>{shortcutsTitle}</h2>
                <p>{t("keymap.macDesc", { alt: mac ? "Option" : "Alt" })}</p>
              </div>
            </div>
            <div className="leader-controls">
              {shortcuts.enabled && (
                <label className="mute-option">
                  {t("keymap.winTap", { key: mac ? "⌘" : "Win" })}
                  <select
                    className="compact-select"
                    value={shortcuts.winTap}
                    onChange={(e) => onSaveKeymap({ ...keymap, macShortcuts: { ...shortcuts, winTap: e.target.value } })}
                  >
                    <option value="stage_manager">{t("keymap.stageManager")}</option>
                    <option value="mission_control">{t("keymap.missionControl")}</option>
                    <option value="none">{t("matrix.gestureAct.none")}</option>
                  </select>
                </label>
              )}
              <button
                type="button" className="switch compact-switch" role="switch"
                aria-label={shortcutsTitle} aria-checked={shortcuts.enabled}
                onClick={() => onSaveKeymap({ ...keymap, macShortcuts: { ...shortcuts, enabled: !shortcuts.enabled } })}
              >
                <span />
              </button>
            </div>
          </div>
          {shortcuts.enabled && shortcuts.winTap === "stage_manager" && (
            <p className="mac-shortcut-hint">{t("keymap.stageSetup")}</p>
          )}
        </section>
      )}

      {/* Ordered Bindings List */}
      <section className="panel bindings-panel" aria-label={t("keymap.listTitle")}>
        <div className="panel-header">
          <div className="panel-title">
            <h2>{t("keymap.listTitle")}</h2>
            <span className="count-badge">{t("keymap.count", { n: keymap.bindings.length })}</span>
          </div>
          <div className="panel-actions">
            <button type="button" className="button ghost compact" onClick={onResetKeymap}>
              <RotateCcw size={12} /> {t("keymap.resetDefault")}
            </button>
            <button type="button" className="button primary compact" onClick={startCreate}>
              <Plus size={13} /> {t("keymap.addBinding")}
            </button>
          </div>
        </div>

        <div className="bindings-list">
          {keymap.bindings.map((binding, index) => {
            const keys = formatBindingKeys(binding, keymap.leader, mac);
            const desc = describeBindingAction(binding, presets, localName, t, layoutPresets);
            return (
              <div key={binding.id} className="binding-row">
                <div className="binding-order">
                  <button
                    type="button"
                    className="icon-button tiny"
                    disabled={index === 0}
                    title={t("keymap.moveUp")}
                    aria-label={t("keymap.moveUp")}
                    onClick={() => moveBinding(index, -1)}
                  >
                    <ArrowUp size={12} />
                  </button>
                  <button
                    type="button"
                    className="icon-button tiny"
                    disabled={index === keymap.bindings.length - 1}
                    title={t("keymap.moveDown")}
                    aria-label={t("keymap.moveDown")}
                    onClick={() => moveBinding(index, 1)}
                  >
                    <ArrowDown size={12} />
                  </button>
                </div>

                <button
                  type="button"
                  className={`icon-button tiny pin-btn ${binding.pinned ? "pinned" : ""}`}
                  title={binding.pinned ? t("keymap.unpin") : t("keymap.pin")}
                  aria-label={t("keymap.pin")}
                  onClick={() => togglePin(binding.id)}
                >
                  <Pin size={12} />
                </button>

                <div className="binding-copy">
                  <strong>{binding.label || desc}</strong>
                  <span>{desc}</span>
                </div>

                <div className="binding-keys">
                  {keys.length > 0 ? <Keys items={keys} /> : <span className="muted-inline">{t("keymap.noShortcut")}</span>}
                </div>

                <div className="binding-actions">
                  <button type="button" className="icon-button tiny" title={t("keymap.runNow")} aria-label={t("keymap.runNow")} onClick={() => onRunBinding(binding.id)}>
                    <Play size={12} />
                  </button>
                  <button type="button" className="icon-button tiny" title={t("common.edit")} aria-label={t("common.edit")} onClick={() => { setCreating(false); setEditing(binding); }}>
                    <Pencil size={12} />
                  </button>
                  <button type="button" className="icon-button tiny danger-icon" title={t("common.delete")} aria-label={t("common.delete")} onClick={() => removeBinding(binding.id)}>
                    <Trash2 size={12} />
                  </button>
                </div>
              </div>
            );
          })}
          {keymap.bindings.length === 0 && (
            <div className="empty-activity">
              <CommandIcon size={22} strokeWidth={1.6} />
              <h3>{t("keymap.emptyTitle")}</h3>
              <p>{t("keymap.emptyDesc")}</p>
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
          mac={mac}
          onClose={() => { setEditing(null); setCreating(false); }}
          onSave={upsertBinding}
        />
      )}
    </div>
  );
}

function BindingModal({ initial, isNew, leader, presets, layoutPresets, devices, localName, mac, onClose, onSave }: {
  initial: KeyBinding;
  isNew: boolean;
  leader: string;
  presets: Preset[];
  layoutPresets: LayoutPreset[];
  devices: DeviceRef[];
  localName: string;
  mac: boolean;
  onClose: () => void;
  onSave: (binding: KeyBinding) => void;
}) {
  const { t } = useI18n();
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
    const label = form.label.trim() || describeBindingAction(form, presets, localName, t, layoutPresets);
    if ((form.action === "apply_preset" || form.action === "apply_layout") && !form.target) {
      setError(t("keymap.errSelectTarget"));
      return;
    }
    onSave({ ...form, label, sequence: form.sequence.trim() });
  }

  return (
    <dialog
      ref={dialogRef}
      className="modal modal-wide"
      aria-label={isNew ? t("keymap.modalNew") : t("keymap.modalEdit")}
      onCancel={(e) => { e.preventDefault(); if (!recording) onClose(); }}
    >
      <div className="modal-header">
        <h2>{isNew ? t("keymap.modalNew") : t("keymap.modalEdit")}</h2>
        <button type="button" className="icon-button" aria-label={t("common.close")} onClick={onClose}><X size={15} /></button>
      </div>
      <form onSubmit={submit} className="binding-form">
        <label className="field">
          {t("keymap.labelField")}
          <input
            value={form.label}
            placeholder={describeBindingAction(form, presets, localName, t, layoutPresets)}
            onChange={(e) => setForm({ ...form, label: e.target.value })}
          />
        </label>

        <div className="field-row-2">
          <label className="field">
            {t("keymap.modeField")}
            <select
              className="form-select"
              value={form.mode}
              onChange={(e) => { setRecording(false); setForm({ ...form, mode: e.target.value, sequence: "" }); }}
            >
              <option value="leader">{t("keymap.modeLeader", { leader: formatChordText(leader, mac) || "Leader" })}</option>
              <option value="chord">{t("keymap.modeChord")}</option>
            </select>
          </label>

          <label className="field">
            {form.mode === "leader" ? t("keymap.seqFieldLeader") : t("keymap.seqFieldChord", { example: mac ? "⌘+⌥+M" : "Ctrl+Alt+M" })}
            <div className="inline-edit">
              <input
                value={form.sequence}
                placeholder={form.mode === "leader" ? t("keymap.seqPlaceholderLeader") : t("keymap.seqPlaceholderChord", { example: mac ? "Super+Alt+M" : "Ctrl+Alt+M" })}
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
                {recording ? (form.mode === "leader" ? t("keymap.recordDone") : t("keymap.recordPress")) : t("keymap.record")}
              </button>
            </div>
          </label>
        </div>

        <label className="field">
          {t("keymap.actionField")}
          <select className="form-select" value={form.action} onChange={(e) => handleActionChange(e.target.value)}>
            {ACTION_IDS.map((id) => <option key={id} value={id}>{t(`action.${id}`)}</option>)}
          </select>
        </label>

        {form.action === "apply_preset" && (
          <label className="field">
            {t("keymap.targetPreset")}
            <select className="form-select" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })}>
              {presets.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </select>
          </label>
        )}

        {form.action === "apply_layout" && (
          <label className="field">
            {t("keymap.targetLayout")}
            <select className="form-select" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })}>
              {layoutPresets.map((lp) => <option key={lp.id} value={lp.id}>{lp.name}</option>)}
            </select>
          </label>
        )}

        {(form.action === "set_pointer" || form.action === "set_keyboard") && (
          <div className="field-row-2">
            <label className="field">
              {t("keymap.sourceDevice")}
              <select className="form-select" value={form.source || "any"} onChange={(e) => setForm({ ...form, source: e.target.value })}>
                <option value="any">{t("route.any")}</option>
                {devices.map((d) => (
                  <option key={d.name} value={d.name}>{d.local ? t("route.localTag", { name: d.name }) : d.name}</option>
                ))}
              </select>
            </label>
            <label className="field">
              {t("keymap.targetDevice")}
              <select className="form-select" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })}>
                {form.action === "set_pointer"
                  ? <option value="edge">{t("route.edge")}</option>
                  : <option value="follow">{t("route.follow")}</option>}
                {devices.map((d) => (
                  <option key={d.name} value={d.name}>{d.local ? t("route.localTag", { name: d.name }) : d.name}</option>
                ))}
              </select>
            </label>
          </div>
        )}

        {form.action === "set_audio" && (
          <label className="field">
            {t("keymap.targetAudio")}
            <select className="form-select" value={form.target || "off"} onChange={(e) => setForm({ ...form, target: e.target.value })}>
              <option value="off">{t("keymap.audioOffOption")}</option>
              {devices.map((d) => (
                <option key={d.name} value={d.name}>{d.local ? t("route.localTag", { name: d.name }) : d.name}</option>
              ))}
            </select>
          </label>
        )}

        <div className="inline-toggle">
          <span>{t("keymap.pinToggle")}</span>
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
          <button type="button" className="button secondary" onClick={onClose}>{t("common.cancel")}</button>
          <button type="submit" className="button primary">{t("keymap.saveBtn")}</button>
        </div>
      </form>
    </dialog>
  );
}
