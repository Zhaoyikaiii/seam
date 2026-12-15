import { useState, type FormEvent } from "react";
import {
  Check, ChevronDown, ChevronRight, Copy, Laptop, Link2, Monitor, Radar,
  RefreshCw, ShieldCheck, Trash2, Unplug, X,
} from "lucide-react";
import type { Config, DiscoveredDevice, Status } from "./generated";
import { useI18n } from "./i18n";
import { Latency, PointerActive } from "./PointerStatus";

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
  os === "darwin" ? "macOS" : os === "windows" ? "Windows" : os === "linux" ? "Linux" : os || "Device";

export function DevicesView({
  status, draft, addresses, fingerprint,
  onRefresh, onConnect, onCancelConnect, onDisconnectPeer, onForgetTrusted,
  onCopyFingerprint, onToggleClipboard,
}: Props) {
  const { t } = useI18n();
  const [showManual, setShowManual] = useState(false);
  const [manualAddr, setManualAddr] = useState(draft.server || "");
  const [manualPin, setManualPin] = useState("");
  const [manualError, setManualError] = useState("");

  const discovered = status.discovered ?? [];
  const connectedPeers = Object.entries(status.peers ?? {});
  const trustedEntries = Object.entries(draft.trustedPeers ?? {});

  const discoveredNames = new Set(discovered.map((d) => d.name));
  const extraConnected = connectedPeers.filter(([name]) => !discoveredNames.has(name));

  function submitManual(event: FormEvent) {
    event.preventDefault();
    const addr = manualAddr.trim();
    if (!addr) {
      setManualError(t("devices.manualErr"));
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
            {dev.connected && <span className="mini-badge green">{t("common.linked")}</span>}
            {dev.connected && status.peers?.[dev.name] && <Latency ms={status.peers[dev.name].rttMs} />}
            {dev.connected && status.activePointer === dev.name && <PointerActive />}
            {!dev.connected && dev.trusted && <span className="mini-badge">{t("common.paired")}</span>}
          </div>
          <span className="device-row-sub">
            {dev.address} · {t("pair.code", { code: dev.code })}
          </span>
        </div>
        <div className="device-row-actions">
          {dev.connected ? (
            <button type="button" className="button stop-action compact" onClick={() => onDisconnectPeer(dev.name)}>
              <Unplug size={12} /> {t("status.disconnect")}
            </button>
          ) : dev.connecting ? (
            <button type="button" className="button secondary compact" onClick={onCancelConnect}>
              <X size={12} /> {t("devices.cancelReq")}
            </button>
          ) : (
            <button
              type="button"
              className={`button compact ${dev.trusted ? "secondary" : "primary"}`}
              onClick={() => onConnect(dev.address, dev.fingerprint, dev.name)}
            >
              <Link2 size={12} /> {dev.trusted ? t("devices.reconnect") : t("devices.connect")}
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
            <h2>{t("devices.title")}</h2>
            <span className="count-badge">{t("devices.count", { n: discovered.length + extraConnected.length })}</span>
          </div>
          <div className="panel-actions">
            <span className="muted-inline">
              {t("devices.localInfo", { name: status.localName, port: status.listenPort || 24800 })}
            </span>
            <button type="button" className="button subtle compact" onClick={onRefresh}>
              <RefreshCw size={12} /> {t("devices.refresh")}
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
                  <span className="mini-badge green">{t("common.linked")}</span>
                  <Latency ms={dev.rttMs} />
                  {status.activePointer === name && <PointerActive />}
                </div>
                <span className="device-row-sub">
                  {dev.width > 0 ? `${dev.width} × ${dev.height}` : t("devices.manualConnected")}
                </span>
              </div>
              <div className="device-row-actions">
                <button type="button" className="button stop-action compact" onClick={() => onDisconnectPeer(name)}>
                  <Unplug size={12} /> {t("status.disconnect")}
                </button>
              </div>
            </div>
          ))}

          {discovered.length === 0 && extraConnected.length === 0 && (
            <div className="empty-discovery">
              <Radar size={22} strokeWidth={1.6} />
              <h3>{t("devices.emptyTitle")}</h3>
              <p>{t("devices.emptyDesc")}</p>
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
              {t("devices.localAddr")}
              {addresses.length > 0
                ? <code>{`${addresses[0]}:${status.listenPort || 24800}`}</code>
                : <span className="muted-inline">{t("devices.noIP")}</span>}
            </span>
          </div>
          <div className="meta-right">
            <label className="mute-option">
              <button
                type="button"
                className="switch compact-switch"
                role="switch"
                aria-label={t("devices.clipboard")}
                aria-checked={draft.clipboard}
                onClick={onToggleClipboard}
              >
                <span />
              </button>
              <span>{t("devices.clipboard")}</span>
            </label>
            <button type="button" className="button ghost compact" onClick={onCopyFingerprint}>
              <Copy size={12} /> {t("devices.copyPin")}
            </button>
          </div>
        </div>

        {trustedEntries.length > 0 && (
          <div className="trusted-bar">
            <span className="trusted-label">{t("devices.trustedLabel")}</span>
            <div className="chip-row">
              {trustedEntries.map(([fp, name]) => (
                <span key={fp} className="trusted-chip">
                  <Check size={11} className="trusted-check" />
                  <span>{name || fp.slice(0, 8)}</span>
                  <button
                    type="button"
                    className="trusted-forget"
                    title={t("devices.forgetTip")}
                    aria-label={t("devices.forgetTip")}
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
          <span>{t("devices.manualToggle")}</span>
        </button>

        {showManual && (
          <form className="manual-form" onSubmit={submitManual}>
            <div className="manual-fields">
              <label className="field">
                {t("devices.manualAddr")}
                <input
                  value={manualAddr}
                  placeholder={t("devices.manualAddrPh")}
                  onChange={(e) => { setManualAddr(e.target.value); setManualError(""); }}
                />
              </label>
              <label className="field">
                {t("devices.manualPin")}
                <input
                  value={manualPin}
                  spellCheck={false}
                  placeholder={t("devices.manualPinPh")}
                  onChange={(e) => setManualPin(e.target.value)}
                />
              </label>
            </div>
            {manualError && <p className="field-error">{manualError}</p>}
            <div className="manual-footer">
              <span className="muted-inline">{t("devices.localPin", { pin: fingerprint.slice(0, 16) })}</span>
              <button type="submit" className="button primary compact">
                <Link2 size={12} /> {t("devices.connect")}
              </button>
            </div>
          </form>
        )}
      </section>
    </div>
  );
}
