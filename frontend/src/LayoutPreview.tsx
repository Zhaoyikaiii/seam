import type { CSSProperties } from "react";
import { Check, Laptop, Monitor } from "lucide-react";
import type { DeviceStatus, Layout, ScreenRect } from "./generated";
import { useI18n, type TranslationKey } from "./i18n";
import {
  collectLiveSizes,
  findSharedEdges,
  getScreenRelation,
  resolveLayoutRects,
} from "./layout";

type Props = {
  title: string;
  layout: Layout;
  localName: string;
  local?: DeviceStatus;
  peers: Record<string, DeviceStatus>;
  active: boolean;
};

export function describeRelativeDirection(
  dx: number,
  dy: number,
  t: (key: TranslationKey, params?: Record<string, string | number>) => string,
): string {
  const parts: string[] = [];
  if (dx > 0) parts.push(t("layout.dir.right"));
  else if (dx < 0) parts.push(t("layout.dir.left"));
  if (dy > 0) parts.push(t("layout.dir.down"));
  else if (dy < 0) parts.push(t("layout.dir.up"));
  return parts.length ? parts.join(" / ") : t("layout.dir.same");
}

export function describeRectRelation(
  primary: ScreenRect | undefined,
  rect: ScreenRect | undefined,
  fallbackDx: number,
  fallbackDy: number,
  t: (key: TranslationKey, params?: Record<string, string | number>) => string,
): string {
  if (!primary || !rect) return describeRelativeDirection(fallbackDx, fallbackDy, t);
  const rel = getScreenRelation(primary, rect);
  if (!rel.side) return describeRelativeDirection(fallbackDx, fallbackDy, t);
  const sideLabel = t(
    rel.side === "left"
      ? "layout.dir.left"
      : rel.side === "right"
        ? "layout.dir.right"
        : rel.side === "top"
          ? "layout.dir.up"
          : "layout.dir.down",
  );
  const horiz = rel.side === "left" || rel.side === "right";
  if (rel.align === "start") return `${sideLabel} · ${t(horiz ? "layout.alignTop" : "layout.alignLeft")}`;
  if (rel.align === "end") return `${sideLabel} · ${t(horiz ? "layout.alignBottom" : "layout.alignRight")}`;
  if (rel.align === "center") return `${sideLabel} · ${t("layout.alignCenter")}`;
  const sign = rel.offsetPx >= 0 ? "+" : "";
  return `${sideLabel} · ${sign}${rel.offsetPx}px`;
}

export function MiniLayoutPreview({ title, layout, localName, local, peers, active }: Props) {
  const { t } = useI18n();
  const rects = resolveLayoutRects(layout, collectLiveSizes(layout, local, peers));
  const entries = Object.entries(rects);
  const primaryRect = rects[layout.primary];
  const originCell = layout.screens[layout.primary] ?? { column: 0, row: 0 };

  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const [, r] of entries) {
    if (r.x < minX) minX = r.x;
    if (r.y < minY) minY = r.y;
    if (r.x + r.w > maxX) maxX = r.x + r.w;
    if (r.y + r.h > maxY) maxY = r.y + r.h;
  }
  const contentW = Math.max(1, maxX - minX);
  const contentH = Math.max(1, maxY - minY);
  const boxW = 248;
  const boxH = 148;
  const pad = 14;
  const scale = Math.min((boxW - pad * 2) / contentW, (boxH - pad * 2) / contentH, 0.048);
  const offsetX = (boxW - contentW * scale) / 2 - minX * scale;
  const offsetY = (boxH - contentH * scale) / 2 - minY * scale;

  const sharedEdges = findSharedEdges(rects);
  const remotes = entries.filter(([name]) => name !== layout.primary);

  return (
    <div className="layout-preview-card">
      <div className="preview-header">
        <div>
          <h3>{title}</h3>
          <span className="preview-sub">{t("layout.previewSub", { n: entries.length })}</span>
        </div>
        {active && (
          <span className="mini-badge green">
            <Check size={10} /> {t("common.current")}
          </span>
        )}
      </div>

      <div className="mini-board">
        <div className="mini-stage" style={{ width: `${boxW}px`, height: `${boxH}px` }}>
          {sharedEdges.map((edge) => {
            const left = offsetX + edge.x * scale;
            const top = offsetY + edge.y * scale;
            const len = Math.max(6, edge.length * scale);
            const style: CSSProperties = edge.orientation === "vertical"
              ? { left: `${left - 1}px`, top: `${top + 2}px`, width: "2px", height: `${Math.max(4, len - 4)}px` }
              : { left: `${left + 2}px`, top: `${top - 1}px`, width: `${Math.max(4, len - 4)}px`, height: "2px" };
            return <span key={`${edge.a}:${edge.b}`} className="mini-shared-edge" style={style} />;
          })}

          {entries.map(([name, rect]) => {
            const isLocal = name === localName || name === layout.primary;
            const online = Boolean(peers[name]);
            const left = offsetX + rect.x * scale;
            const top = offsetY + rect.y * scale;
            const width = Math.max(26, rect.w * scale);
            const height = Math.max(20, rect.h * scale);
            const tiny = width < 58 || height < 38;
            return (
              <div
                key={name}
                className={`mini-prop-screen ${isLocal ? "host" : online ? "online" : ""} ${tiny ? "tiny" : ""}`}
                style={{ left: `${left}px`, top: `${top}px`, width: `${width}px`, height: `${height}px` }}
                title={`${name} (${rect.w}×${rect.h})`}
              >
                <div className="mini-screen-icon">
                  {isLocal ? <Monitor size={tiny ? 9 : 11} /> : <Laptop size={tiny ? 9 : 11} />}
                </div>
                <strong title={name}>{name}</strong>
                {!tiny && <span>{rect.w}×{rect.h}</span>}
              </div>
            );
          })}
        </div>
      </div>

      <div className="preview-meta">
        {remotes.map(([name, rect]) => {
          const cell = layout.screens[name] ?? { column: 0, row: 0 };
          return (
            <div key={name} className="preview-meta-row">
              <span className="preview-meta-name">{name}</span>
              <span className="preview-meta-dir">
                {describeRectRelation(
                  primaryRect,
                  rect,
                  cell.column - originCell.column,
                  cell.row - originCell.row,
                  t,
                )}
              </span>
            </div>
          );
        })}
      </div>

      <div className="preview-footer-tip">{t("layout.previewHint")}</div>
    </div>
  );
}
