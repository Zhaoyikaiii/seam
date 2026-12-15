import type { Cell, DeviceStatus, Layout, ScreenRect, Status } from "./generated";

export const DEFAULT_SCREEN_W = 1920;
export const DEFAULT_SCREEN_H = 1080;

export const directions = [
  { column: 1, row: 0, label: "右移" },
  { column: -1, row: 0, label: "左移" },
  { column: 0, row: -1, label: "上移" },
  { column: 0, row: 1, label: "下移" },
] as const;

export type EdgeSide = "left" | "right" | "top" | "bottom";
export type EdgeAlign = "start" | "center" | "end";

export type SharedEdge = {
  a: string;
  b: string;
  orientation: "vertical" | "horizontal";
  x: number;
  y: number;
  length: number;
};

export type SnapGuide = {
  axis: "x" | "y";
  pos: number;
  kind: EdgeAlign;
};

export type SnapResult = {
  rect: ScreenRect;
  anchor: string;
  side: EdgeSide;
  guide?: SnapGuide;
};

export const keyOf = ({ column, row }: Cell) => `${column}:${row}`;
export const addCell = (cell: Cell, move: Cell): Cell => ({
  column: cell.column + move.column,
  row: cell.row + move.row,
});
export const occupying = (layout: Layout, cell: Cell) =>
  Object.keys(layout.screens).find((name) => keyOf(layout.screens[name]) === keyOf(cell));

export function rectsOverlap(a: ScreenRect, b: ScreenRect): boolean {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
}

/** Returns which side of `a` touches `b` with positive shared length, or null. */
export function touchingSide(a: ScreenRect, b: ScreenRect): EdgeSide | null {
  const overlapY = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
  if (overlapY > 0) {
    if (b.x + b.w === a.x) return "left";
    if (a.x + a.w === b.x) return "right";
  }
  const overlapX = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x);
  if (overlapX > 0) {
    if (b.y + b.h === a.y) return "top";
    if (a.y + a.h === b.y) return "bottom";
  }
  return null;
}

export function findSharedEdges(rects: Record<string, ScreenRect>): SharedEdge[] {
  const names = Object.keys(rects);
  const edges: SharedEdge[] = [];
  for (let i = 0; i < names.length; i++) {
    for (let j = i + 1; j < names.length; j++) {
      const aName = names[i];
      const bName = names[j];
      const a = rects[aName];
      const b = rects[bName];
      if (!a || !b) continue;
      const side = touchingSide(a, b);
      if (side === "right" || side === "left") {
        const y0 = Math.max(a.y, b.y);
        const y1 = Math.min(a.y + a.h, b.y + b.h);
        edges.push({
          a: aName,
          b: bName,
          orientation: "vertical",
          x: side === "right" ? a.x + a.w : a.x,
          y: y0,
          length: y1 - y0,
        });
      } else if (side === "bottom" || side === "top") {
        const x0 = Math.max(a.x, b.x);
        const x1 = Math.min(a.x + a.w, b.x + b.w);
        edges.push({
          a: aName,
          b: bName,
          orientation: "horizontal",
          x: x0,
          y: side === "bottom" ? a.y + a.h : a.y,
          length: x1 - x0,
        });
      }
    }
  }
  return edges;
}

export function collectLiveSizes(
  layout: Layout,
  local?: DeviceStatus,
  peers?: Record<string, DeviceStatus>,
): Record<string, [number, number]> {
  const sizes: Record<string, [number, number]> = {};
  if (local && local.width > 0 && local.height > 0) {
    sizes[layout.primary] = [local.width, local.height];
  }
  if (peers) {
    for (const [name, dev] of Object.entries(peers)) {
      if (dev && dev.width > 0 && dev.height > 0) {
        sizes[name] = [dev.width, dev.height];
      }
    }
  }
  return sizes;
}

function sizeFor(
  name: string,
  liveSizes?: Record<string, [number, number]>,
  fallback?: ScreenRect,
): [number, number] {
  const live = liveSizes?.[name];
  if (live && live[0] > 0 && live[1] > 0) return live;
  if (fallback && fallback.w > 0 && fallback.h > 0) return [fallback.w, fallback.h];
  return [DEFAULT_SCREEN_W, DEFAULT_SCREEN_H];
}

function preserveAlign(
  oldPStart: number,
  oldPSize: number,
  oldCStart: number,
  oldCSize: number,
  newPStart: number,
  newPSize: number,
  newCSize: number,
): number {
  if (oldPSize === newPSize && oldCSize === newCSize) {
    return newPStart + (oldCStart - oldPStart);
  }
  if (oldCStart === oldPStart) return newPStart;
  if (oldCStart + oldCSize === oldPStart + oldPSize) return newPStart + newPSize - newCSize;
  const oldPCenter = oldPStart + oldPSize / 2;
  const oldCCenter = oldCStart + oldCSize / 2;
  if (Math.abs(oldCCenter - oldPCenter) <= 2) {
    return Math.round(newPStart + (newPSize - newCSize) / 2);
  }
  const ratio = (oldCCenter - oldPStart) / Math.max(1, oldPSize);
  let pos = Math.round(newPStart + ratio * newPSize - newCSize / 2);
  const minOverlap = Math.min(Math.min(newPSize, newCSize), 100);
  const lo = newPStart - newCSize + minOverlap;
  const hi = newPStart + newPSize - minOverlap;
  if (pos < lo) pos = lo;
  if (pos > hi) pos = hi;
  return pos;
}

export function hasCompleteRects(layout: Layout): boolean {
  const names = Object.keys(layout.screens);
  if (names.length < 2 || !layout.rects) return false;
  if (Object.keys(layout.rects).length !== names.length) return false;
  return names.every((n) => {
    const r = layout.rects?.[n];
    return Boolean(r && r.w > 0 && r.h > 0);
  });
}

export function resolveLayoutRects(
  layout: Layout,
  liveSizes?: Record<string, [number, number]>,
): Record<string, ScreenRect> {
  const names = Object.keys(layout.screens);
  if (names.length === 0) return {};

  if (hasCompleteRects(layout) && layout.rects) {
    const existing = layout.rects;
    const out: Record<string, ScreenRect> = {};
    const [pw, ph] = sizeFor(layout.primary, liveSizes, existing[layout.primary]);
    out[layout.primary] = { x: 0, y: 0, w: pw, h: ph };
    const queue = [layout.primary];
    while (queue.length > 0) {
      const cur = queue.shift()!;
      const oldP = existing[cur];
      const newP = out[cur];
      for (const name of names) {
        if (out[name]) continue;
        const oldC = existing[name];
        const side = touchingSide(oldP, oldC);
        if (!side) continue;
        const [cw, ch] = sizeFor(name, liveSizes, oldC);
        if (side === "left") {
          const y = preserveAlign(oldP.y, oldP.h, oldC.y, oldC.h, newP.y, newP.h, ch);
          out[name] = { x: newP.x - cw, y, w: cw, h: ch };
        } else if (side === "right") {
          const y = preserveAlign(oldP.y, oldP.h, oldC.y, oldC.h, newP.y, newP.h, ch);
          out[name] = { x: newP.x + newP.w, y, w: cw, h: ch };
        } else if (side === "top") {
          const x = preserveAlign(oldP.x, oldP.w, oldC.x, oldC.w, newP.x, newP.w, cw);
          out[name] = { x, y: newP.y - ch, w: cw, h: ch };
        } else {
          const x = preserveAlign(oldP.x, oldP.w, oldC.x, oldC.w, newP.x, newP.w, cw);
          out[name] = { x, y: newP.y + newP.h, w: cw, h: ch };
        }
        queue.push(name);
      }
    }
    for (const name of names) {
      if (!out[name]) {
        const old = existing[name];
        const [cw, ch] = sizeFor(name, liveSizes, old);
        out[name] = { x: old.x, y: old.y, w: cw, h: ch };
      }
    }
    return out;
  }

  // Derive centered adjacent rects from coarse grid cells.
  const out: Record<string, ScreenRect> = {};
  const byCell = new Map<string, string>(names.map((n) => [keyOf(layout.screens[n]), n]));
  const [pw, ph] = sizeFor(layout.primary, liveSizes, layout.rects?.[layout.primary]);
  out[layout.primary] = { x: 0, y: 0, w: pw, h: ph };
  const queue = [layout.primary];
  while (queue.length > 0) {
    const cur = queue.shift()!;
    const cell = layout.screens[cur];
    const cr = out[cur];
    for (const step of directions) {
      const neighbor = byCell.get(keyOf(addCell(cell, step)));
      if (!neighbor || out[neighbor]) continue;
      const [nw, nh] = sizeFor(neighbor, liveSizes, layout.rects?.[neighbor]);
      if (step.column > 0) {
        out[neighbor] = { x: cr.x + cr.w, y: Math.round(cr.y + (cr.h - nh) / 2), w: nw, h: nh };
      } else if (step.column < 0) {
        out[neighbor] = { x: cr.x - nw, y: Math.round(cr.y + (cr.h - nh) / 2), w: nw, h: nh };
      } else if (step.row < 0) {
        out[neighbor] = { x: Math.round(cr.x + (cr.w - nw) / 2), y: cr.y - nh, w: nw, h: nh };
      } else {
        out[neighbor] = { x: Math.round(cr.x + (cr.w - nw) / 2), y: cr.y + cr.h, w: nw, h: nh };
      }
      queue.push(neighbor);
    }
  }
  return out;
}

export function resolveLayoutRectsForStatus(layout: Layout, status?: Status): Record<string, ScreenRect> {
  return resolveLayoutRects(layout, status ? collectLiveSizes(layout, status.local, status.peers) : undefined);
}

/**
 * Snaps a dragged screen cleanly flush against the nearest edge of any other anchored
 * screen, allowing continuous sliding along the shared edge with magnetic start/center/end detents.
 */
export function snapRectToCanvas(
  movingName: string,
  rawX: number,
  rawY: number,
  movingSize: { w: number; h: number },
  allRects: Record<string, ScreenRect>,
  detentThreshold: number,
): SnapResult | null {
  const { w, h } = movingSize;
  const others = Object.entries(allRects).filter(([name]) => name !== movingName);
  let best: (SnapResult & { dist: number }) | null = null;

  for (const [anchorName, a] of others) {
    const minOverlapY = Math.min(Math.min(a.h, h), Math.max(120, Math.round(Math.min(a.h, h) * 0.15)));
    const minOverlapX = Math.min(Math.min(a.w, w), Math.max(120, Math.round(Math.min(a.w, w) * 0.15)));

    const clampY = (y: number) => Math.max(a.y - h + minOverlapY, Math.min(a.y + a.h - minOverlapY, Math.round(y)));
    const clampX = (x: number) => Math.max(a.x - w + minOverlapX, Math.min(a.x + a.w - minOverlapX, Math.round(x)));

    const applyYDetent = (y: number): { y: number; guide?: SnapGuide } => {
      const top = a.y;
      const center = Math.round(a.y + (a.h - h) / 2);
      const bottom = a.y + a.h - h;
      const targets: Array<{ pos: number; guidePos: number; kind: EdgeAlign }> = [
        { pos: top, guidePos: a.y, kind: "start" },
        { pos: center, guidePos: Math.round(a.y + a.h / 2), kind: "center" },
        { pos: bottom, guidePos: a.y + a.h, kind: "end" },
      ];
      let picked: (typeof targets)[number] | null = null;
      let minD = detentThreshold;
      for (const t of targets) {
        const d = Math.abs(y - t.pos);
        if (d <= minD) {
          minD = d;
          picked = t;
        }
      }
      if (picked) {
        return { y: picked.pos, guide: { axis: "y", pos: picked.guidePos, kind: picked.kind } };
      }
      return { y };
    };

    const applyXDetent = (x: number): { x: number; guide?: SnapGuide } => {
      const left = a.x;
      const center = Math.round(a.x + (a.w - w) / 2);
      const right = a.x + a.w - w;
      const targets: Array<{ pos: number; guidePos: number; kind: EdgeAlign }> = [
        { pos: left, guidePos: a.x, kind: "start" },
        { pos: center, guidePos: Math.round(a.x + a.w / 2), kind: "center" },
        { pos: right, guidePos: a.x + a.w, kind: "end" },
      ];
      let picked: (typeof targets)[number] | null = null;
      let minD = detentThreshold;
      for (const t of targets) {
        const d = Math.abs(x - t.pos);
        if (d <= minD) {
          minD = d;
          picked = t;
        }
      }
      if (picked) {
        return { x: picked.pos, guide: { axis: "x", pos: picked.guidePos, kind: picked.kind } };
      }
      return { x };
    };

    const ySnap = applyYDetent(clampY(rawY));
    const xSnap = applyXDetent(clampX(rawX));

    const candidates: Array<{ side: EdgeSide; rect: ScreenRect; guide?: SnapGuide }> = [
      { side: "right", rect: { x: a.x + a.w, y: ySnap.y, w, h }, guide: ySnap.guide },
      { side: "left", rect: { x: a.x - w, y: ySnap.y, w, h }, guide: ySnap.guide },
      { side: "bottom", rect: { x: xSnap.x, y: a.y + a.h, w, h }, guide: xSnap.guide },
      { side: "top", rect: { x: xSnap.x, y: a.y - h, w, h }, guide: xSnap.guide },
    ];

    for (const c of candidates) {
      const overlapsOther = others.some(([, otherRect]) => rectsOverlap(c.rect, otherRect));
      if (overlapsOther) continue;
      const dist = Math.hypot(c.rect.x - rawX, c.rect.y - rawY);
      if (!best || dist < best.dist) {
        best = { rect: c.rect, anchor: anchorName, side: c.side, guide: c.guide, dist };
      }
    }
  }

  return best ? { rect: best.rect, anchor: best.anchor, side: best.side, guide: best.guide } : null;
}

const sideDelta: Record<EdgeSide, Cell> = {
  left: { column: -1, row: 0 },
  right: { column: 1, row: 0 },
  top: { column: 0, row: -1 },
  bottom: { column: 0, row: 1 },
};

/** Derives valid connected coarse grid cells from a connected ScreenRect layout. */
export function deriveCellsFromRects(primary: string, rects: Record<string, ScreenRect>): Record<string, Cell> {
  const cells: Record<string, Cell> = { [primary]: { column: 0, row: 0 } };
  const used = new Set<string>([keyOf(cells[primary])]);
  const names = Object.keys(rects);
  const queue = [primary];
  while (queue.length > 0) {
    const cur = queue.shift()!;
    const curRect = rects[cur];
    const curCell = cells[cur];
    for (const name of names) {
      if (cells[name]) continue;
      const side = touchingSide(curRect, rects[name]);
      if (!side) continue;
      let candidate = addCell(curCell, sideDelta[side]);
      if (used.has(keyOf(candidate))) {
        // Fallback to any free adjacent cell around curCell if two screens share one side.
        for (const step of directions) {
          const alt = addCell(curCell, step);
          if (!used.has(keyOf(alt))) {
            candidate = alt;
            break;
          }
        }
      }
      cells[name] = candidate;
      used.add(keyOf(candidate));
      queue.push(name);
    }
  }
  return cells;
}

export function applyScreenRect(
  layout: Layout,
  status: Status | undefined,
  name: string,
  nextRect: ScreenRect,
): Layout {
  if (name === layout.primary) return layout;
  const resolved = resolveLayoutRectsForStatus(layout, status);
  const rects: Record<string, ScreenRect> = { ...resolved, [name]: nextRect };
  const screens = deriveCellsFromRects(layout.primary, rects);
  // Keep any untouched screen cell defensively.
  for (const key of Object.keys(layout.screens)) {
    if (!screens[key]) screens[key] = layout.screens[key];
  }
  return { primary: layout.primary, screens, rects };
}

export function placeScreenSideAlign(
  layout: Layout,
  status: Status | undefined,
  name: string,
  side: EdgeSide,
  align: EdgeAlign,
): Layout {
  if (name === layout.primary) return layout;
  const resolved = resolveLayoutRectsForStatus(layout, status);
  const p = resolved[layout.primary];
  const cur = resolved[name];
  if (!p || !cur) return layout;
  const { w, h } = cur;
  let x = p.x;
  let y = p.y;
  if (side === "right" || side === "left") {
    x = side === "right" ? p.x + p.w : p.x - w;
    if (align === "start") y = p.y;
    else if (align === "end") y = p.y + p.h - h;
    else y = Math.round(p.y + (p.h - h) / 2);
  } else {
    y = side === "bottom" ? p.y + p.h : p.y - h;
    if (align === "start") x = p.x;
    else if (align === "end") x = p.x + p.w - w;
    else x = Math.round(p.x + (p.w - w) / 2);
  }
  return applyScreenRect(layout, status, name, { x, y, w, h });
}

export function updateScreenResolution(
  layout: Layout,
  status: Status | undefined,
  name: string,
  w: number,
  h: number,
): Layout {
  const cleanW = Math.max(640, Math.min(16384, Math.round(w)));
  const cleanH = Math.max(480, Math.min(16384, Math.round(h)));
  const base = resolveLayoutRectsForStatus(layout, status);
  const seed: Layout = { ...layout, rects: base };
  const resized = resolveLayoutRects(seed, { [name]: [cleanW, cleanH] });
  const screens = deriveCellsFromRects(layout.primary, resized);
  return { primary: layout.primary, screens, rects: resized };
}

export function getScreenRelation(primary: ScreenRect, screen: ScreenRect): {
  side: EdgeSide | null;
  align: EdgeAlign | "custom";
  offsetPx: number;
} {
  const side = touchingSide(primary, screen);
  if (side === "left" || side === "right") {
    if (Math.abs(screen.y - primary.y) <= 2) return { side, align: "start", offsetPx: 0 };
    if (Math.abs((screen.y + screen.h) - (primary.y + primary.h)) <= 2) {
      return { side, align: "end", offsetPx: screen.y - primary.y };
    }
    const centerY = primary.y + (primary.h - screen.h) / 2;
    if (Math.abs(screen.y - centerY) <= 4) {
      return { side, align: "center", offsetPx: Math.round(screen.y - primary.y) };
    }
    return { side, align: "custom", offsetPx: Math.round(screen.y - primary.y) };
  }
  if (side === "top" || side === "bottom") {
    if (Math.abs(screen.x - primary.x) <= 2) return { side, align: "start", offsetPx: 0 };
    if (Math.abs((screen.x + screen.w) - (primary.x + primary.w)) <= 2) {
      return { side, align: "end", offsetPx: screen.x - primary.x };
    }
    const centerX = primary.x + (primary.w - screen.w) / 2;
    if (Math.abs(screen.x - centerX) <= 4) {
      return { side, align: "center", offsetPx: Math.round(screen.x - primary.x) };
    }
    return { side, align: "custom", offsetPx: Math.round(screen.x - primary.x) };
  }
  return { side: null, align: "custom", offsetPx: 0 };
}

export function validateLayout(layout: Layout): string {
  const names = Object.keys(layout.screens);
  if (names.length < 2) return "至少保留本机和一台远程屏幕。";
  if (names.length > 32) return "布局最多可放置 32 台屏幕。";
  const cells = new Set(Object.values(layout.screens).map(keyOf));
  if (cells.size !== names.length) return "这个位置已经有屏幕。";
  if (Object.values(layout.screens).some(({ column, row }) => Math.abs(column) > 128 || Math.abs(row) > 128)) {
    return "这个位置超出了布局边界。";
  }
  const start = layout.screens[layout.primary];
  const seen = new Set([keyOf(start)]);
  const pending = [start];
  for (const cell of pending) {
    for (const direction of directions) {
      const neighbor = addCell(cell, direction);
      const key = keyOf(neighbor);
      if (cells.has(key) && !seen.has(key)) {
        seen.add(key);
        pending.push(neighbor);
      }
    }
  }
  return seen.size === names.length ? "" : "屏幕必须沿边相邻，并且能从本机到达。";
}

export function moveScreen(layout: Layout, name: string, cell: Cell, status?: Status): Layout {
  if (name === layout.primary) return layout;
  const other = occupying(layout, cell);
  if (other === name) return layout;
  if (other === layout.primary) throw new Error("本机是布局的固定参考点。");
  const screens = { ...layout.screens, [name]: cell };
  if (other) screens[other] = layout.screens[name];
  const next: Layout = { primary: layout.primary, screens };
  const reason = validateLayout(next);
  if (reason) throw new Error(reason);
  // Preserve known sizes while recomputing clean adjacent rects for the new grid placement.
  const prevRects = resolveLayoutRectsForStatus(layout, status);
  const sizes: Record<string, [number, number]> = {};
  for (const [k, r] of Object.entries(prevRects)) {
    sizes[k] = [r.w, r.h];
  }
  next.rects = resolveLayoutRects(next, sizes);
  return next;
}

export function availableCell(layout: Layout, name: string): Cell | undefined {
  const names = [name, ...Object.keys(layout.screens).filter((other) => other !== name)];
  for (const current of names) {
    for (const direction of directions) {
      const cell = addCell(layout.screens[current], direction);
      if (!occupying(layout, cell) && Math.abs(cell.column) <= 128 && Math.abs(cell.row) <= 128) {
        return cell;
      }
    }
  }
}

export function validateName(layout: Layout, value: string, original?: string): string {
  if (!value || new TextEncoder().encode(value).length > 128 || /[\u0000-\u001f\u007f]/.test(value)) {
    return "请输入有效的屏幕名称。";
  }
  if (value !== original && Object.hasOwn(layout.screens, value)) return "这个屏幕名称已存在。";
  return "";
}
