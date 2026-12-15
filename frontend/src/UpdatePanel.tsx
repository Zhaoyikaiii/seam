import { useState } from "react";
import { Download, ExternalLink, RefreshCw, RotateCcw, Tag } from "lucide-react";
import type { State as UpdateState } from "./generated";
import { useI18n, type TranslationKey } from "./i18n";

type Props = {
  update: UpdateState;
  onCheck: () => void;
  onInstallTag: (tag: string) => void;
  onRestart: () => void;
  onOpenRelease: (tag: string) => void;
};

function formatBytes(n?: number): string {
  if (!n || n <= 0) return "0 B";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

function errorLabel(
  code: string | undefined,
  t: (k: TranslationKey, params?: Record<string, string | number>) => string,
): string {
  switch (code) {
    case "dev_build": return t("update.err.devBuild");
    case "not_writable": return t("update.err.notWritable");
    case "unsupported_platform": return t("update.err.unsupported");
    case "invalid_tag": return t("update.err.invalidTag");
    case "release_not_found": return t("update.err.notFound");
    case "asset_not_found": return t("update.err.assetNotFound");
    case "checksum_missing": return t("update.err.checksumMissing");
    case "checksum_mismatch": return t("update.err.checksumMismatch");
    default: return code || "";
  }
}

export function UpdatePanel({ update, onCheck, onInstallTag, onRestart, onOpenRelease }: Props) {
  const { t } = useI18n();
  const [selectedTag, setSelectedTag] = useState("");
  const [customTag, setCustomTag] = useState("");

  const releases = update.releases ?? [];
  const busy = update.phase === "checking" || update.phase === "downloading" || update.phase === "installing";
  const latest = update.latest;
  const activeTag = customTag.trim() || selectedTag || latest?.tag || "";

  const statusTone = update.phase === "ready" || update.phase === "available"
    ? "green"
    : update.phase === "error"
      ? "danger"
      : "";

  const statusText = (() => {
    switch (update.phase) {
      case "checking": return t("update.status.checking");
      case "available": return t("update.status.available", { tag: latest?.tag || "" });
      case "up_to_date": return t("update.status.upToDate");
      case "downloading": return t("update.status.downloading", { pct: update.progress ?? 0 });
      case "installing": return t("update.status.installing");
      case "ready": return t("update.status.ready", { tag: update.selected?.tag || latest?.tag || "" });
      case "error": return t("update.status.error");
      default: return t("update.status.idle");
    }
  })();

  const disabledReason = !update.canInstall ? errorLabel(update.installDisabled, t) : "";
  const errText = update.phase === "error" ? errorLabel(update.error, t) : "";

  return (
    <section className="panel update-panel" aria-labelledby="update-title">
      <div className="panel-header">
        <div className="panel-title">
          <h2 id="update-title">{t("update.title")}</h2>
          <span className="count-badge">{update.currentTag || "v0.3.2"}</span>
          <span className={`mini-badge ${statusTone}`}>{statusText}</span>
        </div>
        <div className="panel-actions">
          <button
            type="button"
            className="button subtle compact"
            disabled={busy}
            onClick={onCheck}
          >
            <RefreshCw size={12} className={update.phase === "checking" ? "spin" : ""} />
            {t("update.check")}
          </button>
          {update.phase === "ready" ? (
            <button type="button" className="button primary compact" onClick={onRestart}>
              <RotateCcw size={12} /> {t("update.restart")}
            </button>
          ) : latest?.isNewer ? (
            <button
              type="button"
              className="button primary compact"
              disabled={busy || !update.canInstall}
              title={disabledReason || undefined}
              onClick={() => onInstallTag(latest.tag)}
            >
              <Download size={12} /> {t("update.installTag", { tag: latest.tag })}
            </button>
          ) : null}
          <button
            type="button"
            className="icon-button"
            title={t("update.openPage")}
            aria-label={t("update.openPage")}
            onClick={() => onOpenRelease(activeTag)}
          >
            <ExternalLink size={12} />
          </button>
        </div>
      </div>

      <div className="update-body">
        {(update.phase === "downloading" || update.phase === "installing") && (
          <div className="update-progress-wrap">
            <div className="update-progress-bar">
              <div className="update-progress-fill" style={{ width: `${Math.max(4, update.progress ?? 0)}%` }} />
            </div>
            <span className="update-progress-meta">
              {update.phase === "installing"
                ? t("update.status.installing")
                : `${formatBytes(update.downloadedBytes)} / ${formatBytes(update.totalBytes)} (${update.progress ?? 0}%)`}
            </span>
          </div>
        )}

        <div className="update-tag-row">
          <span className="update-tag-label">
            <Tag size={12} /> {t("update.byTag")}
          </span>
          {releases.length > 0 && (
            <select
              className="compact-select"
              aria-label={t("update.selectTag")}
              value={selectedTag || latest?.tag || releases[0].tag}
              disabled={busy}
              onChange={(e) => { setSelectedTag(e.target.value); setCustomTag(""); }}
            >
              {releases.map((rel) => (
                <option key={rel.tag} value={rel.tag}>
                  {rel.tag}{rel.isCurrent ? ` (${t("common.current")})` : rel.isNewer ? ` (${t("update.newer")})` : ""}
                </option>
              ))}
            </select>
          )}
          <input
            className="tag-input"
            value={customTag}
            disabled={busy}
            placeholder={t("update.tagPlaceholder")}
            onChange={(e) => setCustomTag(e.target.value)}
          />
          <button
            type="button"
            className="button secondary compact"
            disabled={busy || !update.canInstall || !activeTag}
            title={disabledReason || undefined}
            onClick={() => onInstallTag(activeTag)}
          >
            <Download size={12} /> {t("update.pullTag")}
          </button>
        </div>

        {latest?.changes && latest.changes.length > 0 && latest.isNewer && (
          <ul className="update-changes">
            {latest.changes.slice(0, 4).map((line, i) => (
              <li key={i}>{line}</li>
            ))}
          </ul>
        )}

        {(errText || disabledReason) && (
          <p className={`update-note ${errText ? "error" : ""}`}>
            {errText || disabledReason}
          </p>
        )}
      </div>
    </section>
  );
}
