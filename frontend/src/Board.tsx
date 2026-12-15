import { useEffect, useRef, useState, type CSSProperties, type PointerEvent } from "react";
import { Laptop, Monitor } from "lucide-react";
import type { Layout, ScreenRect, Status } from "./generated";
import { useI18n } from "./i18n";
import {
  findSharedEdges,
  resolveLayoutRectsForStatus,
  snapRectToCanvas,
  type SnapGuide,
} from "./layout";

type Props = {
  layout: Layout;
  status: Status;
  selected: string;
  locked: boolean;
  onSelect: (name: string) => void;
  onMoveRect: (name: string, rect: ScreenRect) => void;
};

type Viewport = {
  scale: number;
  offsetX: number;
  offsetY: number;
};

type DragState = {
  name: string;
  startClientX: number;
  startClientY: number;
  originRect: ScreenRect;
  snappedRect: ScreenRect;
  guide?: SnapGuide;
  moved: boolean;
  viewport: Viewport;
};

function computeViewport(
  rects: Record<string, ScreenRect>,
  stageW: number,
  stageH: number,
): Viewport {
  const list = Object.values(rects);
  if (list.length === 0 || stageW <= 0 || stageH <= 0) {
    return { scale: 0.04, offsetX: stageW / 2, offsetY: stageH / 2 };
  }
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const r of list) {
    if (r.x < minX) minX = r.x;
    if (r.y < minY) minY = r.y;
    if (r.x + r.w > maxX) maxX = r.x + r.w;
    if (r.y + r.h > maxY) maxY = r.y + r.h;
  }
  const contentW = Math.max(1, maxX - minX);
  const contentH = Math.max(1, maxY - minY);
  const padX = Math.max(24, stageW * 0.1);
  const padY = Math.max(20, stageH * 0.12);
  const availW = Math.max(80, stageW - padX * 2);
  const availH = Math.max(80, stageH - padY * 2);
  const scale = Math.min(availW / contentW, availH / contentH, 0.085);
  const drawW = contentW * scale;
  const drawH = contentH * scale;
  const offsetX = (stageW - drawW) / 2 - minX * scale;
  const offsetY = (stageH - drawH) / 2 - minY * scale;
  return { scale, offsetX, offsetY };
}

export function Board({ layout, status, selected, locked, onSelect, onMoveRect }: Props) {
  const { t } = useI18n();
  const stageRef = useRef<HTMLDivElement | null>(null);
  const [stageSize, setStageSize] = useState({ w: 420, h: 230 });
  const [drag, setDrag] = useState<DragState | null>(null);
  const dragRef = useRef<DragState | null>(null);

  useEffect(() => {
    const el = stageRef.current;
    if (!el) return;
    const update = () => {
      const box = el.getBoundingClientRect();
      if (box.width > 0 && box.height > 0) {
        setStageSize({ w: box.width, h: box.height });
      }
    };
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const baseRects = resolveLayoutRectsForStatus(layout, status);
  const liveRects: Record<string, ScreenRect> = drag
    ? { ...baseRects, [drag.name]: drag.snappedRect }
    : baseRects;

  // Freeze viewport while dragging so screens never jump under the cursor.
  const viewport = drag ? drag.viewport : computeViewport(baseRects, stageSize.w, stageSize.h);
  const sharedEdges = findSharedEdges(liveRects);

  function begin(e: PointerEvent<HTMLButtonElement>, name: string) {
    if (e.button !== 0) return;
    onSelect(name);
    if (locked || name === layout.primary) return;
    const rect = baseRects[name];
    if (!rect) return;
    const next: DragState = {
      name,
      startClientX: e.clientX,
      startClientY: e.clientY,
      originRect: rect,
      snappedRect: rect,
      moved: false,
      viewport,
    };
    dragRef.current = next;
    e.currentTarget.setPointerCapture(e.pointerId);
  }

  function update(e: PointerEvent) {
    const cur = dragRef.current;
    if (!cur) return;
    const dxScreen = e.clientX - cur.startClientX;
    const dyScreen = e.clientY - cur.startClientY;
    if (!cur.moved && Math.hypot(dxScreen, dyScreen) < 4) return;

    const rawX = cur.originRect.x + dxScreen / cur.viewport.scale;
    const rawY = cur.originRect.y + dyScreen / cur.viewport.scale;
    const detentVirtual = Math.max(40, Math.round(11 / cur.viewport.scale));
    const snapped = snapRectToCanvas(
      cur.name,
      rawX,
      rawY,
      { w: cur.originRect.w, h: cur.originRect.h },
      baseRects,
      detentVirtual,
    );
    const next: DragState = {
      ...cur,
      moved: true,
      snappedRect: snapped ? snapped.rect : cur.snappedRect,
      guide: snapped?.guide,
    };
    dragRef.current = next;
    setDrag(next);
  }

  function finish() {
    const cur = dragRef.current;
    dragRef.current = null;
    setDrag(null);
    if (cur && cur.moved) {
      const o = cur.originRect;
      const s = cur.snappedRect;
      if (o.x !== s.x || o.y !== s.y || o.w !== s.w || o.h !== s.h) {
        onMoveRect(cur.name, s);
      }
    }
  }

  const caption = status.focus
    ? (status.keyboardFocus && status.keyboardFocus !== status.focus
      ? t("layout.boardCaptionSplit", { ptr: status.focus, key: status.keyboardFocus })
      : t("layout.boardCaption", { ptr: status.focus }))
    : t("layout.boardDefault");

  const screenNames = Object.keys(liveRects);
  const singleOnly = screenNames.length <= 1;

  return (
    <div className="board">
      <div className="board-meta">
        <span className={`board-caption ${status.focus ? "active" : ""}`}>
          <i />
          {caption}
        </span>
        <span className="board-hint">
          {locked
            ? t("layout.boardHintLocked")
            : singleOnly
              ? t("layout.boardHintSingle")
              : t("layout.boardHintDrag")}
        </span>
      </div>
      <div
        ref={stageRef}
        className="canvas-stage"
        onPointerMove={update}
        onPointerUp={finish}
        onPointerCancel={finish}
      >
        {/* Magnetic alignment guide line during drag */}
        {drag?.guide && (
          <div
            className={`snap-guide ${drag.guide.axis}`}
            style={
              drag.guide.axis === "y"
                ? { top: `${viewport.offsetY + drag.guide.pos * viewport.scale}px` }
                : { left: `${viewport.offsetX + drag.guide.pos * viewport.scale}px` }
            }
          />
        )}

        {/* Active shared crossing segment highlights */}
        {sharedEdges.map((edge) => {
          const left = viewport.offsetX + edge.x * viewport.scale;
          const top = viewport.offsetY + edge.y * viewport.scale;
          const len = Math.max(8, edge.length * viewport.scale);
          const style: CSSProperties = edge.orientation === "vertical"
            ? { left: `${left - 1.5}px`, top: `${top + 3}px`, width: "3px", height: `${Math.max(4, len - 6)}px` }
            : { left: `${left + 3}px`, top: `${top - 1.5}px`, width: `${Math.max(4, len - 6)}px`, height: "3px" };
          return (
            <span
              key={`${edge.a}:${edge.b}`}
              className="shared-edge-bar"
              style={style}
              title={t("layout.crossingSegmentTip")}
            />
          );
        })}

        {/* Proportionally scaled display rectangles */}
        {screenNames.map((name) => {
          const rect = liveRects[name];
          const isHost = name === layout.primary;
          const online = Boolean(status.peers?.[name]);
          const ptrFocus = name === status.focus;
          const keyFocus = name === status.keyboardFocus;
          const inFocus = ptrFocus || keyFocus;
          const dragging = drag?.name === name;

          const left = viewport.offsetX + rect.x * viewport.scale;
          const top = viewport.offsetY + rect.y * viewport.scale;
          const width = Math.max(36, rect.w * viewport.scale);
          const height = Math.max(28, rect.h * viewport.scale);
          const compact = width < 84 || height < 58;
          const tiny = width < 64 || height < 44;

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
            <button
              key={name}
              type="button"
              aria-label={name}
              aria-pressed={selected === name}
              data-focus={inFocus || undefined}
              className={`prop-screen ${isHost ? "host-screen" : ""} ${selected === name ? "selected" : ""} ${online ? "online" : ""} ${!locked && !isHost ? "movable" : ""} ${dragging ? "dragging" : ""} ${compact ? "compact" : ""} ${tiny ? "tiny" : ""}`}
              style={{
                left: `${left}px`,
                top: `${top}px`,
                width: `${width}px`,
                height: `${height}px`,
              }}
              onPointerDown={(event) => begin(event, name)}
              onClick={() => onSelect(name)}
            >
              <div className="screen-top">
                {isHost ? <Monitor size={tiny ? 10 : 12} /> : <Laptop size={tiny ? 10 : 12} />}
                <span className="screen-presence-dot" />
              </div>
              <div className="screen-name" title={name}>{name}</div>
              {!tiny && (
                <div className="screen-res">{rect.w}×{rect.h}</div>
              )}
              {!compact && <span className="screen-meta">{metaText}</span>}
            </button>
          );
        })}
      </div>
    </div>
  );
}
