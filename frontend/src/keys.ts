export function isMacOS(localOs?: string): boolean {
  if (localOs) {
    return localOs === "darwin";
  }
  if (typeof navigator !== "undefined") {
    return /mac|darwin/i.test(navigator.platform || navigator.userAgent || "");
  }
  return false;
}

export function primaryModKey(mac: boolean): string {
  return mac ? "⌘" : "Ctrl";
}

export function summonShortcutKeys(mac: boolean): string[] {
  return mac ? ["⌘", "⌥", "Space"] : ["Ctrl", "Alt", "Space"];
}

export function formatKeyToken(raw: string, mac: boolean): string {
  const lower = raw.trim().toLowerCase();
  switch (lower) {
    case "mod":
    case "cmdorctrl":
      return mac ? "⌘" : "Ctrl";
    case "super":
    case "meta":
    case "cmd":
    case "command":
    case "win":
      return mac ? "⌘" : "Win";
    case "alt":
    case "option":
    case "opt":
      return mac ? "⌥" : "Alt";
    case "ctrl":
    case "control":
      return mac ? "⌃" : "Ctrl";
    case "shift":
      return mac ? "⇧" : "Shift";
    case "space":
      return "Space";
    case "enter":
    case "return":
      return "↵";
    default:
      return raw;
  }
}

export function formatChordTokens(chord: string, mac: boolean): string[] {
  if (!chord.trim()) return [];
  return chord
    .split("+")
    .map((part) => part.trim())
    .filter(Boolean)
    .map((part) => formatKeyToken(part, mac));
}

export function formatChordText(chord: string, mac: boolean): string {
  const tokens = formatChordTokens(chord, mac);
  if (!tokens.length) return "";
  return mac ? tokens.join("") : tokens.join("+");
}
