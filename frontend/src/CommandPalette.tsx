import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { CornerDownLeft, Search, X, type LucideIcon } from "lucide-react";
import { useI18n } from "./i18n";
import { formatChordTokens, summonShortcutKeys } from "./keys";

export type Command = {
  id: string;
  section?: string;
  title: string;
  hint: string;
  keywords: string;
  icon: LucideIcon;
  tone?: "green" | "accent" | "amber" | "neutral";
  active?: boolean;
  keys?: string[];
  preview?: React.ReactNode;
  run: () => void;
  searchOnly?: boolean;
  aliases?: string[];
};

export function Keys({ items }: { items: string[] }) {
  return <span className="keys">{items.map((key, idx) => <kbd key={`${key}-${idx}`}>{key}</kbd>)}</span>;
}

export function Brand({ compact = false }: { compact?: boolean }) {
  return (
    <div className={`brand ${compact ? "brand-compact" : ""}`}>
      <span className="brand-mark" aria-hidden="true">
        <svg viewBox="0 0 18 18" width={compact ? 13 : 15} height={compact ? 13 : 15} fill="none">
          <rect x="1.75" y="4.25" width="7" height="8" rx="1.75" stroke="currentColor" strokeWidth="1.5" />
          <line x1="10.75" y1="7" x2="10.75" y2="12" stroke="var(--accent)" strokeWidth="1.7" strokeLinecap="round" />
          <rect x="12.75" y="6.75" width="3.75" height="5.5" rx="1.4" stroke="currentColor" strokeWidth="1.5" />
        </svg>
      </span>
      <strong>Seam</strong>
    </div>
  );
}

export function CommandPalette({ commands, status, shortcut, panelShortcut, mac, onDismiss }: {
  commands: Command[];
  status: React.ReactNode;
  shortcut: boolean;
  panelShortcut: string;
  mac: boolean;
  onDismiss: () => void;
}) {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const results = useRef<HTMLDivElement>(null);
  const words = query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
  const shown = words.length ? commands.filter((entry) =>
    entry.aliases?.includes(words.join("")) ||
    words.every((word) => `${entry.section ?? ""} ${entry.title} ${entry.hint} ${entry.keywords}`.toLocaleLowerCase().includes(word))
  ) : commands.filter((entry) => !entry.searchOnly);
  const selected = shown.length ? Math.min(cursor, shown.length - 1) : -1;
  const activeCommand = selected >= 0 ? shown[selected] : undefined;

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

  let lastSection: string | undefined;

  return (
    <div className="palette">
      <header className="search-bar draggable">
        <Search size={17} strokeWidth={1.9} className="search-icon" />
        <input
          ref={input}
          data-command-search
          role="combobox"
          aria-expanded="true"
          aria-label={t("palette.placeholder")}
          aria-autocomplete="list"
          aria-controls="commands"
          aria-activedescendant={activeCommand ? `command-${activeCommand.id}` : undefined}
          value={query}
          placeholder={t("palette.placeholder")}
          spellCheck={false}
          onKeyDown={onKeys}
          onChange={(event) => { setQuery(event.target.value); setCursor(0); }}
        />
        <div className="search-accessories">
          {query && (
            <button
              type="button"
              className="icon-button"
              aria-label={t("palette.clearSearch")}
              onClick={() => { setQuery(""); setCursor(0); input.current?.focus(); }}
            >
              <X size={14} />
            </button>
          )}
          {status}
          <button
            type="button"
            className="icon-button close-panel"
            aria-label={t("palette.hidePanel")}
            title={`${t("palette.hidePanel")} (Esc)`}
            onClick={onDismiss}
          >
            <X size={15} />
          </button>
        </div>
      </header>

      <div className={`palette-body ${activeCommand?.preview ? "with-preview" : ""}`}>
        <div className="results" ref={results} id="commands" role="listbox" aria-label={t("footer.commands")}>
          {words.length > 0 && shown.length > 0 && (
            <div className="results-section">{t("palette.searchResults", { n: shown.length })}</div>
          )}
          {shown.map((entry, index) => {
            const Icon = entry.icon;
            const showSection = !words.length && entry.section && entry.section !== lastSection;
            if (showSection) lastSection = entry.section;
            return (
              <div key={entry.id} className="command-group-item">
                {showSection && <div className="results-section">{entry.section}</div>}
                <button
                  id={`command-${entry.id}`}
                  role="option"
                  aria-selected={index === selected}
                  tabIndex={-1}
                  type="button"
                  className="command-row"
                  onMouseEnter={() => setCursor(index)}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={entry.run}
                >
                  <span className={`command-icon ${entry.tone || "neutral"}`}>
                    <Icon size={14} strokeWidth={2} />
                  </span>
                  <span className="command-main">
                    <span className="command-title">{entry.title}</span>
                    <span className="command-hint">{entry.hint}</span>
                  </span>
                  {entry.active && <span className="active-tag">{t("common.active")}</span>}
                  {entry.keys && <Keys items={entry.keys} />}
                </button>
              </div>
            );
          })}
          {!shown.length && <div className="no-commands">{t("palette.noMatches")}</div>}
        </div>
        {activeCommand?.preview && (
          <aside className="palette-preview" aria-label="Preview">
            {activeCommand.preview}
          </aside>
        )}
      </div>

      <footer className="palette-footer draggable">
        <div className="footer-left">
          <Brand compact />
          {shortcut && (
            <>
              <span className="footer-sep" />
              <span className="summon-shortcut">
                <Keys items={panelShortcut ? formatChordTokens(panelShortcut, mac) : summonShortcutKeys(mac)} /> {t("palette.summon")}
              </span>
            </>
          )}
        </div>
        <div className="footer-actions">
          {activeCommand && (
            <>
              <span className="footer-action primary">
                <span>{activeCommand.title}</span>
                <span className="keys"><kbd><CornerDownLeft size={11} /></kbd></span>
              </span>
              <span className="footer-sep" />
            </>
          )}
          <span className="footer-action">
            <span>{t("palette.hide")}</span>
            <Keys items={["Esc"]} />
          </span>
        </div>
      </footer>
    </div>
  );
}
