import { useRef, useState, type CSSProperties, type PointerEvent } from "react";
import { ArrowLeftRight, ArrowUpDown, Laptop, Monitor, Plus } from "lucide-react";
import type { Cell, Layout, Status } from "./generated";
import { useI18n } from "./i18n";
import { addCell, directions, keyOf, occupying } from "./layout";

type Props = {
  layout: Layout;
  status: Status;
  selected: string;
  locked: boolean;
  onSelect: (name: string) => void;
  onMove: (name: string, cell: Cell) => void;
  onAdd: (cell: Cell) => void;
};

type Drag = {
  name: string;
  startX: number;
  startY: number;
  deltaX: number;
  deltaY: number;
  target?: string;
};

export function Board({ layout, status, selected, locked, onSelect, onMove, onAdd }: Props) {
  const { t } = useI18n();
  const [drag, setDrag] = useState<Drag | null>(null);
  const pointer = useRef<Drag | null>(null);
  const positions = Object.values(layout.screens);
  const primary = layout.screens[layout.primary];
  const minX = Math.min(primary.column - 2, ...positions.map((cell) => cell.column - 1));
  const maxX = Math.max(primary.column + 2, ...positions.map((cell) => cell.column + 1));
  const minY = Math.min(primary.row - 1, ...positions.map((cell) => cell.row - 1));
  const maxY = Math.max(primary.row + 1, ...positions.map((cell) => cell.row + 1));
  const cols = maxX - minX + 1;
  const rows = maxY - minY + 1;
  const cells = Array.from({ length: cols * rows }, (_, i) => ({
    column: minX + (i % cols),
    row: minY + Math.floor(i / cols),
  }));
  const occupied = new Map(Object.entries(layout.screens).map(([name, cell]) => [keyOf(cell), name]));

  function begin(e: PointerEvent<HTMLButtonElement>, name: string) {
    if (e.button !== 0) return;
    onSelect(name);
    if (locked || name === layout.primary) return;
    pointer.current = { name, startX: e.clientX, startY: e.clientY, deltaX: 0, deltaY: 0 };
    e.currentTarget.setPointerCapture(e.pointerId);
  }

  function update(e: PointerEvent) {
    if (!pointer.current) return;
    const deltaX = e.clientX - pointer.current.startX;
    const deltaY = e.clientY - pointer.current.startY;
    if (!drag && Math.hypot(deltaX, deltaY) < 5) return;
    const target = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>("[data-cell]")?.dataset.cell;
    const next = { ...pointer.current, deltaX, deltaY, target };
    pointer.current = next;
    setDrag(next);
  }

  function finish(e: PointerEvent) {
    const moving = pointer.current;
    const target = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>("[data-cell]")?.dataset.cell;
    pointer.current = null;
    setDrag(null);
    if (moving && target && Math.hypot(moving.deltaX, moving.deltaY) >= 5) {
      const cell = cells.find((cell) => keyOf(cell) === target);
      if (cell) onMove(moving.name, cell);
    }
  }

  const caption = status.focus
    ? (status.keyboardFocus && status.keyboardFocus !== status.focus
      ? t("layout.boardCaptionSplit", { ptr: status.focus, key: status.keyboardFocus })
      : t("layout.boardCaption", { ptr: status.focus }))
    : t("layout.boardDefault");

  return (
    <div className="board">
      <div className="board-meta">
        <span className={`board-caption ${status.focus ? "active" : ""}`}>
          <i />
          {caption}
        </span>
        <span className="board-hint">{locked ? t("layout.boardHintLocked") : t("layout.boardHintDrag")}</span>
      </div>
      <div className="board-scroll">
        <div
          className="board-grid"
          style={{ "--cols": cols, "--rows": rows } as CSSProperties}
          onPointerMove={update}
          onPointerUp={finish}
          onPointerCancel={() => { pointer.current = null; setDrag(null); }}
        >
          {cells.map((cell) => {
            const location = keyOf(cell);
            const name = occupied.get(location);
            const isHost = name === layout.primary;
            const online = name && Boolean(status.peers?.[name]);
            const ptrFocus = name === status.focus;
            const keyFocus = name === status.keyboardFocus;
            const inFocus = ptrFocus || keyFocus;
            const isDrop = drag?.target === location;
            const canAdd = !locked && !name && directions.some((direction) => occupied.has(keyOf(addCell(cell, direction))));
            const right = name && occupying(layout, { ...cell, column: cell.column + 1 });
            const down = name && occupying(layout, { ...cell, row: cell.row + 1 });
            const dragging = drag && drag.name === name;
            const metaText = ptrFocus && keyFocus
              ? t("layout.screenBoth")
              : ptrFocus
                ? t("layout.screenPtr")
                : keyFocus
                  ? t("layout.screenKey")
                  : isHost
                    ? t("layout.screenHost")
                    : online
                      ? t("common.connected")
                      : t("common.offline");
            return (
              <div className="board-cell" data-cell={location} key={location}>
                {right && <span className="edge horizontal"><ArrowLeftRight size={12} /></span>}
                {down && <span className="edge vertical"><ArrowUpDown size={12} /></span>}
                {name ? (
                  <button
                    type="button"
                    aria-label={name}
                    aria-pressed={selected === name}
                    data-focus={inFocus || undefined}
                    className={`screen ${isHost ? "host-screen" : ""} ${selected === name ? "selected" : ""} ${online ? "online" : ""} ${isDrop && !dragging ? "drop-target" : ""} ${!locked && !isHost ? "movable" : ""} ${dragging ? "dragging" : ""}`}
                    style={dragging ? { "--dx": `${drag.deltaX}px`, "--dy": `${drag.deltaY}px` } as CSSProperties : undefined}
                    onPointerDown={(event) => begin(event, name)}
                    onClick={() => onSelect(name)}
                  >
                    <div className="screen-top">
                      {isHost ? <Monitor size={13} /> : <Laptop size={13} />}
                      <span className="screen-presence-dot" />
                    </div>
                    <div className="screen-name" title={name}>{name}</div>
                    <span className="screen-meta">{metaText}</span>
                  </button>
                ) : (
                  <button
                    type="button"
                    className={`empty-screen ${isDrop ? "drop-target" : ""}`}
                    hidden={!canAdd && !drag}
                    disabled={!canAdd || Boolean(drag)}
                    aria-label={`${cell.column},${cell.row}`}
                    tabIndex={canAdd ? 0 : -1}
                    onClick={() => onAdd(cell)}
                  >
                    <Plus size={15} />
                  </button>
                )}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
