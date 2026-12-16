import { useEffect, useEffectEvent, useId, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import {
  ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Check, CircleAlert, CircleCheck, Clipboard,
  Command as CommandIcon, Download, Globe, Keyboard, Laptop, LayoutGrid, Link2, ListChecks, LogOut,
  Mic, MicOff, Monitor, MousePointer2, Pencil, Plus, Radar, RefreshCw, RotateCcw, Save,
  Sliders, Sparkles, Trash2, Unplug, Volume2, X,
} from "lucide-react";
import "./styles.css";
import {
  Controller, Panel, events,
  type Cell, type Config, type KeyBinding, type Keymap, type Layout, type LayoutPreset, type Preset, type RoutingState, type ScreenRect, type Status, type Workspace,
} from "./generated";
import { Board } from "./Board";
import { Brand, CommandPalette, Keys, type Command } from "./CommandPalette";
import { DevicesView } from "./DevicesView";
import { Latency } from "./PointerStatus";
import { I18nProvider, useI18n } from "./i18n";
import { KeymapEditor, describeBindingAction, formatBindingKeys } from "./KeymapEditor";
import { formatChordText, isMacOS, primaryModKey } from "./keys";
import { MiniLayoutPreview, describeRectRelation } from "./LayoutPreview";
import { RoutingMatrix, formatRouteTarget } from "./RoutingMatrix";
import { UpdatePanel } from "./UpdatePanel";
import {
  applyScreenRect, availableCell, getScreenRelation, placeScreenSideAlign,
  resolveLayoutRectsForStatus, updateScreenResolution, validateLayout, validateName,
  type EdgeAlign, type EdgeSide,
} from "./layout";

type Tab = "commands" | "routing" | "keymap" | "layout" | "connection" | "activity";
const tabDefs = [
  { id: "routing", titleKey: "tab.routing", icon: Sliders },
  { id: "keymap", titleKey: "tab.keymap", icon: CommandIcon },
  { id: "layout", titleKey: "tab.layout", icon: LayoutGrid },
  { id: "connection", titleKey: "tab.connection", icon: Radar },
  { id: "activity", titleKey: "tab.activity", icon: ListChecks },
] as const;

const errorText = (error: unknown) => error instanceof Error ? error.message : String(error);

function bindingIcon(action: string) {
  switch (action) {
    case "apply_preset": return Sparkles;
    case "apply_layout": return LayoutGrid;
    case "set_pointer":
    case "cycle_pointer": return MousePointer2;
    case "set_keyboard":
    case "cycle_keyboard": return Keyboard;
    case "set_audio":
    case "cycle_audio":
    case "toggle_audio": return Volume2;
    default: return CommandIcon;
  }
}

function App() {
  const { lang, toggleLang, t } = useI18n();
  const [workspace, setWorkspace] = useState<Workspace>();
  const [draft, setDraft] = useState<Config>();
  const [status, setStatus] = useState<Status>();
  const [cableSetupOpen, setCableSetupOpen] = useState(false);
  const [tab, setTab] = useState<Tab>("commands");
  const [opened, setOpened] = useState(0);
  const [visible, setVisible] = useState(true);
  const [shortcut, setShortcut] = useState(false);
  const [panelShortcut, setPanelShortcut] = useState("");
  const [selected, select] = useState("");
  const [message, setMessage] = useState<{ text: string; error: boolean }>();
  const [loadError, setLoadError] = useState("");
  const [adding, setAdding] = useState<Cell>();
  const [removing, setRemoving] = useState<string>();
  const [presetModal, setPresetModal] = useState<{ mode: "create" | "rename"; preset?: Preset } | null>(null);
  const [layoutPresetModal, setLayoutPresetModal] = useState<{ mode: "create" | "rename"; preset?: LayoutPreset } | null>(null);

  useEffect(() => {
    let open = true;
    const offOpened = events.panelOpened.on(() => {
      setVisible(true);
      setTab("commands");
      setOpened((count) => count + 1);
      setAdding(undefined);
      setRemoving(undefined);
      setPresetModal(null);
      setLayoutPresetModal(null);
      void Controller.refreshDiscovery().catch(() => {});
    });
    const offHidden = events.panelHidden.on(() => setVisible(false));
    Panel.shortcutAvailable().then((enabled) => { if (open) setShortcut(enabled); }).catch(() => {});
    Panel.shortcut().then((sc) => { if (open && sc) setPanelShortcut(sc); }).catch(() => {});
    Controller.workspace().then((data) => {
      if (!open) return;
      setWorkspace(data);
      setDraft(data.config);
      setStatus(data.status);
      if (data.config.panelShortcut) setPanelShortcut(data.config.panelShortcut);
      select(data.config.layout.primary);
    }).catch((error) => { if (open) setLoadError(errorText(error)); });
    return () => { open = false; offOpened(); offHidden(); };
  }, []);

  const ready = Boolean(workspace);
  useEffect(() => {
    if (!visible || !ready) return;
    let open = true;
    let timer: number;
    async function poll() {
      try {
        const next = await Controller.status();
        if (open) setStatus(next);
      } catch (error) {
        if (open) setMessage({ text: errorText(error), error: true });
      } finally {
        if (open) timer = window.setTimeout(poll, 250);
      }
    }
    void poll();
    return () => { open = false; window.clearTimeout(timer); };
  }, [visible, ready]);

  const handleCommandKey = useEffectEvent(hotkeys);
  useEffect(() => {
    function listener(event: KeyboardEvent) { handleCommandKey(event); }
    window.addEventListener("keydown", listener);
    return () => window.removeEventListener("keydown", listener);
  }, []);

  useEffect(() => {
    if (!message || message.error) return;
    const timer = setTimeout(() => setMessage(undefined), 2800);
    return () => clearTimeout(timer);
  }, [message]);

  if (!workspace || !draft || !status) {
    return <div className="startup"><Brand /><p>{loadError || t("common.loading")}</p></div>;
  }

  const layout = draft.layout;
  const mac = isMacOS(status.localOs);
  const mod = primaryModKey(mac);
  const localName = status.localName || layout.primary;
  const routing = status.routing?.pointer ? status.routing : draft.routing;
  const presets = draft.presets ?? [];
  const layoutPresets = draft.layoutPresets ?? [];
  const activeLayoutId = status.activeLayoutId || draft.activeLayoutId || "";
  const keymap: Keymap = draft.keymap ?? {
    leader: mac ? "Super+Alt+L" : "Ctrl+Alt+L", timeoutMs: 1500, bindings: [],
    macShortcuts: { enabled: false, winTap: "stage_manager" },
  };
  const dirty = JSON.stringify({ ...draft, routing: null, presets: null, layoutPresets: null, activeLayoutId: null, keymap: null, panelShortcut: null, trustedPeers: null }) !==
    JSON.stringify({ ...workspace.config, routing: null, presets: null, layoutPresets: null, activeLayoutId: null, keymap: null, panelShortcut: null, trustedPeers: null });

  const focused = Object.hasOwn(layout.screens, selected) ? selected : layout.primary;
  const connections = Object.keys(status.peers ?? {}).length;
  const discovered = status.discovered ?? [];
  const pending = status.pending ?? [];
  const outgoing = status.outgoing ?? null;

  const deviceNames = new Set<string>([
    localName,
    ...Object.keys(layout.screens),
    ...Object.keys(status.peers ?? {}),
    ...discovered.map((d) => d.name),
  ]);
  const devices = Array.from(deviceNames).map((name) => {
    const isLocal = name === localName;
    const peer = status.peers?.[name];
    const disc = discovered.find((d) => d.name === name);
    return {
      name,
      local: isLocal,
      online: isLocal || Boolean(peer),
      os: isLocal ? status.localOs : peer?.os ?? disc?.os ?? "",
    };
  });

  function edit(changes: Partial<Config>) {
    setDraft((current) => current && { ...current, ...changes });
    setMessage(undefined);
  }

  function notify(text: string, error = false) { setMessage({ text, error }); }
  function navigate(next: Tab) { setTab(next); }

  function handleToggleLang() {
    const next = toggleLang();
    notify(next === "en" ? "Switched to English" : "已切换为中文");
  }

  function cycleTab(delta: number) {
    const idx = tabDefs.findIndex((entry) => entry.id === tab);
    if (idx < 0) return;
    const next = tabDefs[(idx + delta + tabDefs.length) % tabDefs.length];
    navigate(next.id);
    if (document.activeElement instanceof HTMLElement) {
      document.activeElement.blur();
    }
  }

  function hotkeys(event: KeyboardEvent) {
    if (!status || !draft || event.isComposing || (event.target instanceof Element && event.target.closest("dialog"))) return;
    if (event.key === "Tab" && tab !== "commands" && !event.altKey) {
      const inEditable = event.target instanceof HTMLElement &&
        (event.target.tagName === "INPUT" || event.target.tagName === "TEXTAREA" || event.target.tagName === "SELECT" || event.target.isContentEditable);
      if (!inEditable || event.ctrlKey || event.metaKey) {
        event.preventDefault();
        cycleTab(event.shiftKey ? -1 : 1);
        return;
      }
    }
    if (event.key === "Escape") {
      event.preventDefault();
      if (tab !== "commands") setTab("commands");
      else void Panel.dismiss();
      return;
    }
    if (!(event.ctrlKey || event.metaKey) || event.altKey || event.repeat) return;
    const key = event.key.toLowerCase();
    if (key === "k") {
      event.preventDefault();
      if (tab === "commands") document.querySelector<HTMLInputElement>("[data-command-search]")?.select();
      else setTab("commands");
    } else if (key === "s") {
      event.preventDefault();
      if (dirty) void saveConfig();
    } else if (key >= "1" && key <= "5") {
      const targetTab = tabDefs[Number(key) - 1];
      if (targetTab) {
        event.preventDefault();
        navigate(targetTab.id);
      }
    }
  }

  async function syncWorkspace() {
    const data = await Controller.workspace();
    setWorkspace(data);
    setDraft(data.config);
    setStatus(data.status);
  }

  async function saveConfig() {
    if (!draft) return;
    try {
      await Controller.save({ ...draft, routing, presets, keymap });
      await syncWorkspace();
      notify(t("toast.saved"));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function toggleClipboard() {
    if (!draft) return;
    const next = { ...draft, clipboard: !draft.clipboard, routing, presets, keymap };
    setDraft(next);
    try {
      await Controller.save(next);
      await syncWorkspace();
      notify(next.clipboard ? t("toast.clipOn") : t("toast.clipOff"));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function connectPeer(address: string, fingerprint: string, name: string) {
    try {
      await Controller.connectPeer(address, fingerprint, name);
      setStatus(await Controller.status());
      notify(t("toast.inviteSent", { target: name || address }));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function acceptPair(id: string) {
    try {
      await Controller.acceptPair(id);
      await syncWorkspace();
      notify(t("toast.accepted"));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function rejectPair(id: string) {
    try {
      await Controller.rejectPair(id);
      setStatus(await Controller.status());
      notify(t("toast.rejected"));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function forgetTrusted(fp: string) {
    try {
      await Controller.forgetTrusted(fp);
      await syncWorkspace();
      notify(t("toast.forgotten"));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function installCable() {
    if (cableSetupOpen) return;
    setCableSetupOpen(true);
    try {
      await Controller.installCable(lang);
      setStatus(await Controller.status());
    } catch (error) {
      notify(errorText(error), true);
    } finally {
      setCableSetupOpen(false);
    }
  }

  async function updateMicrophone(source: string) {
    try {
      await Controller.setMicrophone(source);
      setStatus(await Controller.status());
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function answerMicrophone(peer: string, allow: boolean) {
    try {
      await Controller.respondMicrophone(peer, allow);
      setStatus(await Controller.status());
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function updateRouting(next: RoutingState) {
    try {
      const applied = await Controller.setRouting(next);
      setStatus((cur) => cur && { ...cur, routing: applied });
      setDraft((cur) => cur && { ...cur, routing: applied });
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function applyPreset(id: string) {
    try {
      const applied = await Controller.applyPreset(id);
      setStatus((cur) => cur && { ...cur, routing: applied });
      setDraft((cur) => cur && { ...cur, routing: applied });
      const label = presets.find((p) => p.id === id)?.name;
      if (label) notify(t("toast.switchedPreset", { name: label }));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function runBinding(id: string) {
    try {
      const applied = await Controller.runBinding(id);
      const b = keymap.bindings.find((item) => item.id === id);
      if (b?.action === "apply_layout") {
        await syncWorkspace();
      } else {
        setStatus((cur) => cur && { ...cur, routing: applied });
        setDraft((cur) => cur && { ...cur, routing: applied });
      }
      if (b) notify(t("toast.ranBinding", { name: b.label || describeBindingAction(b, presets, localName, t, layoutPresets) }));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function applyLayoutPreset(id: string) {
    try {
      const nextLayout = await Controller.applyLayoutPreset(id);
      setDraft((cur) => cur && { ...cur, layout: nextLayout, activeLayoutId: id });
      setWorkspace((cur) => cur && { ...cur, config: { ...cur.config, layout: nextLayout, activeLayoutId: id } });
      setStatus((cur) => cur && { ...cur, layout: nextLayout, activeLayoutId: id });
      const lp = layoutPresets.find((item) => item.id === id);
      if (lp) notify(t("toast.switchedLayout", { name: lp.name }));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function persistLayoutPresets(nextList: LayoutPreset[], activateId?: string) {
    await Controller.saveLayoutPresets(nextList);
    setDraft((cur) => cur && { ...cur, layoutPresets: nextList });
    setWorkspace((cur) => cur && { ...cur, config: { ...cur.config, layoutPresets: nextList } });
    if (activateId) {
      await applyLayoutPreset(activateId);
    }
  }

  async function saveLayoutPresetModal(name: string): Promise<string> {
    const trimmed = name.trim();
    if (!trimmed) return t("toast.enterName");
    try {
      if (layoutPresetModal?.mode === "rename" && layoutPresetModal.preset) {
        const next = layoutPresets.map((lp) => (lp.id === layoutPresetModal.preset!.id ? { ...lp, name: trimmed } : lp));
        await persistLayoutPresets(next);
        setLayoutPresetModal(null);
        notify(t("toast.renamed", { name: trimmed }));
        return "";
      }
      const id = `layout-${Date.now()}`;
      const snapshotRects = resolveLayoutRectsForStatus(layout, status);
      const created: LayoutPreset = {
        id,
        name: trimmed,
        layout: { primary: layout.primary, screens: { ...layout.screens }, rects: snapshotRects },
      };
      await persistLayoutPresets([...layoutPresets, created], id);
      setLayoutPresetModal(null);
      notify(t("toast.savedLayout", { name: trimmed }));
      return "";
    } catch (error) {
      return errorText(error);
    }
  }

  async function overwriteLayoutPreset(id: string) {
    const target = layoutPresets.find((lp) => lp.id === id);
    if (!target) return;
    try {
      const snapshotRects = resolveLayoutRectsForStatus(layout, status);
      const next = layoutPresets.map((lp) =>
        lp.id === id
          ? { ...lp, layout: { primary: layout.primary, screens: { ...layout.screens }, rects: snapshotRects } }
          : lp
      );
      await persistLayoutPresets(next, id);
      notify(t("toast.updatedLayout", { name: target.name }));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function deleteLayoutPreset(id: string) {
    if (layoutPresets.length <= 1) return notify(t("toast.keepOneLayout"), true);
    try {
      await persistLayoutPresets(layoutPresets.filter((lp) => lp.id !== id));
      notify(t("toast.deletedLayout"));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function saveKeymap(next: Keymap) {
    try {
      const saved = await Controller.saveKeymap(next);
      setDraft((cur) => cur && { ...cur, keymap: saved });
      setWorkspace((cur) => cur && { ...cur, config: { ...cur.config, keymap: saved } });
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function savePanelShortcut(chord: string) {
    try {
      const saved = await Panel.setShortcut(chord);
      setPanelShortcut(saved);
      setShortcut(true);
      setDraft((cur) => cur && { ...cur, panelShortcut: saved });
      setWorkspace((cur) => cur && { ...cur, config: { ...cur.config, panelShortcut: saved } });
      notify(t("toast.summonUpdated", { keys: formatChordText(saved, mac) }));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function resetKeymap() {
    try {
      const saved = await Controller.resetKeymap();
      setDraft((cur) => cur && { ...cur, keymap: saved });
      setWorkspace((cur) => cur && { ...cur, config: { ...cur.config, keymap: saved } });
      notify(t("toast.resetKeymap"));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function persistPresets(nextPresets: Preset[], activePresetId?: string) {
    await Controller.savePresets(nextPresets);
    setDraft((cur) => cur && { ...cur, presets: nextPresets });
    setWorkspace((cur) => cur && { ...cur, config: { ...cur.config, presets: nextPresets } });
    if (activePresetId) {
      const applied = await Controller.setRouting({ ...routing, presetId: activePresetId, revision: routing.revision + 1 });
      setStatus((cur) => cur && { ...cur, routing: applied });
      setDraft((cur) => cur && { ...cur, routing: applied });
    }
  }

  async function savePresetModal(name: string): Promise<string> {
    const trimmed = name.trim();
    if (!trimmed) return t("toast.enterName");
    try {
      if (presetModal?.mode === "rename" && presetModal.preset) {
        const next = presets.map((p) => (p.id === presetModal.preset!.id ? { ...p, name: trimmed } : p));
        await persistPresets(next);
        setPresetModal(null);
        notify(t("toast.renamed", { name: trimmed }));
        return "";
      }
      const id = `profile-${Date.now()}`;
      const created: Preset = {
        id,
        name: trimmed,
        shortcut: "",
        pointer: routing.pointer,
        keyboard: routing.keyboard,
        audio: routing.audio,
      };
      await persistPresets([...presets, created], id);
      setPresetModal(null);
      notify(t("toast.savedPreset", { name: trimmed }));
      return "";
    } catch (error) {
      return errorText(error);
    }
  }

  async function overwritePreset(id: string) {
    const target = presets.find((p) => p.id === id);
    if (!target) return;
    try {
      const next = presets.map((p) =>
        p.id === id
          ? { ...p, pointer: routing.pointer, keyboard: routing.keyboard, audio: routing.audio }
          : p
      );
      await persistPresets(next, id);
      notify(t("toast.updatedPreset", { name: target.name }));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function deletePreset(id: string) {
    if (presets.length <= 1) return notify(t("toast.keepOnePreset"), true);
    try {
      await persistPresets(presets.filter((p) => p.id !== id));
      notify(t("toast.deletedPreset"));
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  function updateLayout(next: Layout) { edit({ layout: next }); }

  function moveRect(name: string, rect: ScreenRect) {
    updateLayout(applyScreenRect(layout, status, name, rect));
  }

  function alignScreen(name: string, side: EdgeSide, align: EdgeAlign) {
    updateLayout(placeScreenSideAlign(layout, status, name, side, align));
  }

  function resizeScreen(name: string, w: number, h: number) {
    updateLayout(updateScreenResolution(layout, status, name, w, h));
  }

  function rename(name: string, raw: string): string {
    const value = raw.trim();
    const issue = validateName(layout, value, name);
    if (issue || value === name) return issue;
    const screens = Object.fromEntries(Object.entries(layout.screens).map(([key, cell]) => [key === name ? value : key, cell]));
    const rects = layout.rects
      ? Object.fromEntries(Object.entries(layout.rects).map(([key, rect]) => [key === name ? value : key, rect]))
      : undefined;
    edit({
      layout: { primary: layout.primary === name ? value : layout.primary, screens, rects },
      name: draft?.name === name ? value : draft?.name,
    });
    select(value);
    return "";
  }

  function addAt(preferred?: Cell) {
    const cell = preferred ?? availableCell(layout, focused);
    if (!cell || Object.keys(layout.screens).length >= 32) return notify(t("toast.noSlot"), true);
    setAdding(cell);
  }

  function add(name: string, cell: Cell) {
    const nextBase: Layout = { primary: layout.primary, screens: { ...layout.screens, [name]: cell } };
    const error = validateLayout(nextBase);
    if (error) return error;
    const prevRects = resolveLayoutRectsForStatus(layout, status);
    const nextRects = resolveLayoutRectsForStatus(
      { ...nextBase, rects: prevRects },
      status,
    );
    updateLayout({ ...nextBase, rects: nextRects });
    select(name);
    setAdding(undefined);
    return "";
  }

  function remove(name: string) {
    const { [name]: _removed, ...screens } = layout.screens;
    const nextBase: Layout = { primary: layout.primary, screens };
    const error = validateLayout(nextBase);
    setRemoving(undefined);
    if (error) return notify(error, true);
    const prevRects = resolveLayoutRectsForStatus(layout, status);
    const { [name]: _removedRect, ...restRects } = prevRects;
    const nextRects = resolveLayoutRectsForStatus({ ...nextBase, rects: restRects }, status);
    updateLayout({ ...nextBase, rects: nextRects });
    select(layout.primary);
  }

  async function copy() {
    try { await Controller.copyFingerprint(); notify(t("toast.copiedPin")); }
    catch (error) { notify(errorText(error), true); }
  }

  async function checkUpdates() {
    try {
      const st = await Controller.checkForUpdates();
      setStatus((cur) => cur && { ...cur, update: st });
      if (st.latest?.isNewer) {
        notify(t("update.toast.checkedNew", { tag: st.latest.tag }));
      } else {
        notify(t("update.toast.upToDate", { tag: st.currentTag || "v0.3.2" }));
      }
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function installUpdateTag(tag: string) {
    try {
      const st = await Controller.installUpdateTag(tag);
      setStatus((cur) => cur && { ...cur, update: st });
      if (st.phase === "ready") {
        notify(t("update.toast.ready", { tag: st.selected?.tag || tag }));
      }
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function restartToUpdate() {
    try {
      await Controller.restartToUpdate();
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  async function openReleasePage(tag: string) {
    try {
      await Controller.openReleasePage(tag);
    } catch (error) {
      notify(errorText(error), true);
    }
  }

  const activeName = status.activePointer === localName ? t("common.local") : status.activePointer;
  const recovery = status.recovery;
  const recoveryLabel = recovery?.state === "stalled" ? t("recovery.stalled")
    : recovery?.state === "retrying" ? t("recovery.retrying")
    : recovery?.state === "restored" ? t("recovery.restored")
    : recovery?.state === "failed" ? t("recovery.failed")
    : t("recovery.lost");
  const interrupted = recovery && recovery.state !== "restored";
  const needsPermission = status.phase === "permission";
  const showWarning = needsPermission || (interrupted && (recovery.state === "stalled" || !connections));
  const mic = status.microphone;
  const micPeers = Object.entries(status.peers ?? {}).filter(([, device]) => device.micEnabled);
  const micDevices = new Map(micPeers);
  if (micPeers.length) micDevices.set(localName, status.local);
  const driverHint = (name: string) => t("mic.needsDriver", {
    name, driver: micDevices.get(name)?.os === "darwin" ? "BlackHole 2ch" : "VB-CABLE",
  });
  const micHint = mic.pending ? t("mic.pending", { name: mic.source })
    : mic.error === "cable" ? driverHint(mic.target)
    : mic.error === "permission" ? t("mic.permission", { name: mic.source })
    : mic.error === "output" ? t("mic.outputError", { name: mic.target })
    : mic.error ? t("mic.inputError", { name: mic.source })
    : mic.source === mic.target ? t("mic.local", { name: mic.source })
    : mic.active && !mic.level ? t("mic.silent", { name: mic.source })
    : t(mic.active ? "mic.live" : "mic.start", { name: mic.target });
  const summary = (
    <span className={`status-pill ${showWarning ? "pending" : connections > 0 ? "success" : outgoing ? "pending" : ""}`}>
      <i />
      {needsPermission ? t("status.permission") : showWarning ? recoveryLabel : connections > 0
        ? t("status.linkedCount", { n: connections })
        : outgoing
          ? t("status.waitingAccept")
          : discovered.length > 0
            ? t("status.foundCount", { n: discovered.length })
            : t("status.lanReady")}
      {!showWarning && connections === 1 && <Latency ms={Object.values(status.peers)[0].rttMs} />}
      {mic.source && (
        <span className="pointer-now" title={micHint}>
          <Mic size={13} /> <span>{mic.source}{mic.error ? " !" : mic.pending ? " …" : ""}</span>
          {mic.active && <span className="audio-meter" aria-label={micHint}>
            <i style={{ width: `${Math.min(100, mic.level * 300)}%` }} />
          </span>}
        </span>
      )}
      {!showWarning && connections > 0 && activeName && (
        <span className="pointer-now" title={t("matrix.ptrSourceNow", { name: status.activePointer })}>
          <MousePointer2 size={12} /> <span>{t("matrix.ptrSourceNow", { name: activeName })}</span>
        </span>
      )}
    </span>
  );

  const nearbyCommands: Command[] = discovered
    .filter((d) => !d.connected)
    .map((dev) => ({
      id: `nearby-${dev.fingerprint}`,
      section: t("palette.section.nearby"),
      title: dev.trusted ? t("palette.cmd.reconnect", { name: dev.name }) : t("palette.cmd.invite", { name: dev.name }),
      hint: t("palette.cmd.nearbyHint", {
        os: dev.os === "darwin" ? "macOS" : dev.os === "windows" ? "Windows" : dev.os,
        addr: dev.address,
        code: dev.code,
      }),
      keywords: `connect pair nearby device 发现 连接 邀请 ${dev.name} ${dev.os} ${dev.address}`,
      icon: Link2,
      tone: "green",
      run: () => void connectPeer(dev.address, dev.fingerprint, dev.name),
    }));

  const toCommand = (b: KeyBinding, section: string, searchOnly = false): Command => {
    const isActivePreset = b.action === "apply_preset" && routing.presetId === b.target;
    const isActiveLayout = b.action === "apply_layout" && activeLayoutId === b.target;
    const isActivePointer = b.action === "set_pointer" &&
      (routing.pointer.source || "any") === (b.source || "any") &&
      (routing.pointer.target || "edge") === (b.target || "edge");
    const isActiveAudio = b.action === "set_audio" && (
      (b.target === "off" && !routing.audio.enabled) ||
      (routing.audio.enabled && routing.audio.target === b.target)
    );
    const active = isActivePreset || isActiveLayout || isActivePointer || isActiveAudio;
    const keys = formatBindingKeys(b, keymap.leader, mac);
    const matchedLayout = b.action === "apply_layout" ? layoutPresets.find((lp) => lp.id === b.target) : undefined;
    const desc = describeBindingAction(b, presets, localName, t, layoutPresets);
    return {
      id: `binding-${b.id}`,
      section,
      title: lang === "en" ? desc : (b.label || desc),
      hint: desc,
      keywords: `binding shortcut leader 快捷 指令 ${b.label} ${b.sequence} ${b.action} ${b.target} ${b.source} ${desc}`,
      icon: bindingIcon(b.action),
      tone: active ? "accent" : b.action.includes("audio") && routing.audio.enabled ? "green" : "neutral",
      active,
      keys: keys.length > 0 ? keys : undefined,
      preview: matchedLayout ? (
        <MiniLayoutPreview
          title={matchedLayout.name}
          layout={matchedLayout.layout}
          localName={localName}
          local={status.local}
          peers={status.peers ?? {}}
          active={isActiveLayout}
        />
      ) : undefined,
      searchOnly,
      run: () => void runBinding(b.id),
    };
  };

  const pinnedCommands = keymap.bindings.filter((b) => b.pinned).map((b) => toCommand(b, t("palette.section.quick"), false));
  const extraBindingCommands = keymap.bindings.filter((b) => !b.pinned).map((b) => toCommand(b, t("palette.section.other"), true));

  const pinnedLayoutIds = new Set(
    keymap.bindings.filter((b) => b.pinned && b.action === "apply_layout").map((b) => b.target)
  );
  const layoutCommands: Command[] = layoutPresets
    .filter((lp) => !pinnedLayoutIds.has(lp.id))
    .map((lp) => {
      const origin = lp.layout.screens[lp.layout.primary] ?? { column: 0, row: 0 };
      const lpRects = resolveLayoutRectsForStatus(lp.layout, status);
      const primaryRect = lpRects[lp.layout.primary];
      const summaryDirs = Object.entries(lp.layout.screens)
        .filter(([name]) => name !== lp.layout.primary)
        .map(([name, c]) => `${name} (${describeRectRelation(primaryRect, lpRects[name], c.column - origin.column, c.row - origin.row, t)})`)
        .join(" · ");
      const bound = keymap.bindings.find((b) => b.action === "apply_layout" && b.target === lp.id);
      const keys = bound ? formatBindingKeys(bound, keymap.leader, mac) : [];
      const isActive = activeLayoutId === lp.id;
      return {
        id: `layout-preset-${lp.id}`,
        section: t("palette.section.layout"),
        title: lp.name,
        hint: summaryDirs || t("tab.layout"),
        keywords: `layout position screen 屏幕 相对 位置 布局 排列 左右 上下 right left below ${lp.name} ${summaryDirs}`,
        icon: LayoutGrid,
        tone: isActive ? "accent" : "neutral",
        active: isActive,
        keys: keys.length > 0 ? keys : undefined,
        preview: (
          <MiniLayoutPreview
            title={lp.name}
            layout={lp.layout}
            localName={localName}
            local={status.local}
            peers={status.peers ?? {}}
            active={isActive}
          />
        ),
        run: () => void applyLayoutPreset(lp.id),
      };
    });

  const pinnedPresetIds = new Set(
    keymap.bindings.filter((b) => b.pinned && b.action === "apply_preset").map((b) => b.target)
  );
  const presetCommands: Command[] = presets
    .filter((p) => !pinnedPresetIds.has(p.id))
    .map((preset) => {
      const bound = keymap.bindings.find((b) => b.action === "apply_preset" && b.target === preset.id);
      const keys = bound ? formatBindingKeys(bound, keymap.leader, mac) : [];
      return {
        id: `preset-${preset.id}`,
        section: t("palette.section.presets"),
        title: preset.name,
        hint: `${formatRouteTarget(preset.pointer.source, localName, t)} · ${preset.audio.enabled ? t("footer.audioTo", { target: formatRouteTarget(preset.audio.target, localName, t) }) : t("matrix.summaryAudOff")}`,
        keywords: `preset profile 配置 方案 预设 ${preset.name}`,
        icon: Sparkles,
        tone: routing.presetId === preset.id ? "accent" : "neutral",
        active: routing.presetId === preset.id,
        keys: keys.length > 0 ? keys : undefined,
        searchOnly: true,
        run: () => void applyPreset(preset.id),
      };
    });

  const winKeysCommands: Command[] = devices
    .filter((device) => device.local ? status.local.winKeys : status.peers?.[device.name]?.winKeys)
    .map((device) => ({
      id: `winkeys-${device.name}`,
      section: t("palette.section.workspace"),
      title: t("palette.cmd.winKeys"),
      hint: device.local ? t("palette.cmd.winKeysLocal") : t("palette.cmd.winKeysRemote", { name: device.name }),
      keywords: `winkeys win keys windows mac keyboard shortcuts ctrl alt tab stage manager 快捷键 键盘 台前调度 截图 ${device.name}`,
      icon: Keyboard,
      tone: "neutral",
      run: () => {
        void Controller.openWinKeys(device.name).then(() => {
          if (!device.local) notify(t("palette.cmd.winKeysSent", { name: device.name }));
        }).catch((err) => notify(errorText(err), true));
      },
    }));

  const micCommands: Command[] = [];
  for (const [name, device] of micDevices) {
    if (!device.microphone) continue;
    const selected = mic.source === name;
    const target = status.focus || localName;
    const needsDriver = target !== name && !micDevices.get(target)?.micOutput;
    const hint = selected ? micHint : needsDriver ? driverHint(target) : t("mic.follow");
    const input = device.microphone.replace(/^(?:麦克风|Microphone) \((.+)\)$/i, "$1").replace(/^(麦克风阵列|Microphone Array) \(.+$/i, "$1");
    micCommands.push({
      id: `microphone-${name}`,
      section: t("mic.title"),
      title: t("mic.use", { name }),
      hint: `${input} · ${hint}`,
      keywords: `mic microphone input 麦克风 话筒 语音 输入 跟随 active ${device.microphone} ${device.os}`,
      icon: Mic,
      active: selected && !mic.error && !mic.pending,
      tone: (selected && mic.error) || needsDriver ? "amber" : selected ? "green" : "neutral",
      run: () => {
        if (!selected || mic.error) {
          void updateMicrophone(name);
        }
      },
    });
  }
  if (mic.source) {
    micCommands.push({
      id: "microphone-stop-sharing",
      section: t("mic.title"),
      title: t("mic.stop"),
      hint: t("mic.stopHint"),
      keywords: "mic microphone off 关闭 停用 麦克风",
      icon: MicOff,
      run: () => void updateMicrophone(""),
    });
  }

  const setupCommands: Command[] = [];
  if (mac || status.localOs === "windows") {
    const installed = Boolean(mic.output);
    setupCommands.push({
      id: mac ? "install-blackhole" : "install-vb-cable",
      aliases: ["安装麦克风", "安装麦克风驱动", "安装虚拟麦克风", "installmicrophone"],
      section: t("palette.section.setup"),
      title: t(mac ? "mic.installMac" : "mic.install"),
      hint: t(cableSetupOpen ? "mic.setupOpen" : installed ? "mic.installed" : mac ? "mic.macHint" : "mic.installHint"),
      keywords: `install virtual audio driver 安装声卡 安装虚拟声卡 安装驱动 ${mac ? "blackhole" : "vb-cable vbcable restart reboot 重启"}`,
      icon: Mic,
      tone: installed ? "green" : "amber",
      searchOnly: installed || (mac && !micPeers.some(([, device]) => device.microphone)),
      run: () => void installCable(),
    });
  }

  const workspaceCommands: Command[] = [
    ...winKeysCommands,
    {
      id: "connection",
      section: t("palette.section.workspace"),
      title: t("palette.cmd.nearbyTitle"),
      hint: connections > 0
        ? t("palette.cmd.nearbySub.linked", { n: connections })
        : discovered.length > 0
          ? t("palette.cmd.nearbySub.found", { n: discovered.length })
          : t("palette.cmd.nearbySub.idle"),
      keywords: "nearby pair connect discover lan 附近 设备 发现 配对 连接",
      icon: Radar,
      tone: connections > 0 ? "green" : "neutral",
      keys: [mod, "4"],
      run: () => { void Controller.refreshDiscovery().catch(() => {}); navigate("connection"); },
    },
    {
      id: "routing",
      section: t("palette.section.workspace"),
      title: t("palette.cmd.routingTitle"),
      hint: t("palette.cmd.routingSub"),
      keywords: "routing matrix profile preset 路由 矩阵 配置 预设 设置 settings",
      icon: Sliders,
      tone: "neutral",
      keys: [mod, "1"],
      run: () => navigate("routing"),
    },
    {
      id: "keymap",
      section: t("palette.section.workspace"),
      title: t("palette.cmd.keymapTitle"),
      hint: t("palette.cmd.keymapSub", { leader: formatChordText(keymap.leader, mac) || t("common.none") }),
      keywords: "leader keymap hotkey shortcut 快捷键 前导键 组合键 指令 Windows Mac Ctrl Alt Tab Win 台前调度 前台调度 调度中心 Stage Manager Mission Control",
      icon: CommandIcon,
      tone: "neutral",
      keys: [mod, "2"],
      run: () => navigate("keymap"),
    },
    {
      id: "layout",
      section: t("palette.section.workspace"),
      title: t("palette.cmd.layoutTitle"),
      hint: t("palette.cmd.layoutSub"),
      keywords: "layout screen monitor 屏幕 布局",
      icon: LayoutGrid,
      tone: "neutral",
      keys: [mod, "3"],
      searchOnly: true,
      run: () => navigate("layout"),
    },
    {
      id: "activity",
      section: t("palette.section.workspace"),
      title: t("palette.cmd.activityTitle"),
      hint: t("palette.cmd.activitySub"),
      keywords: "activity log error 日志 状态",
      icon: ListChecks,
      tone: "neutral",
      keys: [mod, "5"],
      searchOnly: true,
      run: () => navigate("activity"),
    },
    {
      id: "switch-lang",
      section: t("palette.section.workspace"),
      title: t("palette.cmd.switchLang"),
      hint: t("palette.cmd.switchLangSub"),
      keywords: "language lang i18n english chinese en zh 语言 中英 切换 中文 英文",
      icon: Globe,
      tone: "neutral",
      searchOnly: true,
      run: handleToggleLang,
    },
    ...(status.update?.phase === "ready"
      ? [{
          id: "restart-update",
          section: t("palette.section.workspace"),
          title: t("update.cmd.restart", { tag: status.update.selected?.tag || status.update.latest?.tag || "" }),
          hint: t("update.cmd.restartHint"),
          keywords: "update upgrade restart tag release 更新 升级 重启",
          icon: RotateCcw,
          tone: "green" as const,
          run: () => void restartToUpdate(),
        }]
      : status.update?.latest?.isNewer
        ? [{
            id: "install-latest-update",
            section: t("palette.section.workspace"),
            title: t("update.cmd.install", { tag: status.update.latest.tag }),
            hint: t("update.cmd.installHint"),
            keywords: `update upgrade download tag release 更新 升级 下载 ${status.update.latest.tag}`,
            icon: Download,
            tone: "green" as const,
            run: () => {
              if (status.update.canInstall) {
                setTab("activity");
                void installUpdateTag(status.update.latest!.tag);
              } else {
                void openReleasePage(status.update.latest!.tag);
              }
            },
          }]
        : []),
    {
      id: "check-updates",
      section: t("palette.section.workspace"),
      title: t("update.cmd.check"),
      hint: t("update.cmd.checkHint", { tag: status.update?.currentTag || "v0.3.2" }),
      keywords: "update check version tag release github 更新 检查 版本",
      icon: RefreshCw,
      tone: "neutral",
      searchOnly: true,
      run: () => { setTab("activity"); void checkUpdates(); },
    },
    {
      id: "disconnect-all",
      section: t("palette.section.workspace"),
      title: t("palette.cmd.disconnectAll"),
      hint: t("palette.cmd.disconnectAllSub"),
      keywords: "disconnect stop 断开 停止",
      icon: Unplug,
      tone: "accent",
      searchOnly: connections === 0,
      run: () => { void Controller.disconnectAll(); notify(t("toast.disconnectedAll")); },
    },
    {
      id: "quit",
      section: t("palette.section.workspace"),
      title: t("palette.cmd.quit"),
      hint: t("palette.cmd.quitSub"),
      keywords: "quit exit 退出 关闭",
      icon: LogOut,
      tone: "accent",
      searchOnly: true,
      run: () => void Panel.quit(),
    },
  ];

  const commands: Command[] = [
    ...nearbyCommands,
    ...pinnedCommands,
    ...micCommands,
    ...setupCommands,
    ...layoutCommands,
    ...presetCommands,
    ...extraBindingCommands,
    ...workspaceCommands,
  ];

  const shortPtr = activeName || (routing.pointer.source === "any" ? t("footer.any") : routing.pointer.source === localName ? t("common.local") : routing.pointer.source);
  const shortAudio = routing.audio.enabled
    ? t("footer.audioTo", { target: routing.audio.target === localName ? t("common.local") : routing.audio.target })
    : t("footer.audioOff");
  const footerSummary = t("footer.summary", {
    leader: formatChordText(keymap.leader, mac) || t("common.none"),
    ptr: shortPtr,
    audio: shortAudio,
  });

  return (
    <div className="app-shell">
      {recovery && (
        <div className={`pair-banner recovery-banner ${interrupted ? "outgoing" : "incoming"}`} role="status" aria-live="polite">
          <span className="pair-banner-icon">
            {recovery.state === "retrying" ? <RefreshCw size={14} className="spin" />
              : interrupted ? <CircleAlert size={15} /> : <CircleCheck size={15} />}
          </span>
          <div className="pair-banner-text">
            <strong title={recovery.name}>{recovery.name}</strong>
            <b>{recoveryLabel}</b>
            {recovery.state === "retrying" && (
              <span className="retry-count">{t("recovery.attempt", { n: recovery.attempt, total: recovery.limit })}</span>
            )}
            {interrupted && <span>{recovery.state === "stalled" ? t("recovery.stalledDetail")
              : status.focus === localName && status.keyboardFocus === localName ? t("recovery.local") : t("recovery.stopped")}</span>}
          </div>
          <div className="pair-banner-actions">
            {recovery.state === "stalled" ? (
              <button type="button" className="button secondary compact" onClick={() => void Controller.disconnectPeer(recovery.name)}>{t("recovery.disconnect")}</button>
            ) : recovery.state === "retrying" ? (
              <button type="button" className="button secondary compact" onClick={() => void Controller.dismissRecovery(recovery.name)}>{t("recovery.cancel")}</button>
            ) : (
              <>
                {interrupted && tab !== "connection" && (
                  <button type="button" className="button secondary compact" onClick={() => {
                    void Controller.refreshDiscovery();
                    navigate("connection");
                  }}>{t("status.findDevices")}</button>
                )}
                <button type="button" className="icon-button" aria-label={t("recovery.dismiss")} onClick={() => void Controller.dismissRecovery(recovery.name)}><X size={14} /></button>
              </>
            )}
          </div>
        </div>
      )}
      {mic.request && (
        <div className="pair-banner incoming" role="alertdialog" aria-label={t("mic.title")}>
          <span className="pair-banner-icon"><Mic size={14} /></span>
          <div className="pair-banner-text">
            <strong>{mic.request}</strong>
            <span>{t("mic.request")}</span>
          </div>
          <div className="pair-banner-actions">
            <button type="button" className="button secondary compact" onClick={() => void answerMicrophone(mic.request, false)}>{t("pair.reject")}</button>
            <button type="button" className="button primary compact" onClick={() => void answerMicrophone(mic.request, true)}>{t("pair.accept")}</button>
          </div>
        </div>
      )}
      {/* Global 1-Click Incoming Pair Approval Banner */}
      {pending.map((req) => (
        <div key={req.id} className="pair-banner incoming" role="alertdialog" aria-label={t("pair.incomingText")}>
          <span className="pair-banner-icon"><Link2 size={14} /></span>
          <div className="pair-banner-text">
            <strong>{req.name}</strong>
            <span className="os-tag">{req.os === "darwin" ? "macOS" : req.os === "windows" ? "Windows" : req.os}</span>
            <span>{t("pair.incomingText")}</span>
            <span className="pair-code">{t("pair.code", { code: req.code })}</span>
          </div>
          <div className="pair-banner-actions">
            <button type="button" className="button secondary compact" onClick={() => void rejectPair(req.id)}>{t("pair.reject")}</button>
            <button type="button" className="button primary compact" onClick={() => void acceptPair(req.id)}>
              <Check size={12} /> {t("pair.accept")}
            </button>
          </div>
        </div>
      ))}

      {/* Global Outgoing Approval Wait Banner */}
      {outgoing && (
        <div className="pair-banner outgoing" role="status">
          <span className="pair-banner-icon"><Radar size={14} /></span>
          <div className="pair-banner-text">
            <strong>
              {outgoing.waiting
                ? t("pair.waiting", { target: outgoing.name || outgoing.address })
                : t("pair.connecting", { target: outgoing.name || outgoing.address })}
            </strong>
            {outgoing.code && <span className="pair-code">{t("pair.code", { code: outgoing.code })}</span>}
          </div>
          <div className="pair-banner-actions">
            <button type="button" className="button secondary compact" onClick={() => void Controller.cancelConnect()}>{t("common.cancel")}</button>
          </div>
        </div>
      )}

      {tab === "commands" ? (
        <CommandPalette
          key={opened}
          commands={commands}
          status={summary}
          shortcut={shortcut}
          panelShortcut={panelShortcut || draft.panelShortcut}
          mac={mac}
          onDismiss={() => void Panel.dismiss()}
        />
      ) : (
        <>
          <header className="workbar draggable">
            <button
              type="button"
              className="back-button"
              aria-label={t("footer.back")}
              title={`${t("footer.back")} (Esc)`}
              onClick={() => navigate("commands")}
            >
              <ArrowLeft size={14} />
            </button>
            <nav className="nav-tabs" aria-label={t("palette.section.workspace")}>
              {tabDefs.map(({ id, titleKey, icon: Icon }) => (
                <button
                  key={id}
                  type="button"
                  aria-current={id === tab ? "page" : undefined}
                  onClick={() => {
                    if (id === "connection") void Controller.refreshDiscovery().catch(() => {});
                    navigate(id);
                  }}
                >
                  <Icon size={13} />
                  <span>{t(titleKey)}</span>
                  {id === "connection" && discovered.length > 0 && connections === 0 && (
                    <span className="tab-dot" />
                  )}
                </button>
              ))}
            </nav>
            <div className="workbar-actions">
              {dirty && <span className="unsaved"><i /> {t("common.unsaved")}</span>}
              {summary}
              {connections > 0 ? (
                <button
                  type="button"
                  className="button compact stop-action"
                  onClick={() => { void Controller.disconnectAll(); notify(t("toast.disconnectedAll")); }}
                >
                  <Unplug size={12} /> {t("status.disconnect")}
                </button>
              ) : (
                <button
                  type="button"
                  className="button compact secondary"
                  onClick={() => { void Controller.refreshDiscovery().catch(() => {}); navigate("connection"); }}
                >
                  <Radar size={12} /> {t("status.findDevices")}
                </button>
              )}
              <span className="header-sep" />
              <button
                type="button"
                className="icon-button close-panel"
                aria-label={t("palette.hidePanel")}
                title={t("palette.hidePanel")}
                onClick={() => void Panel.dismiss()}
              >
                <X size={15} />
              </button>
            </div>
          </header>

          <main className="main">
            <div className="content">
              {(needsPermission || (status.error && tab !== "activity")) && (
                <div className="error-banner" role="status">
                  <CircleAlert size={15} />
                  <span>{needsPermission ? t("status.permissionDetail") : status.error}</span>
                </div>
              )}

              {tab === "routing" && (
                <RoutingMatrix
                  devices={devices}
                  localName={localName}
                  routing={routing}
                  presets={presets}
                  keymap={keymap}
                  status={status}
                  mac={mac}
                  onChangeRouting={(next) => void updateRouting(next)}
                  onApplyPreset={(id) => void applyPreset(id)}
                  onCreatePreset={() => setPresetModal({ mode: "create" })}
                  onEditPreset={(preset) => setPresetModal({ mode: "rename", preset })}
                  onOverwritePreset={(id) => void overwritePreset(id)}
                  onDeletePreset={(id) => void deletePreset(id)}
                />
              )}

              {tab === "keymap" && (
                <KeymapEditor
                  keymap={keymap}
                  panelShortcut={panelShortcut || draft.panelShortcut}
                  presets={presets}
                  layoutPresets={layoutPresets}
                  devices={devices}
                  localName={localName}
                  mac={mac}
                  windows={status.localOs === "windows"}
                  winKeys={winKeysCommands}
                  onSaveKeymap={(next) => void saveKeymap(next)}
                  onSavePanelShortcut={(chord) => void savePanelShortcut(chord)}
                  onResetKeymap={() => void resetKeymap()}
                  onRunBinding={(id) => void runBinding(id)}
                />
              )}

              {tab === "layout" && (
                <div className="layout-view">
                  {(layoutPresets.length > 0 || Object.keys(layout.screens).length > 1) && (
                    <section className="preset-bar" aria-label={t("tab.layout")}>
                      <div className="preset-list">
                        {layoutPresets.map((lp) => {
                          const active = activeLayoutId === lp.id;
                          const bound = keymap.bindings.find((b) => b.action === "apply_layout" && b.target === lp.id);
                          const keys = bound ? formatBindingKeys(bound, keymap.leader, mac) : [];
                          return (
                            <div key={lp.id} className={`preset-chip ${active ? "active" : ""}`}>
                              <button type="button" className="preset-trigger" onClick={() => void applyLayoutPreset(lp.id)}>
                                {active && <Check size={12} className="preset-check" />}
                                <span className="preset-name">{lp.name}</span>
                                {keys.length > 0 && <Keys items={keys} />}
                              </button>
                              {active && (
                                <>
                                  <button
                                    type="button"
                                    className="preset-tool"
                                    title={t("layout.overwriteTip")}
                                    aria-label={t("layout.overwriteTip")}
                                    onClick={() => void overwriteLayoutPreset(lp.id)}
                                  >
                                    <RefreshCw size={11} />
                                  </button>
                                  <button
                                    type="button"
                                    className="preset-tool"
                                    title={t("layout.renameTip")}
                                    aria-label={t("layout.renameTip")}
                                    onClick={() => setLayoutPresetModal({ mode: "rename", preset: lp })}
                                  >
                                    <Pencil size={11} />
                                  </button>
                                  {layoutPresets.length > 1 && (
                                    <button
                                      type="button"
                                      className="preset-tool danger-icon"
                                      title={t("layout.deleteTip")}
                                      aria-label={t("layout.deleteTip")}
                                      onClick={() => void deleteLayoutPreset(lp.id)}
                                    >
                                      <Trash2 size={11} />
                                    </button>
                                  )}
                                </>
                              )}
                            </div>
                          );
                        })}
                      </div>
                      <button type="button" className="button subtle compact" onClick={() => setLayoutPresetModal({ mode: "create" })}>
                        <Plus size={13} /> {t("layout.saveAsPreset")}
                      </button>
                    </section>
                  )}

                  <div className="layout-columns">
                    <section className="panel layout-panel" aria-labelledby="arrangement-title">
                      <div className="panel-header">
                        <div className="panel-title">
                          <h2 id="arrangement-title">{t("layout.title")}</h2>
                          <span className="count-badge">{t("devices.count", { n: Object.keys(layout.screens).length })}</span>
                        </div>
                        <div className="panel-actions">
                          <button
                            type="button"
                            className="button secondary compact"
                            disabled={!dirty}
                            onClick={() => void saveConfig()}
                          >
                            <Save size={13} /> {t("layout.applySave")}
                          </button>
                          <button
                            type="button"
                            className="button subtle compact"
                            onClick={() => addAt()}
                          >
                            <Plus size={14} /> {t("common.add")}
                          </button>
                        </div>
                      </div>
                      <Board
                        layout={layout}
                        status={status}
                        selected={focused}
                        locked={false}
                        onSelect={select}
                        onMoveRect={moveRect}
                      />
                      <div className="canvas-footer">
                        <div className="legend">
                          <span><i className="legend-dot host" /> {t("common.local")}</span>
                          <span><i className="legend-dot online" /> {t("common.connected")}</span>
                          <span><i className="legend-dot offline" /> {t("common.offline")}</span>
                        </div>
                        <span className="muted-inline">{t("layout.footerHint")}</span>
                      </div>
                    </section>

                    <div className="inspector-column">
                      <Inspector
                        key={focused}
                        name={focused}
                        layout={layout}
                        status={status}
                        locked={false}
                        onAlign={alignScreen}
                        onResize={resizeScreen}
                        onRename={rename}
                        onRemove={() => setRemoving(focused)}
                      />
                      <section className="panel option-panel">
                        <div className="option-row">
                          <div className="option-copy">
                            <div className="option-label">
                              <Clipboard size={13} />
                              <span>{t("devices.clipboard")}</span>
                            </div>
                            <p>{t("layout.clipboardSub")}</p>
                          </div>
                          <button
                            className="switch"
                            type="button"
                            role="switch"
                            aria-label={t("devices.clipboard")}
                            aria-checked={draft.clipboard}
                            onClick={() => void toggleClipboard()}
                          >
                            <span />
                          </button>
                        </div>
                      </section>
                    </div>
                  </div>
                </div>
              )}

              {tab === "connection" && (
                <DevicesView
                  status={status}
                  draft={draft}
                  addresses={workspace.addresses}
                  fingerprint={workspace.fingerprint}
                  onRefresh={() => { void Controller.refreshDiscovery().catch(() => {}); notify(t("toast.probed")); }}
                  onConnect={(addr, fp, name) => void connectPeer(addr, fp, name)}
                  onCancelConnect={() => void Controller.cancelConnect()}
                  onDisconnectPeer={(name) => { void Controller.disconnectPeer(name); notify(t("toast.disconnectedOne", { name })); }}
                  onForgetTrusted={(fp) => void forgetTrusted(fp)}
                  onCopyFingerprint={() => void copy()}
                  onToggleClipboard={() => void toggleClipboard()}
                />
              )}

              {tab === "activity" && (
                <div className="activity-view">
                  <UpdatePanel
                    update={status.update ?? { currentVersion: "0.3.2", currentTag: "v0.3.2", platform: "", phase: "idle", canInstall: false }}
                    onCheck={() => void checkUpdates()}
                    onInstallTag={(tag) => void installUpdateTag(tag)}
                    onRestart={() => void restartToUpdate()}
                    onOpenRelease={(tag) => void openReleasePage(tag)}
                  />
                  <section className="panel activity-panel">
                    <div className="panel-header">
                      <div className="panel-title">
                        <h2>{t("activity.title")}</h2>
                        <span className="count-badge">{t("keymap.count", { n: status.records.length })}</span>
                      </div>
                    </div>
                    {status.records.length ? (
                      <ol className="activity-list">
                        {status.records.slice().reverse().map((record, index) => (
                          <li key={`${record.time}-${index}`}>
                            <time>{record.time}</time>
                            <i className={`record-dot ${record.level}`} />
                            <span>{record.text}</span>
                          </li>
                        ))}
                      </ol>
                    ) : (
                      <div className="empty-activity">
                        <ListChecks size={24} strokeWidth={1.6} />
                        <h3>{t("activity.emptyTitle")}</h3>
                        <p>{t("activity.emptyDesc")}</p>
                      </div>
                    )}
                  </section>
                </div>
              )}
            </div>
          </main>

          <footer className="workspace-footer draggable">
            <div className="footer-left">
              <Brand compact />
              <span className="footer-sep" />
              <span className="footer-note" title={footerSummary}>{footerSummary}</span>
            </div>
            <div className="footer-actions">
              {dirty && (
                <>
                  <button type="button" className="footer-action primary" onClick={() => void saveConfig()}>
                    <span>{t("common.save")}</span>
                    <Keys items={[mod, "S"]} />
                  </button>
                  <span className="footer-sep" />
                </>
              )}
              <button
                type="button"
                className={`lang-chip ${status.update?.phase === "ready" || status.update?.latest?.isNewer ? "update-ready" : ""}`}
                title={t("update.title")}
                onClick={() => setTab("activity")}
              >
                {status.update?.phase === "ready"
                  ? `↻ ${status.update.selected?.tag || status.update.latest?.tag}`
                  : status.update?.latest?.isNewer
                    ? `↑ ${status.update.latest.tag}`
                    : (status.update?.currentTag || "v0.3.2")}
              </button>
              <button type="button" className="lang-chip" title={t("footer.langTitle")} onClick={handleToggleLang}>
                {t("footer.langLabel")}
              </button>
              <span className="footer-sep" />
              <button type="button" className="footer-action" onClick={() => cycleTab(1)}>
                <span>{t("footer.switchTab")}</span>
                <Keys items={["Tab"]} />
              </button>
              <span className="footer-sep" />
              <button type="button" className="footer-action" onClick={() => setTab("commands")}>
                <span>{t("footer.commands")}</span>
                <Keys items={[mod, "K"]} />
              </button>
              <span className="footer-sep" />
              <button type="button" className="footer-action" onClick={() => setTab("commands")}>
                <span>{t("footer.back")}</span>
                <Keys items={["Esc"]} />
              </button>
            </div>
          </footer>
        </>
      )}

      {/* Live Which-Key Leader HUD */}
      {status.leader?.active && (
        <div className="leader-hud" role="status" aria-live="polite">
          <span className="leader-hud-badge">
            <Keys items={["Leader", ...(status.leader.prefix ? status.leader.prefix.split(" ") : [])]} />
          </span>
          <div className="leader-hud-hints">
            {(status.leader.hints ?? []).slice(0, 6).map((h) => (
              <span key={h.key} className="leader-hud-item">
                <kbd>{h.key}</kbd> {h.label}
              </span>
            ))}
          </div>
        </div>
      )}

      {message && (
        <div className={`toast ${message.error ? "toast-error" : ""}`} role={message.error ? "alert" : "status"}>
          {message.error ? <CircleAlert size={15} className="toast-icon" /> : <CircleCheck size={15} className="toast-icon" />}
          <span>{message.text}</span>
          <button type="button" className="icon-button" aria-label={t("common.close")} onClick={() => setMessage(undefined)}>
            <X size={13} />
          </button>
        </div>
      )}

      {adding && (
        <NameDialog
          layout={layout}
          cell={adding}
          onClose={() => setAdding(undefined)}
          onAdd={(name) => add(name, adding)}
        />
      )}

      {presetModal && (
        <PresetDialog
          title={presetModal.mode === "rename" ? t("modal.presetRenameTitle") : t("modal.presetCreateTitle")}
          description={t("modal.presetDesc")}
          placeholder={t("modal.presetPh")}
          initialName={presetModal.preset?.name ?? ""}
          onClose={() => setPresetModal(null)}
          onSave={savePresetModal}
        />
      )}

      {layoutPresetModal && (
        <PresetDialog
          title={layoutPresetModal.mode === "rename" ? t("modal.layoutRenameTitle") : t("modal.layoutCreateTitle")}
          description={t("modal.layoutDesc")}
          placeholder={t("modal.layoutPh")}
          initialName={layoutPresetModal.preset?.name ?? ""}
          onClose={() => setLayoutPresetModal(null)}
          onSave={saveLayoutPresetModal}
        />
      )}

      {removing && (
        <Modal title={t("modal.removeScreenTitle")} onClose={() => setRemoving(undefined)}>
          <p className="modal-description">
            {t("modal.removeScreenDesc", { name: removing })}
          </p>
          <div className="modal-actions">
            <button type="button" className="button secondary" onClick={() => setRemoving(undefined)}>{t("common.cancel")}</button>
            <button type="button" className="button danger" onClick={() => remove(removing)}>{t("layout.removeScreen")}</button>
          </div>
        </Modal>
      )}
    </div>
  );
}

const RESOLUTION_PRESETS = [
  { label: "4K", title: "4K (3840 × 2160)", w: 3840, h: 2160 },
  { label: "2K", title: "2K (2560 × 1440)", w: 2560, h: 1440 },
  { label: "1080p", title: "1080p (1920 × 1080)", w: 1920, h: 1080 },
  { label: "14\"", title: "Mac 14\" (1512 × 982)", w: 1512, h: 982 },
] as const;

const SIDE_BUTTONS: Array<{ side: EdgeSide; icon: typeof ArrowRight; labelKey: "layout.dir.left" | "layout.dir.right" | "layout.dir.up" | "layout.dir.down" }> = [
  { side: "left", icon: ArrowLeft, labelKey: "layout.dir.left" },
  { side: "right", icon: ArrowRight, labelKey: "layout.dir.right" },
  { side: "top", icon: ArrowUp, labelKey: "layout.dir.up" },
  { side: "bottom", icon: ArrowDown, labelKey: "layout.dir.down" },
];

function Inspector({ name, layout, status, locked, onAlign, onResize, onRename, onRemove }: {
  name: string;
  layout: Layout;
  status: Status;
  locked: boolean;
  onAlign: (name: string, side: EdgeSide, align: EdgeAlign) => void;
  onResize: (name: string, w: number, h: number) => void;
  onRename: (name: string, raw: string) => string;
  onRemove: () => void;
}) {
  const { t } = useI18n();
  const local = name === layout.primary;
  const device = local ? status.local : status.peers?.[name];
  const rects = resolveLayoutRectsForStatus(layout, status);
  const primaryRect = rects[layout.primary];
  const rect = rects[name];
  const position = layout.screens[name];
  const origin = layout.screens[layout.primary];
  const relation = !local && primaryRect && rect ? getScreenRelation(primaryRect, rect) : null;
  const activeSide: EdgeSide = relation?.side ?? "right";
  const activeAlign: EdgeAlign = relation && relation.align !== "custom" ? relation.align : "center";
  const horiz = activeSide === "left" || activeSide === "right";
  const liveDetected = Boolean(device && device.width > 0 && device.height > 0);
  const [value, setValue] = useState(name);
  const [error, setError] = useState("");
  const Icon = local ? Monitor : Laptop;
  function submit(event: FormEvent) { event.preventDefault(); setError(onRename(name, value)); }

  return (
    <section className="panel inspector">
      <div className="device-heading">
        <span className={`device-icon ${local ? "host" : device ? "online" : ""}`}>
          <Icon size={14} />
        </span>
        <div className="device-copy">
          <strong title={name}>{name}</strong>
          <span>
            {local
              ? t("layout.inspectorHost")
              : device
                ? t("layout.inspectorRemote", { os: device.os || t("common.online") })
                : t("layout.inspectorOffline")}
          </span>
        </div>
      </div>

      <form onSubmit={submit} className="inspector-form">
        <label className="field">
          {t("layout.deviceName")}
          <div className="inline-edit">
            <input
              value={value}
              onChange={(event) => { setValue(event.target.value); setError(""); }}
              disabled={locked}
            />
            {value.trim() !== name && (
              <button type="submit" disabled={locked} className="button subtle compact">{t("common.confirm")}</button>
            )}
          </div>
        </label>
        {error && <span className="field-error">{error}</span>}
      </form>

      <div className="meta-section">
        <div className="meta-row resolution-row">
          <span className="meta-label">
            {t("layout.resolution")}
            {liveDetected && <em className="live-tag">{t("layout.resLive")}</em>}
          </span>
          <b>{rect ? `${rect.w} × ${rect.h}` : "—"}</b>
        </div>
        {!liveDetected && (
          <div className="res-preset-row" aria-label={t("layout.resPreset")}>
            {RESOLUTION_PRESETS.map((rp) => (
              <button
                key={rp.label}
                type="button"
                className={`res-chip ${rect && rect.w === rp.w && rect.h === rp.h ? "active" : ""}`}
                disabled={locked}
                onClick={() => onResize(name, rp.w, rp.h)}
                title={rp.title}
              >
                {rp.label}
              </button>
            ))}
          </div>
        )}

        {!local && (
          <>
            <div className="meta-row">
              <span className="meta-label">{t("layout.position")}</span>
              <span className="relation-badge">
                {describeRectRelation(
                  primaryRect,
                  rect,
                  position.column - origin.column,
                  position.row - origin.row,
                  t,
                )}
              </span>
            </div>
            <div className="nudge-row" aria-label={t("layout.position")}>
              {SIDE_BUTTONS.map(({ side, icon: Move, labelKey }) => (
                <button
                  key={side}
                  type="button"
                  className={`icon-button nudge ${activeSide === side ? "active" : ""}`}
                  disabled={locked}
                  onClick={() => onAlign(name, side, activeAlign)}
                  title={t(labelKey)}
                  aria-label={t(labelKey)}
                >
                  <Move size={13} />
                </button>
              ))}
            </div>
            <div className="align-row" aria-label={t("layout.alignment")}>
              {(["start", "center", "end"] as const).map((a) => {
                const label = a === "start"
                  ? t(horiz ? "layout.alignTop" : "layout.alignLeft")
                  : a === "end"
                    ? t(horiz ? "layout.alignBottom" : "layout.alignRight")
                    : t("layout.alignCenter");
                return (
                  <button
                    key={a}
                    type="button"
                    className={`align-chip ${relation?.align === a ? "active" : ""}`}
                    disabled={locked}
                    onClick={() => onAlign(name, activeSide, a)}
                  >
                    {label}
                  </button>
                );
              })}
            </div>
          </>
        )}
      </div>

      {!local && (
        <button type="button" className="button remove-button" disabled={locked} onClick={onRemove}>
          <Trash2 size={13} /> {t("layout.removeScreen")}
        </button>
      )}
    </section>
  );
}

function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode }) {
  const { t } = useI18n();
  const [dialog, setDialog] = useState<HTMLDialogElement | null>(null);
  const titleID = useId();
  useEffect(() => { if (dialog && !dialog.open) dialog.showModal(); }, [dialog]);
  return (
    <dialog ref={setDialog} className="modal" aria-labelledby={titleID} onCancel={(event) => { event.preventDefault(); onClose(); }}>
      <div className="modal-header">
        <h2 id={titleID}>{title}</h2>
        <button type="button" className="icon-button" aria-label={t("common.close")} onClick={onClose}>
          <X size={15} />
        </button>
      </div>
      {children}
    </dialog>
  );
}

function NameDialog({ layout, cell, onClose, onAdd }: {
  layout: Layout; cell: Cell; onClose: () => void; onAdd: (name: string) => string;
}) {
  const { t } = useI18n();
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const primary = layout.screens[layout.primary];
  function submit(event: FormEvent) {
    event.preventDefault();
    const value = name.trim();
    setError(validateName(layout, value) || onAdd(value));
  }
  return (
    <Modal title={t("modal.addScreenTitle")} onClose={onClose}>
      <form onSubmit={submit}>
        <p className="modal-description">
          {t("modal.addScreenDesc", { col: cell.column - primary.column, row: cell.row - primary.row })}
        </p>
        <label className="field">
          {t("layout.deviceName")}
          <input
            autoFocus
            value={name}
            placeholder={t("modal.addScreenPh")}
            onChange={(event) => { setName(event.target.value); setError(""); }}
          />
        </label>
        {error && <p className="field-error" role="alert">{error}</p>}
        <div className="modal-actions">
          <button className="button secondary" type="button" onClick={onClose}>{t("common.cancel")}</button>
          <button className="button primary" type="submit"><Plus size={14} /> {t("common.add")}</button>
        </div>
      </form>
    </Modal>
  );
}

function PresetDialog({ title, description, placeholder, initialName, onClose, onSave }: {
  title: string;
  description: string;
  placeholder: string;
  initialName: string;
  onClose: () => void;
  onSave: (name: string) => Promise<string>;
}) {
  const { t } = useI18n();
  const [name, setName] = useState(initialName);
  const [error, setError] = useState("");
  async function submit(event: FormEvent) {
    event.preventDefault();
    setError(await onSave(name));
  }
  return (
    <Modal title={title} onClose={onClose}>
      <form onSubmit={(e) => void submit(e)}>
        <p className="modal-description">{description}</p>
        <label className="field">
          {t("common.name")}
          <input
            autoFocus
            value={name}
            placeholder={placeholder}
            onChange={(event) => { setName(event.target.value); setError(""); }}
          />
        </label>
        {error && <p className="field-error" role="alert">{error}</p>}
        <div className="modal-actions">
          <button className="button secondary" type="button" onClick={onClose}>{t("common.cancel")}</button>
          <button className="button primary" type="submit"><Save size={14} /> {t("common.save")}</button>
        </div>
      </form>
    </Modal>
  );
}

createRoot(document.getElementById("root")!).render(
  <I18nProvider>
    <App />
  </I18nProvider>,
);
