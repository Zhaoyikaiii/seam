import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { ArrowDown, ArrowUp, CornerDownLeft, Link2, Search, X, type LucideIcon } from "lucide-react";

export type Command = {
  id: string;
  title: string;
  hint: string;
  keywords: string;
  icon: LucideIcon;
  tone?: "mint" | "violet" | "amber";
  keys?: string[];
  run: () => void;
  searchOnly?: boolean;
};

export function Keys({ items }: { items: string[] }) {
  return <span className="keys">{items.map((key) => <kbd key={key}>{key}</kbd>)}</span>;
}

export function Brand() {
  return <div className="brand"><span className="brand-mark"><Link2 size={16} strokeWidth={2.4} /></span><strong>Deskflow <span>Go</span></strong></div>;
}

export function CommandPalette({ commands, status, shortcut, onDismiss }: {
  commands: Command[];
  status: React.ReactNode;
  shortcut: boolean;
  onDismiss: () => void;
}) {
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const results = useRef<HTMLDivElement>(null);
  const words = query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
  const shown = words.length ? commands.filter((entry) =>
    words.every((word) => `${entry.title} ${entry.hint} ${entry.keywords}`.toLocaleLowerCase().includes(word))
  ) : commands.filter((entry) => !entry.searchOnly);
  const selected = Math.min(cursor, shown.length - 1);

  useEffect(() => { input.current?.focus(); }, []);
  useEffect(() => {
    results.current?.querySelector("[aria-selected='true']")?.scrollIntoView({ block: "nearest" });
  }, [selected]);

  function onKeys(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing || event.ctrlKey || event.metaKey || event.altKey) return;
    if (event.key === "Escape" && query) {
      event.preventDefault();
      event.stopPropagation();
      setQuery("");
      setCursor(0);
    } else if (shown.length && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
      event.preventDefault();
      setCursor((selected + (event.key === "ArrowDown" ? 1 : -1) + shown.length) % shown.length);
    } else if (event.key === "Enter" && !event.repeat && selected >= 0) {
      event.preventDefault();
      shown[selected].run();
    }
  }

  return (
    <div className="palette">
      <header className="palette-header draggable">
        <Brand />
        <div className="palette-header-actions">{status}<button className="icon-button close-panel" aria-label="隐藏面板" title="隐藏面板 (Esc)" onClick={onDismiss}><X size={16} /></button></div>
      </header>
      <div className="search-bar">
        <Search size={22} strokeWidth={1.8} />
        <input ref={input} data-command-search role="combobox" aria-expanded="true" aria-label="搜索命令"
          aria-autocomplete="list" aria-controls="commands" aria-activedescendant={selected >= 0 ? `command-${shown[selected].id}` : undefined}
          value={query} placeholder="搜索命令…" spellCheck={false} onKeyDown={onKeys}
          onChange={(event) => { setQuery(event.target.value); setCursor(0); }} />
        {query && <button className="icon-button" aria-label="清除搜索" onClick={() => { setQuery(""); setCursor(0); input.current?.focus(); }}><X size={16} /></button>}
      </div>
      <div className="results-title">{words.length ? `搜索结果 · ${shown.length}` : "常用操作"}</div>
      <div className="results" ref={results} id="commands" role="listbox" aria-label="命令">
        {shown.map((entry, index) => {
          const Icon = entry.icon;
          return (
            <button key={entry.id} id={`command-${entry.id}`} role="option" aria-selected={index === selected} tabIndex={-1}
              type="button" className="command-row" onMouseEnter={() => setCursor(index)} onMouseDown={(event) => event.preventDefault()} onClick={entry.run}>
              <span className={`command-icon ${entry.tone || ""}`}><Icon size={16} strokeWidth={2} /></span>
              <span className="command-title">{entry.title}</span>
              <span className="command-hint">{entry.hint}</span>
              {entry.keys && <Keys items={entry.keys} />}
            </button>
          );
        })}
        {!shown.length && <div className="no-commands">没有匹配的命令</div>}
      </div>
      <footer className="palette-footer">
        <span className="summon-shortcut">{shortcut ? <><Keys items={["Ctrl", "Alt", "Space"]} /> 唤起面板</> : "从系统托盘或任务栏打开"}</span>
        <div className="footer-keys"><span className="keys"><kbd><ArrowUp size={11} /></kbd><kbd><ArrowDown size={11} /></kbd></span><span>选择</span>
          <span className="keys"><kbd><CornerDownLeft size={12} /></kbd></span><span>执行</span><Keys items={["Esc"]} /><span>隐藏</span></div>
      </footer>
    </div>
  );
}
