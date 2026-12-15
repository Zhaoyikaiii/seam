import type { CSSProperties } from "react";
import { ArrowLeftRight, ArrowUpDown, Check, Laptop, Monitor } from "lucide-react";
import type { DeviceStatus, Layout } from "./generated";
import { useI18n, type TranslationKey } from "./i18n";
import { keyOf, occupying } from "./layout";

type Props = {
  title: string;
  layout: Layout;
  localName: string;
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

export function MiniLayoutPreview({ title, layout, localName, peers, active }: Props) {
  const { t } = useI18n();
  const entries = Object.entries(layout.screens);
  const origin = layout.screens[layout.primary] ?? { column: 0, row: 0 };
  const colsArr = entries.map(([, c]) => c.column);
  const rowsArr = entries.map(([, c]) => c.row);
  const minX = Math.min(...colsArr);
  const maxX = Math.max(...colsArr);
  const minY = Math.min(...rowsArr);
  const maxY = Math.max(...rowsArr);
  const cols = maxX - minX + 1;
  const rows = maxY - minY + 1;

  const occupied = new Map(entries.map(([name, cell]) => [keyOf(cell), name]));
  const gridCells = Array.from({ length: cols * rows }, (_, i) => ({
    column: minX + (i % cols),
    row: minY + Math.floor(i / cols),
  }));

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
        <div
          className="mini-grid"
          style={{ "--mcols": cols, "--mrows": rows } as CSSProperties}
        >
          {gridCells.map((cell) => {
            const loc = keyOf(cell);
            const name = occupied.get(loc);
            const isLocal = name === localName || name === layout.primary;
            const online = Boolean(name && peers[name]);
            const right = name && occupying(layout, { ...cell, column: cell.column + 1 });
            const down = name && occupying(layout, { ...cell, row: cell.row + 1 });
            return (
              <div key={loc} className="mini-cell">
                {right && <span className="mini-edge horizontal"><ArrowLeftRight size={10} /></span>}
                {down && <span className="mini-edge vertical"><ArrowUpDown size={10} /></span>}
                {name ? (
                  <div className={`mini-screen ${isLocal ? "host" : online ? "online" : ""}`}>
                    <div className="mini-screen-icon">
                      {isLocal ? <Monitor size={12} /> : <Laptop size={12} />}
                    </div>
                    <strong title={name}>{name}</strong>
                    <span>{isLocal ? t("common.local") : online ? t("common.online") : t("common.remote")}</span>
                  </div>
                ) : (
                  <div className="mini-empty" />
                )}
              </div>
            );
          })}
        </div>
      </div>

      <div className="preview-meta">
        {remotes.map(([name, cell]) => {
          const dx = cell.column - origin.column;
          const dy = cell.row - origin.row;
          return (
            <div key={name} className="preview-meta-row">
              <span className="preview-meta-key">{name}</span>
              <span className="preview-meta-val">
                {t("layout.previewPos", {
                  dir: describeRelativeDirection(dx, dy, t),
                  dx: dx >= 0 ? `+${dx}` : dx,
                  dy: dy >= 0 ? `+${dy}` : dy,
                })}
              </span>
            </div>
          );
        })}
      </div>

      <div className="preview-foot">
        {active ? t("layout.previewActive") : t("layout.previewHint")}
      </div>
    </div>
  );
}
