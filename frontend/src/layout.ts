import type { Cell, Layout } from "./generated";

export const directions = [
  { column: 1, row: 0, label: "右移" },
  { column: -1, row: 0, label: "左移" },
  { column: 0, row: -1, label: "上移" },
  { column: 0, row: 1, label: "下移" },
] as const;

export const keyOf = ({ column, row }: Cell) => `${column}:${row}`;
export const addCell = (cell: Cell, move: Cell): Cell => ({
  column: cell.column + move.column,
  row: cell.row + move.row,
});
export const occupying = (layout: Layout, cell: Cell) =>
  Object.keys(layout.screens).find((name) => keyOf(layout.screens[name]) === keyOf(cell));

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

export function moveScreen(layout: Layout, name: string, cell: Cell): Layout {
  if (name === layout.primary) return layout;
  const other = occupying(layout, cell);
  if (other === name) return layout;
  if (other === layout.primary) throw new Error("本机是布局的固定参考点。");
  const screens = { ...layout.screens, [name]: cell };
  if (other) screens[other] = layout.screens[name];
  const next = { ...layout, screens };
  const reason = validateLayout(next);
  if (reason) throw new Error(reason);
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
