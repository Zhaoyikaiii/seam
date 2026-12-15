import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { CornerDownLeft, Search, X, type LucideIcon } from "lucide-react";
import { useI18n } from "./i18n";
import { summonShortcutKeys } from "./keys";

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
};

export function Keys({ items }: { items: string[] }) {
  return <span className="keys">{items.map((key, idx) => <kbd key={`${key}-${idx}`}>{key}</kbd>)}</span>;
}

export function Brand({ compact = false }: { compact?: boolean }) {
  return (
    <div className={`brand ${compact ? "brand-compact" : ""}`}>
      <span className="brand-mark" aria-hidden="true">
        <svg viewBox="0 0 16 16" width={compact ? 11 : 13} height={compact ? 11 : 13} fill="none">
          <path d="M2.5 5.25A1.75 1.75 0 0 1 4.25 3.5h3A1.75 1.75 0 0 1 9 5.25v5.5a1.75 1.75 0 0 1-1.75 1.75h-3A1.75 1.75 0 0 1 2.5 10.75v-5.5Z" stroke="currentColor" strokeWidth="1.5" />
          <path d="M9.5 5.5h2.25A1.75 1.75 0 0 1 13.5 7.25v3.5a1.75 1.75 0 0 1-1.75 1.75H9.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      </span>
      <strong>Deskflow Go</strong>
    </div>
  );
}

export function CommandPalette({ commands, status, shortcut, mac, onDismiss, onToggleLang }: {
  commands: Command[];
  status: React.ReactNode;
  shortcut: boolean;
  mac: boolean;
  onDismiss: () => void;
  onToggleLang: () => void;
}) {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const results = useRef<HTMLDivElement>(null);
  const words = query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
  const shown = words.length ? commands.filter((entry) =>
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
          <button
            type="button"
            className="lang-chip"
            title={t("footer.langTitle")}
            onClick={onToggleLang}
          >
            {t("footer.langLabel")}
          </button>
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
              <span className="summon-shortcut"><Keys items={summonShortcutKeys(mac)} /> {t("palette.summon")}</span>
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
