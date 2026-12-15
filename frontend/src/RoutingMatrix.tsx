import {
  Check, Hand, Keyboard, Laptop, Monitor, MousePointer2,
  Pencil, Plus, RefreshCw, Trash2, Volume2, VolumeX,
} from "lucide-react";
import type { GestureConfig, Keymap, Preset, RoutingState, Status } from "./generated";
import { Keys } from "./CommandPalette";
import { Latency, PointerActive } from "./PointerStatus";
import { useI18n, type TranslationKey } from "./i18n";
import { formatBindingKeys } from "./KeymapEditor";

type DeviceItem = {
  name: string;
  local: boolean;
  online: boolean;
  os: string;
};

type Props = {
  devices: DeviceItem[];
  localName: string;
  routing: RoutingState;
  presets: Preset[];
  keymap: Keymap;
  status: Status;
  mac: boolean;
  onChangeRouting: (next: RoutingState) => void;
  onApplyPreset: (id: string) => void;
  onCreatePreset: () => void;
  onEditPreset: (preset: Preset) => void;
  onOverwritePreset: (id: string) => void;
  onDeletePreset: (id: string) => void;
};

const osLabel = (os: string) => os === "darwin" ? "macOS" : os === "windows" ? "Win" : os === "linux" ? "Linux" : "";

export function formatRouteTarget(
  value: string,
  localName: string,
  t: (key: TranslationKey, params?: Record<string, string | number>) => string,
): string {
  if (!value) return localName;
  if (value === "any") return t("route.any");
  if (value === "off") return t("route.off");
  if (value === "edge") return t("route.edge");
  if (value === "follow") return t("route.follow");
  return value === localName ? t("route.localTag", { name: value }) : value;
}

export function RoutingMatrix({
  devices, localName, routing, presets, keymap, status, mac,
  onChangeRouting, onApplyPreset, onCreatePreset, onEditPreset, onOverwritePreset, onDeletePreset,
}: Props) {
  const { t } = useI18n();

  function update(patch: Partial<RoutingState>) {
    onChangeRouting({
      ...routing,
      ...patch,
      presetId: "",
      revision: routing.revision + 1,
    });
  }

  function selectAudioOutput(target: string) {
    if (target === "off") {
      update({ audio: { ...routing.audio, enabled: false } });
      return;
    }
    const sources = devices.filter((d) => d.name !== target).map((d) => d.name);
    update({ audio: { ...routing.audio, enabled: true, target, sources } });
  }

  function presetKeys(presetId: string): string[] {
    const bound = keymap.bindings.find((b) => b.action === "apply_preset" && b.target === presetId);
    return bound ? formatBindingKeys(bound, keymap.leader, mac) : [];
  }

  const audioLevelPct = Math.round(Math.min(1, Math.max(0, status.audio.level)) * 100);
  const pointerTarget = routing.pointer.target || "edge";
  const keyboardSource = routing.keyboard.source || "any";
  const gestures: GestureConfig = routing.gestures ?? {
    enabled: true,
    handleLocal: false,
    swipeUp3: "mission_control",
    swipeDown3: "show_desktop",
    swipeLeft3: "space_next",
    swipeRight3: "space_prev",
  };

  const gestureOptions: Array<{ value: string; labelKey: TranslationKey }> = [
    { value: "mission_control", labelKey: "matrix.gestureAct.mission_control" },
    { value: "switch_app", labelKey: "matrix.gestureAct.switch_app" },
    { value: "show_desktop", labelKey: "matrix.gestureAct.show_desktop" },
    { value: "app_expose", labelKey: "matrix.gestureAct.app_expose" },
    { value: "space_next", labelKey: "matrix.gestureAct.space_next" },
    { value: "space_prev", labelKey: "matrix.gestureAct.space_prev" },
    { value: "none", labelKey: "matrix.gestureAct.none" },
  ];

  function updateGestures(patch: Partial<GestureConfig>) {
    update({ gestures: { ...gestures, ...patch } });
  }

  return (
    <div className="matrix-view">
      {/* Single-Row Profiles / Configurations Bar */}
      <section className="preset-bar" aria-label={t("palette.section.presets")}>
        <div className="preset-list">
          {presets.map((preset) => {
            const active = routing.presetId === preset.id;
            const keys = presetKeys(preset.id);
            return (
              <div key={preset.id} className={`preset-chip ${active ? "active" : ""}`}>
                <button type="button" className="preset-trigger" onClick={() => onApplyPreset(preset.id)}>
                  {active && <Check size={12} className="preset-check" />}
                  <span className="preset-name">{preset.name}</span>
                  {keys.length > 0 && <Keys items={keys} />}
                </button>
                {active && (
                  <>
                    <button
                      type="button"
                      className="preset-tool"
                      title={t("matrix.overwritePreset")}
                      aria-label={t("matrix.overwritePreset")}
                      onClick={() => onOverwritePreset(preset.id)}
                    >
                      <RefreshCw size={11} />
                    </button>
                    <button
                      type="button"
                      className="preset-tool"
                      title={t("matrix.renamePreset")}
                      aria-label={t("matrix.renamePreset")}
                      onClick={() => onEditPreset(preset)}
                    >
                      <Pencil size={11} />
                    </button>
                    {presets.length > 1 && (
                      <button
                        type="button"
                        className="preset-tool danger-icon"
                        title={t("matrix.deletePreset")}
                        aria-label={t("matrix.deletePreset")}
                        onClick={() => onDeletePreset(preset.id)}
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
        <button type="button" className="button subtle compact" onClick={onCreatePreset}>
          <Plus size={13} /> {t("matrix.newPreset")}
        </button>
      </section>

      {/* Clean 3-Channel Routing Panel */}
      <section className="panel matrix-panel" aria-label={t("tab.routing")}>
        {/* Row 1: Pointer Source + Default Edge Crossing */}
        <div className="channel-row compact-row">
          <div className="channel-head">
            <div className="channel-identity">
              <span className="channel-icon"><MousePointer2 size={14} /></span>
              <div>
                <div className="channel-title-line">
                  <h3>{t("matrix.ptrTitle")}</h3>
                  <span className="live-focus-pill">{t("matrix.ptrFocus", { name: status.focus || localName })}</span>
                </div>
                <p>{t("matrix.ptrDesc")}</p>
              </div>
            </div>
            <label className="target-override">
              <span>{t("matrix.ptrBehavior")}</span>
              <select
                className="compact-select"
                aria-label={t("matrix.ptrBehavior")}
                value={pointerTarget}
                onChange={(e) => update({ pointer: { ...routing.pointer, target: e.target.value } })}
              >
                <option value="edge">{t("matrix.ptrEdgeDefault")}</option>
                {devices.map((d) => (
                  <option key={d.name} value={d.name}>
                    {t("matrix.ptrLockOn", { name: d.local ? t("route.localTag", { name: d.name }) : d.name })}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <div className="chip-row">
            <button
              type="button"
              className={`route-chip ${routing.pointer.source === "any" ? "selected" : ""}`}
              onClick={() => update({ pointer: { ...routing.pointer, source: "any" } })}
            >
              {t("route.any")}
            </button>
            {devices.map((dev) => (
              <button
                key={dev.name}
                type="button"
                className={`route-chip ${routing.pointer.source === dev.name ? "selected" : ""} ${status.activePointer === dev.name ? "controlling" : ""}`}
                aria-pressed={routing.pointer.source === dev.name}
                onClick={() => update({ pointer: { ...routing.pointer, source: dev.name } })}
              >
                <i className={`dev-dot ${dev.local ? "local" : dev.online ? "online" : ""}`} />
                {dev.local ? <Monitor size={11} /> : <Laptop size={11} />}
                <span>{dev.name}</span>
                {dev.local && <em className="chip-tag">{t("common.local")}</em>}
                {!dev.local && osLabel(dev.os) && <em className="chip-tag">{osLabel(dev.os)}</em>}
                {status.peers?.[dev.name] && <Latency ms={status.peers[dev.name].rttMs} />}
                {status.activePointer === dev.name && <PointerActive />}
              </button>
            ))}
          </div>
        </div>

        {/* Row 2: Keyboard Always Follows Pointer */}
        <div className="channel-row compact-row">
          <div className="channel-head">
            <div className="channel-identity">
              <span className="channel-icon"><Keyboard size={14} /></span>
              <div>
                <div className="channel-title-line">
                  <h3>{t("matrix.keyTitle")}</h3>
                  <span className="live-focus-pill">{t("matrix.keyFocus", { name: status.keyboardFocus || localName })}</span>
                </div>
                <p>{t("matrix.keyDesc")}</p>
              </div>
            </div>
          </div>
          <div className="chip-row">
            <button
              type="button"
              className={`route-chip ${keyboardSource === "any" ? "selected" : ""}`}
              onClick={() => update({ keyboard: { source: "any", target: "follow" } })}
            >
              {t("matrix.keyAny")}
            </button>
            {devices.map((dev) => (
              <button
                key={dev.name}
                type="button"
                className={`route-chip ${keyboardSource === dev.name ? "selected" : ""}`}
                onClick={() => update({ keyboard: { source: dev.name, target: "follow" } })}
              >
                <i className={`dev-dot ${dev.local ? "local" : dev.online ? "online" : ""}`} />
                {dev.local ? <Monitor size={11} /> : <Laptop size={11} />}
                <span>{t("matrix.keyOnly", { name: dev.name })}</span>
                {dev.local && <em className="chip-tag">{t("common.local")}</em>}
                {!dev.local && osLabel(dev.os) && <em className="chip-tag">{osLabel(dev.os)}</em>}
              </button>
            ))}
            <button
              type="button"
              className={`route-chip ${keyboardSource === "off" ? "selected" : ""}`}
              onClick={() => update({ keyboard: { source: "off", target: "follow" } })}
            >
              {t("matrix.keyIndependent")}
            </button>
          </div>
        </div>

        {/* Row 3: Audio Converge Target */}
        <div className="channel-row compact-row">
          <div className="channel-head">
            <div className="channel-identity">
              <span className={`channel-icon ${routing.audio.enabled ? "audio-on" : ""}`}>
                {routing.audio.enabled ? <Volume2 size={14} /> : <VolumeX size={14} />}
              </span>
              <div>
                <div className="channel-title-line">
                  <h3>{t("matrix.audTitle")}</h3>
                  {routing.audio.enabled ? (
                    <span className={`live-focus-pill ${status.audio.active ? "streaming" : ""}`}>
                      {status.audio.rendering
                        ? t("matrix.audRendering")
                        : status.audio.capturing
                          ? t("matrix.audCapturing")
                          : t("matrix.audTo", { name: routing.audio.target || localName })}
                    </span>
                  ) : (
                    <span className="live-focus-pill">{t("matrix.audSeparate")}</span>
                  )}
                  {status.audio.rendering && (
                    <span className="audio-meter" aria-label="Audio level">
                      <i style={{ width: `${Math.max(8, audioLevelPct)}%` }} />
                    </span>
                  )}
                </div>
                <p>{t("matrix.audDesc")}</p>
              </div>
            </div>
            <label className="mute-option">
              <button
                type="button"
                className="switch compact-switch"
                role="switch"
                aria-label={t("matrix.audMuteEcho")}
                aria-checked={routing.audio.muteSource}
                onClick={() => update({ audio: { ...routing.audio, muteSource: !routing.audio.muteSource } })}
              >
                <span />
              </button>
              <span>{t("matrix.audMuteEcho")}</span>
            </label>
          </div>
          <div className="chip-row">
            <button
              type="button"
              className={`route-chip ${!routing.audio.enabled ? "selected" : ""}`}
              onClick={() => selectAudioOutput("off")}
            >
              {t("matrix.audSeparateBtn")}
            </button>
            {devices.map((dev) => (
              <button
                key={dev.name}
                type="button"
                className={`route-chip ${routing.audio.enabled && routing.audio.target === dev.name ? "selected" : ""}`}
                onClick={() => selectAudioOutput(dev.name)}
              >
                <i className={`dev-dot ${dev.local ? "local" : dev.online ? "online" : ""}`} />
                {dev.local ? <Monitor size={11} /> : <Laptop size={11} />}
                <span>{t("matrix.audConvergeBtn", { name: dev.name })}</span>
                {dev.local && <em className="chip-tag">{t("matrix.localSpeaker")}</em>}
              </button>
            ))}
          </div>
        </div>

        {/* Row 4: Cross-OS Multi-Finger Touchpad Gestures */}
        <div className="channel-row compact-row">
          <div className="channel-head">
            <div className="channel-identity">
              <span className={`channel-icon ${gestures.enabled ? "audio-on" : ""}`}>
                <Hand size={14} />
              </span>
              <div>
                <div className="channel-title-line">
                  <h3>{t("matrix.gestureTitle")}</h3>
                  <span className={`live-focus-pill ${gestures.enabled ? "streaming" : ""}`}>
                    {gestures.enabled
                      ? t("matrix.gestureTarget", { name: status.focus || localName })
                      : t("matrix.gestureOff")}
                  </span>
                </div>
                <p>{t("matrix.gestureDesc")}</p>
              </div>
            </div>
            <div className="audio-head-controls">
              {gestures.enabled && (
                <label className="mute-inline" title={t("matrix.gestureLocalTip")}>
                  <input
                    type="checkbox"
                    checked={gestures.handleLocal}
                    onChange={(e) => updateGestures({ handleLocal: e.target.checked })}
                  />
                  <span>{t("matrix.gestureLocal")}</span>
                </label>
              )}
              <button
                className="switch"
                type="button"
                role="switch"
                aria-label={t("matrix.gestureTitle")}
                aria-checked={gestures.enabled}
                onClick={() => updateGestures({ enabled: !gestures.enabled })}
              >
                <span />
              </button>
            </div>
          </div>

          {gestures.enabled && (
            <>
              <div className="gesture-grid">
                {(
                  [
                    ["swipeUp3", "matrix.gestureUp"],
                    ["swipeDown3", "matrix.gestureDown"],
                    ["swipeLeft3", "matrix.gestureLeft"],
                    ["swipeRight3", "matrix.gestureRight"],
                  ] as const
                ).map(([field, labelKey]) => (
                  <label key={field} className="gesture-slot">
                    <span>{t(labelKey)}</span>
                    <select
                      className="compact-select"
                      aria-label={t(labelKey)}
                      value={gestures[field] || "none"}
                      onChange={(e) => updateGestures({ [field]: e.target.value })}
                    >
                      {gestureOptions.map((opt) => (
                        <option key={opt.value} value={opt.value}>
                          {t(opt.labelKey)}
                        </option>
                      ))}
                    </select>
                  </label>
                ))}
              </div>
              <p className="gesture-tip">{t("matrix.gestureHint")}</p>
            </>
          )}
        </div>
      </section>

      {/* Compact Active Summary Bar */}
      <div className="route-summary-bar">
        <span>
          <strong>{t("matrix.activeSummary")}</strong>
          {" · "}
          {t("matrix.summaryPtr", {
            src: formatRouteTarget(status.activePointer || routing.pointer.source, localName, t),
            mode: formatRouteTarget(pointerTarget, localName, t),
          })}
          {" · "}
          {keyboardSource === "off"
            ? t("matrix.summaryKeyOff")
            : t("matrix.summaryKeyFollow", { src: formatRouteTarget(keyboardSource, localName, t) })}
          {" · "}
          {routing.audio.enabled
            ? t("footer.audioTo", { target: formatRouteTarget(routing.audio.target, localName, t) })
            : t("matrix.summaryAudOff")}
        </span>
        {status.audio.note && <span className="audio-note">{status.audio.note}</span>}
      </div>
    </div>
  );
}
