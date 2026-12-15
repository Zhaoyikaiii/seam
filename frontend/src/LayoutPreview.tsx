import type { CSSProperties } from "react";
import { ArrowLeftRight, ArrowUpDown, Check, Laptop, Monitor } from "lucide-react";
import type { DeviceStatus, Layout } from "./generated";
import { keyOf, occupying } from "./layout";

type Props = {
  title: string;
  layout: Layout;
  localName: string;
  peers: Record<string, DeviceStatus>;
  active: boolean;
};

export function describeRelativeDirection(dx: number, dy: number): string {
  const parts: string[] = [];
  if (dx > 0) parts.push("右侧");
  else if (dx < 0) parts.push("左侧");
  if (dy > 0) parts.push("下方");
  else if (dy < 0) parts.push("上方");
  return parts.length ? parts.join("") : "同位";
}

export function MiniLayoutPreview({ title, layout, localName, peers, active }: Props) {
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
          <span className="preview-sub">{entries.length} 台屏幕 · 边缘跨屏拓扑</span>
        </div>
        {active && (
          <span className="mini-badge green">
            <Check size={10} /> 当前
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
                    <span>{isLocal ? "本机" : online ? "在线" : "远程"}</span>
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
                位于本机{describeRelativeDirection(dx, dy)} ({dx >= 0 ? `+${dx}` : dx}, {dy >= 0 ? `+${dy}` : dy})
              </span>
            </div>
          );
        })}
      </div>

      <div className="preview-foot">
        {active ? "当前正在使用此相对位置" : "按 Enter 立即切换并同步到对端"}
      </div>
    </div>
  );
}
