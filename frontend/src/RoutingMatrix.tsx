import {
  Check, Keyboard, Laptop, Monitor, MousePointer2,
  Pencil, Plus, RefreshCw, Trash2, Volume2, VolumeX,
} from "lucide-react";
import type { Keymap, Preset, RoutingState, Status } from "./generated";
import { Keys } from "./CommandPalette";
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
  onChangeRouting: (next: RoutingState) => void;
  onApplyPreset: (id: string) => void;
  onCreatePreset: () => void;
  onEditPreset: (preset: Preset) => void;
  onOverwritePreset: (id: string) => void;
  onDeletePreset: (id: string) => void;
};

const osLabel = (os: string) => os === "darwin" ? "macOS" : os === "windows" ? "Win" : os === "linux" ? "Linux" : "";

export function formatRouteTarget(value: string, localName: string): string {
  if (!value) return localName;
  if (value === "any") return "任意设备";
  if (value === "off") return "关闭";
  if (value === "edge") return "边缘跨屏";
  if (value === "follow") return "跟随指针";
  return value === localName ? `${value} (本机)` : value;
}

export function RoutingMatrix({
  devices, localName, routing, presets, keymap, status,
  onChangeRouting, onApplyPreset, onCreatePreset, onEditPreset, onOverwritePreset, onDeletePreset,
}: Props) {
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
    return bound ? formatBindingKeys(bound, keymap.leader) : [];
  }

  const audioLevelPct = Math.round(Math.min(1, Math.max(0, status.audio.level)) * 100);
  const pointerTarget = routing.pointer.target || "edge";
  const keyboardSource = routing.keyboard.source || "any";

  return (
    <div className="matrix-view">
      {/* Single-Row Profiles / Configurations Bar */}
      <section className="preset-bar" aria-label="配置方案">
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
                      title="用当前路由覆盖此配置"
                      aria-label={`更新配置 ${preset.name}`}
                      onClick={() => onOverwritePreset(preset.id)}
                    >
                      <RefreshCw size={11} />
                    </button>
                    <button
                      type="button"
                      className="preset-tool"
                      title="重命名配置"
                      aria-label={`编辑配置 ${preset.name}`}
                      onClick={() => onEditPreset(preset)}
                    >
                      <Pencil size={11} />
                    </button>
                    {presets.length > 1 && (
                      <button
                        type="button"
                        className="preset-tool danger-icon"
                        title="删除配置"
                        aria-label={`删除配置 ${preset.name}`}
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
          <Plus size={13} /> 新建配置
        </button>
      </section>

      {/* Clean 3-Channel Routing Panel */}
      <section className="panel matrix-panel" aria-label="外设路由">
        {/* Row 1: Pointer Source + Default Edge Crossing */}
        <div className="channel-row compact-row">
          <div className="channel-head">
            <div className="channel-identity">
              <span className="channel-icon"><MousePointer2 size={14} /></span>
              <div>
                <div className="channel-title-line">
                  <h3>指针来源</h3>
                  <span className="live-focus-pill">焦点 · {status.focus || localName}</span>
                </div>
                <p>选择用哪台设备的鼠标或触摸板，默认沿屏幕边缘自由跨屏</p>
              </div>
            </div>
            <label className="target-override">
              <span>行为</span>
              <select
                className="compact-select"
                aria-label="指针控制目标"
                value={pointerTarget}
                onChange={(e) => update({ pointer: { ...routing.pointer, target: e.target.value } })}
              >
                <option value="edge">边缘跨屏（默认）</option>
                {devices.map((d) => (
                  <option key={d.name} value={d.name}>锁定在 {d.name}{d.local ? " (本机)" : ""}</option>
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
              任意设备
            </button>
            {devices.map((dev) => (
              <button
                key={dev.name}
                type="button"
                className={`route-chip ${routing.pointer.source === dev.name ? "selected" : ""}`}
                onClick={() => update({ pointer: { ...routing.pointer, source: dev.name } })}
              >
                <i className={`dev-dot ${dev.local ? "local" : dev.online ? "online" : ""}`} />
                {dev.local ? <Monitor size={11} /> : <Laptop size={11} />}
                <span>{dev.name}</span>
                {dev.local && <em className="chip-tag">本机</em>}
                {!dev.local && osLabel(dev.os) && <em className="chip-tag">{osLabel(dev.os)}</em>}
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
                  <h3>键盘跨屏</h3>
                  <span className="live-focus-pill">跟随指针 · {status.keyboardFocus || localName}</span>
                </div>
                <p>默认任意电脑的键盘都可跨屏输入，光标在哪个屏幕就向哪台电脑打字</p>
              </div>
            </div>
          </div>
          <div className="chip-row">
            <button
              type="button"
              className={`route-chip ${keyboardSource === "any" ? "selected" : ""}`}
              onClick={() => update({ keyboard: { source: "any", target: "follow" } })}
            >
              任意电脑键盘（推荐）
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
                <span>仅 {dev.name}</span>
                {dev.local && <em className="chip-tag">本机</em>}
                {!dev.local && osLabel(dev.os) && <em className="chip-tag">{osLabel(dev.os)}</em>}
              </button>
            ))}
            <button
              type="button"
              className={`route-chip ${keyboardSource === "off" ? "selected" : ""}`}
              onClick={() => update({ keyboard: { source: "off", target: "follow" } })}
            >
              各自独立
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
                  <h3>声音汇聚输出</h3>
                  {routing.audio.enabled ? (
                    <span className={`live-focus-pill ${status.audio.active ? "streaming" : ""}`}>
                      {status.audio.rendering ? "混音播放中" : status.audio.capturing ? "推流中" : `汇聚到 ${routing.audio.target || localName}`}
                    </span>
                  ) : (
                    <span className="live-focus-pill">各自播放</span>
                  )}
                  {status.audio.rendering && (
                    <span className="audio-meter" aria-label="实时电平">
                      <i style={{ width: `${Math.max(8, audioLevelPct)}%` }} />
                    </span>
                  )}
                </div>
                <p>所有已连接设备的系统声音自动汇聚到所选电脑混音播放</p>
              </div>
            </div>
            <label className="mute-option">
              <button
                type="button"
                className="switch compact-switch"
                role="switch"
                aria-label="推流时静音来源设备"
                aria-checked={routing.audio.muteSource}
                onClick={() => update({ audio: { ...routing.audio, muteSource: !routing.audio.muteSource } })}
              >
                <span />
              </button>
              <span>防回声静音</span>
            </label>
          </div>
          <div className="chip-row">
            <button
              type="button"
              className={`route-chip ${!routing.audio.enabled ? "selected" : ""}`}
              onClick={() => selectAudioOutput("off")}
            >
              各自播放（关闭）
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
                <span>汇聚到 {dev.name}</span>
                {dev.local && <em className="chip-tag">本机扬声器</em>}
              </button>
            ))}
          </div>
        </div>
      </section>

      {/* Compact Active Summary Bar */}
      <div className="route-summary-bar">
        <span>
          <strong>当前生效</strong>
          {" · "}
          {formatRouteTarget(routing.pointer.source, localName)} 指针（{formatRouteTarget(pointerTarget, localName)}）
          {" · "}
          {keyboardSource === "off" ? "键盘各自独立" : `${formatRouteTarget(keyboardSource, localName)} 键盘跟随指针`}
          {" · "}
          {routing.audio.enabled ? `声音 → ${formatRouteTarget(routing.audio.target, localName)}` : "声音各自播放"}
        </span>
        {status.audio.note && <span className="audio-note">{status.audio.note}</span>}
      </div>
    </div>
  );
}
