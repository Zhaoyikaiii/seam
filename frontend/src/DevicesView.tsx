import { useState, type FormEvent } from "react";
import {
  Check, ChevronDown, ChevronRight, Copy, Laptop, Link2, Monitor, Radar,
  RefreshCw, ShieldCheck, Trash2, Unplug, X,
} from "lucide-react";
import type { Config, DiscoveredDevice, Status } from "./generated";

type Props = {
  status: Status;
  draft: Config;
  addresses: string[];
  fingerprint: string;
  onRefresh: () => void;
  onConnect: (address: string, fingerprint: string, name: string) => void;
  onCancelConnect: () => void;
  onDisconnectPeer: (name: string) => void;
  onForgetTrusted: (fingerprint: string) => void;
  onCopyFingerprint: () => void;
  onToggleClipboard: () => void;
};

const osBadge = (os: string) =>
  os === "darwin" ? "macOS" : os === "windows" ? "Windows" : os === "linux" ? "Linux" : os || "设备";

export function DevicesView({
  status, draft, addresses, fingerprint,
  onRefresh, onConnect, onCancelConnect, onDisconnectPeer, onForgetTrusted,
  onCopyFingerprint, onToggleClipboard,
}: Props) {
  const [showManual, setShowManual] = useState(false);
  const [manualAddr, setManualAddr] = useState(draft.server || "");
  const [manualPin, setManualPin] = useState("");
  const [manualError, setManualError] = useState("");

  const discovered = status.discovered ?? [];
  const connectedPeers = Object.entries(status.peers ?? {});
  const trustedEntries = Object.entries(draft.trustedPeers ?? {});

  // Also show any connected peers that weren't in UDP discovery (e.g. manual cross-subnet connection).
  const discoveredNames = new Set(discovered.map((d) => d.name));
  const extraConnected = connectedPeers.filter(([name]) => !discoveredNames.has(name));

  function submitManual(event: FormEvent) {
    event.preventDefault();
    const addr = manualAddr.trim();
    if (!addr) {
      setManualError("请输入对端 IP 与端口，例如 192.168.1.25:24800");
      return;
    }
    setManualError("");
    onConnect(addr, manualPin.trim(), "");
  }

  function renderDeviceRow(dev: DiscoveredDevice) {
    const Icon = dev.os === "darwin" ? Laptop : Monitor;
    return (
      <div key={dev.fingerprint} className="device-row">
        <span className={`device-icon ${dev.connected ? "online" : ""}`}>
          <Icon size={15} />
        </span>
        <div className="device-row-info">
          <div className="device-row-title">
            <strong>{dev.name}</strong>
            <span className="os-tag">{osBadge(dev.os)}</span>
            {dev.connected && <span className="mini-badge green">已互联</span>}
            {!dev.connected && dev.trusted && <span className="mini-badge">已配对</span>}
          </div>
          <span className="device-row-sub">
            {dev.address} · 验证码 {dev.code}
          </span>
        </div>
        <div className="device-row-actions">
          {dev.connected ? (
            <button type="button" className="button stop-action compact" onClick={() => onDisconnectPeer(dev.name)}>
              <Unplug size={12} /> 断开
            </button>
          ) : dev.connecting ? (
            <button type="button" className="button secondary compact" onClick={onCancelConnect}>
              <X size={12} /> 取消请求
            </button>
          ) : (
            <button
              type="button"
              className={`button compact ${dev.trusted ? "secondary" : "primary"}`}
              onClick={() => onConnect(dev.address, dev.fingerprint, dev.name)}
            >
              <Link2 size={12} /> {dev.trusted ? "一键重连" : "发起连接"}
            </button>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="devices-view">
      {/* Section 1: Zero-Config LAN Auto-Discovery */}
      <section className="panel">
        <div className="panel-header">
          <div className="panel-title">
            <Radar size={14} className="radar-icon" />
            <h2>局域网附近设备</h2>
            <span className="count-badge">{discovered.length + extraConnected.length} 台</span>
          </div>
          <div className="panel-actions">
            <span className="muted-inline">
              本机 {status.localName} · 端口 {status.listenPort || 24800}
            </span>
            <button type="button" className="button subtle compact" onClick={onRefresh}>
              <RefreshCw size={12} /> 刷新
            </button>
          </div>
        </div>

        <div className="devices-list">
          {discovered.map(renderDeviceRow)}
          {extraConnected.map(([name, dev]) => (
            <div key={name} className="device-row">
              <span className="device-icon online"><Laptop size={15} /></span>
              <div className="device-row-info">
                <div className="device-row-title">
                  <strong>{name}</strong>
                  <span className="os-tag">{osBadge(dev.os)}</span>
                  <span className="mini-badge green">已互联</span>
                </div>
                <span className="device-row-sub">
                  {dev.width > 0 ? `${dev.width} × ${dev.height}` : "已通过手动地址互联"}
                </span>
              </div>
              <div className="device-row-actions">
                <button type="button" className="button stop-action compact" onClick={() => onDisconnectPeer(name)}>
                  <Unplug size={12} /> 断开
                </button>
              </div>
            </div>
          ))}

          {discovered.length === 0 && extraConnected.length === 0 && (
            <div className="empty-discovery">
              <Radar size={22} strokeWidth={1.6} />
              <h3>正在自动搜索同一局域网下的设备…</h3>
              <p>在另一台电脑（Mac / Windows）打开 Deskflow Go，它会自动出现在这里，点击「发起连接」对端确认即可互联。</p>
            </div>
          )}
        </div>
      </section>

      {/* Section 2: Quick Options & Trusted Devices */}
      <section className="panel devices-meta-panel">
        <div className="devices-meta-row">
          <div className="meta-left">
            <ShieldCheck size={14} className="muted-icon" />
            <span>
              本机地址：
              {addresses.length > 0
                ? <code>{`${addresses[0]}:${status.listenPort || 24800}`}</code>
                : <span className="muted-inline">未检测到局域网 IP</span>}
            </span>
          </div>
          <div className="meta-right">
            <label className="mute-option">
              <button
                type="button"
                className="switch compact-switch"
                role="switch"
                aria-label="共享纯文本剪贴板"
                aria-checked={draft.clipboard}
                onClick={onToggleClipboard}
              >
                <span />
              </button>
              <span>共享剪贴板</span>
            </label>
            <button type="button" className="button ghost compact" onClick={onCopyFingerprint}>
              <Copy size={12} /> 复制指纹
            </button>
          </div>
        </div>

        {trustedEntries.length > 0 && (
          <div className="trusted-bar">
            <span className="trusted-label">已配对信任</span>
            <div className="chip-row">
              {trustedEntries.map(([fp, name]) => (
                <span key={fp} className="trusted-chip">
                  <Check size={11} className="trusted-check" />
                  <span>{name || fp.slice(0, 8)}</span>
                  <button
                    type="button"
                    className="trusted-forget"
                    title="取消信任（下次连接需重新点击接受）"
                    aria-label={`取消信任 ${name}`}
                    onClick={() => onForgetTrusted(fp)}
                  >
                    <Trash2 size={10} />
                  </button>
                </span>
              ))}
            </div>
          </div>
        )}
      </section>

      {/* Section 3: Collapsible Manual IP Fallback */}
      <section className="panel manual-panel">
        <button
          type="button"
          className="manual-toggle"
          aria-expanded={showManual}
          onClick={() => setShowManual((v) => !v)}
        >
          {showManual ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
          <span>手动输入 IP 地址连接（跨网段或防火墙拦截广播时使用）</span>
        </button>

        {showManual && (
          <form className="manual-form" onSubmit={submitManual}>
            <div className="manual-fields">
              <label className="field">
                对端地址（IP:端口）
                <input
                  value={manualAddr}
                  placeholder="例如 192.168.1.25:24800"
                  onChange={(e) => { setManualAddr(e.target.value); setManualError(""); }}
                />
              </label>
              <label className="field">
                对端指纹（可选，留空则由对端核对验证码接受）
                <input
                  value={manualPin}
                  spellCheck={false}
                  placeholder="可留空"
                  onChange={(e) => setManualPin(e.target.value)}
                />
              </label>
            </div>
            {manualError && <p className="field-error">{manualError}</p>}
            <div className="manual-footer">
              <span className="muted-inline">本机指纹：{fingerprint.slice(0, 16)}…</span>
              <button type="submit" className="button primary compact">
                <Link2 size={12} /> 发起连接
              </button>
            </div>
          </form>
        )}
      </section>
    </div>
  );
}
