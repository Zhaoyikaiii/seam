import { useEffect, useEffectEvent, useId, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import {
  ArrowDown, ArrowLeft, ArrowRight, ArrowUp, CircleAlert, CircleCheck, Clipboard, Copy,
  Grip, Laptop, LayoutGrid, ListChecks, LogOut, Monitor, MonitorUp, Plus, Radio, Save,
  Settings2, ShieldCheck, Square, Trash2, Wifi, X,
} from "lucide-react";
import "@fontsource-variable/manrope";
import "./styles.css";
import { Controller, Panel, events, type Cell, type Config, type Layout, type Status, type Workspace } from "./generated";
import { Board } from "./Board";
import { Brand, CommandPalette, Keys, type Command } from "./CommandPalette";
import { addCell, availableCell, directions, moveScreen, validateLayout, validateName } from "./layout";

type Tab = "commands" | "layout" | "connection" | "activity";
const tabs = [
  { id: "layout", title: "屏幕布局", icon: LayoutGrid },
  { id: "connection", title: "连接设置", icon: Settings2 },
  { id: "activity", title: "活动日志", icon: ListChecks },
] as const;
const stateLabels: Record<string, string> = {
  idle: "尚未启动", listening: "正在共享", connecting: "正在连接",
  connected: "已连接", retrying: "等待重连", stopping: "正在停止",
};
const moveIcons = [ArrowRight, ArrowLeft, ArrowUp, ArrowDown];
const errorText = (error: unknown) => error instanceof Error ? error.message : String(error);

function App() {
  const [workspace, setWorkspace] = useState<Workspace>();
  const [draft, setDraft] = useState<Config>();
  const [status, setStatus] = useState<Status>();
  const [tab, setTab] = useState<Tab>("commands");
  const [opened, setOpened] = useState(0);
  const [visible, setVisible] = useState(true);
  const [shortcut, setShortcut] = useState(false);
  const [selected, select] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<{ text: string; error: boolean }>();
  const [loadError, setLoadError] = useState("");
  const [adding, setAdding] = useState<Cell>();
  const [removing, setRemoving] = useState<string>();

  useEffect(() => {
    let open = true;
    const offOpened = events.panelOpened.on(() => {
      setVisible(true);
      setTab("commands");
      setOpened((count) => count + 1);
      setAdding(undefined);
      setRemoving(undefined);
    });
    const offHidden = events.panelHidden.on(() => setVisible(false));
    Panel.shortcutAvailable().then((enabled) => { if (open) setShortcut(enabled); }).catch(() => {});
    Controller.workspace().then((data) => {
      if (!open) return;
      setWorkspace(data);
      setDraft(data.config);
      setStatus(data.status);
      select(data.config.layout.primary);
    }).catch((error) => { if (open) setLoadError(errorText(error)); });
    return () => { open = false; offOpened(); offHidden(); };
  }, []);

  const ready = Boolean(workspace);
  useEffect(() => {
    if (!visible || !ready) return;
    let open = true;
    let timer: number;
    async function poll() {
      try {
        const next = await Controller.status();
        if (open) setStatus(next);
      } catch (error) {
        if (open) setMessage({ text: errorText(error), error: true });
      } finally {
        if (open) timer = window.setTimeout(poll, 850);
      }
    }
    void poll();
    return () => { open = false; window.clearTimeout(timer); };
  }, [visible, ready]);

  const expanded = tab !== "commands";
  useEffect(() => { void Panel.setExpanded(expanded).catch(() => {}); }, [expanded]);

  const handleCommandKey = useEffectEvent(hotkeys);
  useEffect(() => {
    function listener(event: KeyboardEvent) { handleCommandKey(event); }
    window.addEventListener("keydown", listener);
    return () => window.removeEventListener("keydown", listener);
  }, []);

  useEffect(() => {
    if (!message || message.error) return;
    const timer = setTimeout(() => setMessage(undefined), 3200);
    return () => clearTimeout(timer);
  }, [message]);

  if (!workspace || !draft || !status) {
    return <div className="startup"><Brand /><p>{loadError || "正在加载工作区…"}</p></div>;
  }

  const layout = draft.layout;
  const host = draft.mode === "host";
  const running = status.phase !== "idle";
  const locked = running || busy;
  const dirty = JSON.stringify(draft) !== JSON.stringify(workspace.config);
  const focused = Object.hasOwn(layout.screens, selected) ? selected : layout.primary;
  const connections = Object.keys(status.peers).length;
  const secureReady = Boolean(host ? draft.trustedClients.trim() : draft.trustedServer.trim() && draft.server.trim());

  function edit(changes: Partial<Config>) {
    if (locked) return;
    setDraft((current) => current && { ...current, ...changes });
    setMessage(undefined);
  }

  function notify(text: string, error = false) { setMessage({ text, error }); }

  function changeMode(mode: "host" | "client") {
    edit({ mode });
    setTab(mode === "host" ? "layout" : "connection");
  }

  function navigate(next: Tab) {
    if (next === "layout" && !host && locked) return;
    if (next === "layout" && !host) changeMode("host");
    else setTab(next);
  }

  function hotkeys(event: KeyboardEvent) {
    if (!status || !draft || event.isComposing || (event.target instanceof Element && event.target.closest("dialog"))) return;
    if (event.key === "Escape") {
      event.preventDefault();
      if (tab !== "commands") setTab("commands");
      else void Panel.dismiss();
      return;
    }
    if (!(event.ctrlKey || event.metaKey) || event.altKey || event.repeat) return;
    const key = event.key.toLowerCase();
    if (key === "k") {
      event.preventDefault();
      if (tab === "commands") document.querySelector<HTMLInputElement>("[data-command-search]")?.select();
      else setTab("commands");
    } else if (key === "enter") {
      event.preventDefault();
      if (status?.phase !== "stopping") void runAction(running ? "stop" : "start");
    } else if (key === "s") {
      event.preventDefault();
      if (!locked && dirty) void runAction("save");
    } else if (key === "1" || key === "2" || key === "3") {
      event.preventDefault();
      navigate(tabs[Number(key) - 1].id);
    }
  }

  async function runAction(action: "save" | "start" | "stop") {
    if (busy || !draft) return;
    if (action === "start" && !secureReady) {
      setTab("connection");
      notify(host ? "添加受信任客户端的证书指纹后即可开始共享。" : "请先填写主机地址和证书指纹。", true);
      return;
    }
    setBusy(true);
    setMessage(undefined);
    try {
      if (action === "stop") {
        await Controller.stop();
      } else if (action === "save") {
        await Controller.save(draft);
        const data = await Controller.workspace();
        setWorkspace(data);
        setDraft(data.config);
        notify("设置已保存");
      } else {
        await Controller.start(draft);
        const data = await Controller.workspace();
        setWorkspace(data);
        setDraft(data.config);
      }
      setStatus(await Controller.status());
    } catch (error) {
      notify(errorText(error), true);
    } finally {
      setBusy(false);
    }
  }

  function updateLayout(next: Layout) {
    edit({ layout: next });
  }

  function move(name: string, to: Cell) {
    if (locked) return;
    try { updateLayout(moveScreen(layout, name, to)); }
    catch (error) { notify(errorText(error), true); }
  }

  function rename(name: string, raw: string): string {
    const value = raw.trim();
    const issue = validateName(layout, value, name);
    if (issue || value === name) return issue;
    const screens = Object.fromEntries(Object.entries(layout.screens).map(([key, cell]) => [key === name ? value : key, cell]));
    edit({
      layout: { primary: layout.primary === name ? value : layout.primary, screens },
      name: draft?.name === name ? value : draft?.name,
    });
    select(value);
    return "";
  }

  function addAt(preferred?: Cell) {
    const cell = preferred ?? availableCell(layout, focused);
    if (!cell || Object.keys(layout.screens).length >= 32) return notify("没有可用的屏幕位置。", true);
    setAdding(cell);
  }

  function add(name: string, cell: Cell) {
    const next = { ...layout, screens: { ...layout.screens, [name]: cell } };
    const error = validateLayout(next);
    if (error) return error;
    updateLayout(next);
    select(name);
    setAdding(undefined);
    return "";
  }

  function remove(name: string) {
    const { [name]: _removed, ...screens } = layout.screens;
    const next = { ...layout, screens };
    const error = validateLayout(next);
    setRemoving(undefined);
    if (error) return notify(error, true);
    updateLayout(next);
    select(layout.primary);
  }

  async function copy() {
    try { await Controller.copyFingerprint(); notify("本机指纹已复制"); }
    catch (error) { notify(errorText(error), true); }
  }

  const title = tabs.find((entry) => entry.id === tab)?.title;
  const actionTitle = running ? (host ? "停止共享" : "断开连接") : host ? "启动共享" : "连接主机";
  const phase = status.phase;
  const summary = <span className={`status-pill ${["listening", "connected"].includes(phase) ? "success" : running ? "pending" : ""}`}><i /> {stateLabels[phase] ?? phase}</span>;
  const commands: Command[] = [
    {
      id: "toggle", title: phase === "stopping" ? "正在停止" : actionTitle,
      hint: host ? (running ? `${connections} 台设备在线` : "本机作为主机") : "客户端模式",
      keywords: "start stop share host client connect disconnect 停止 连接 断开 共享", icon: running ? Square : Radio,
      tone: "mint", keys: ["Ctrl", "↵"], run: () => { if (phase !== "stopping") void runAction(running ? "stop" : "start"); },
    },
    { id: "layout", title: "屏幕布局", hint: "拖拽屏幕和调整方向", keywords: "layout screen monitor arrange 设备 移动", icon: LayoutGrid,
      tone: "violet", keys: ["Ctrl", "1"], run: () => navigate("layout") },
    { id: "connection", title: "连接设置", hint: "角色、地址和配对", keywords: "settings pair fingerprint client host 证书 指纹 主机 客户端", icon: Settings2,
      keys: ["Ctrl", "2"], run: () => navigate("connection") },
    { id: "activity", title: "活动日志", hint: "连接与断开记录", keywords: "activity log error 错误 状态 诊断", icon: ListChecks,
      tone: "amber", keys: ["Ctrl", "3"], run: () => navigate("activity") },
    { id: "quit", title: "退出 Deskflow Go", hint: "结束共享并关闭托盘", keywords: "quit exit 关闭", icon: LogOut,
      searchOnly: true, run: () => void Panel.quit() },
  ];
  if (!host && locked) commands.splice(1, 1);
  if (dirty && !locked) {
    commands.splice(commands.length - 1, 0, { id: "save", title: "保存更改", hint: "保留当前设置", keywords: "save 保存",
      icon: Save, keys: ["Ctrl", "S"], run: () => void runAction("save") });
  }

  return (
    <div className="app-shell">
      {tab === "commands" ? <CommandPalette key={opened} commands={commands} status={summary} shortcut={shortcut} onDismiss={() => void Panel.dismiss()} /> : <>
      <header className="workbar draggable">
        <button className="icon-button back-button" aria-label="返回命令面板" title="返回命令面板 (Esc)" onClick={() => navigate("commands")}><ArrowLeft size={17} /></button>
        <nav aria-label="工作区">{tabs.map(({ id, title: label, icon: Icon }) =>
          <button key={id} aria-current={id === tab ? "page" : undefined} disabled={id === "layout" && locked && !host} onClick={() => navigate(id)}>
            <Icon size={15} /><span>{label}</span>
          </button>)}</nav>
        <button className="icon-button close-panel" aria-label="隐藏面板" onClick={() => void Panel.dismiss()}><X size={16} /></button>
      </header>
      <main className="main">
        <div className="content">
          <header className="page-header">
            <div><h1>{title}</h1>{dirty && <span className="unsaved"><i /> 有未保存的更改</span>}</div>
            <div className="header-actions">
              {summary}
              <button className={`button ${running ? "secondary" : "primary"}`} disabled={busy || status.phase === "stopping"}
                onClick={() => void runAction(running ? "stop" : "start")}>
                {running ? <Square size={15} /> : <Radio size={17} />}
                {phase === "stopping" ? "正在停止" : actionTitle}
              </button>
            </div>
          </header>

          {tab === "connection" && <div className="mode-row">
            <div className="mode-switch" aria-label="本机角色">
              <button aria-pressed={host} className={host ? "active" : ""} disabled={locked} onClick={() => changeMode("host")}><MonitorUp size={16} /> 共享本机键鼠</button>
              <button aria-pressed={!host} className={!host ? "active" : ""} disabled={locked} onClick={() => changeMode("client")}><Laptop size={16} /> 由其他电脑控制</button>
            </div>
          </div>}

          {status.error && tab !== "activity" && <div className="error-banner" role="status"><CircleAlert size={17} />{status.error}</div>}

          {tab === "layout" && (
            <>
              <div className="layout-columns">
                <section className="card layout-card" aria-labelledby="arrangement-title">
                  <div className="card-header">
                    <div className="heading-with-icon"><Grip size={19} /><h2 id="arrangement-title">屏幕排列</h2></div>
                    <div className="card-actions">
                      <button className="button secondary compact" disabled={locked || !dirty} onClick={() => void runAction("save")}><Save size={15} /> 保存布局</button>
                      <button className="button subtle compact" disabled={locked} onClick={() => addAt()}><Plus size={17} /> 添加屏幕</button>
                    </div>
                  </div>
                  <Board layout={layout} status={status} selected={focused} locked={locked}
                    onSelect={select} onMove={move} onAdd={addAt} />
                  <div className="canvas-footer">
                    <div className="legend"><span><i className="legend-dot blue" /> 本机</span><span><i className="legend-dot green" /> 已连接</span><span><i className="legend-dot gray" /> 离线</span></div>
                    <span>{Object.keys(layout.screens).length} 台屏幕</span>
                  </div>
                </section>

                <div className="inspector-column">
                  <Inspector key={focused} name={focused} layout={layout} status={status} locked={locked}
                    onMove={move} onRename={rename} onRemove={() => setRemoving(focused)} />
                  <section className="card option-card">
                    <div className="option-title"><Clipboard size={18} /><h2>共享剪贴板</h2>
                      <button className="switch" type="button" role="switch" aria-label="共享剪贴板"
                        aria-checked={draft.clipboard} disabled={locked} onClick={() => edit({ clipboard: !draft.clipboard })}><span /></button>
                    </div>
                    <p>在已连接的电脑之间复制纯文本。</p>
                  </section>
                </div>
              </div>
              <div className="bottom-strip">
                <span className="bottom-icon"><ShieldCheck size={20} /></span>
                <div><strong>{running ? `${connections} 台设备已连接` : secureReady ? "已配置安全配对" : "配对第一台设备"}</strong>
                  <p>{running ? "按 Ctrl + Alt + F12 可立即返回主机。" : secureReady ? "启动共享后，远程设备即可连接。" : "在两台电脑上交换证书指纹，建立加密连接。"}</p></div>
                <button className="button link-button" onClick={() => setTab("connection")}>连接设置 <ArrowRight size={15} /></button>
              </div>
            </>
          )}

          {tab === "connection" && (
            <div className="connection-columns">
              <section className="card form-card">
                <div className="section-heading"><span className="device-icon"><Wifi size={19} /></span><div>
                  <h2>{host ? "主机设置" : "连接到主机"}</h2>
                  <p>{host ? "控制其他设备，同时向已配对的客户端提供连接。" : "连接成功后，这台电脑会出现在主机的屏幕布局中。"}</p>
                </div></div>
                {host ? <>
                  <label className="field">监听地址<input value={draft.listen} disabled={locked} onChange={(e) => edit({ listen: e.target.value })} placeholder=":24800" /></label>
                  <label className="field">受信任的客户端指纹<textarea rows={3} spellCheck={false} value={draft.trustedClients} disabled={locked}
                    placeholder="粘贴另一台电脑上显示的 SHA-256 指纹" onChange={(e) => edit({ trustedClients: e.target.value })} /></label>
                  <p className="field-hint">多个客户端指纹用逗号或换行分隔。客户端的屏幕名称也须添加到布局。</p>
                </> : <>
                  <label className="field">主机地址<input value={draft.server} disabled={locked} onChange={(e) => edit({ server: e.target.value })} placeholder="192.168.1.10:24800" /></label>
                  <label className="field">本机屏幕名称<input value={draft.name} disabled={locked} onChange={(e) => edit({ name: e.target.value })} />
                    <span className="field-hint">与主机布局中的屏幕名称一致。</span></label>
                  <label className="field">主机证书指纹<textarea rows={2} spellCheck={false} value={draft.trustedServer} disabled={locked}
                    placeholder="粘贴主机上显示的 SHA-256 指纹" onChange={(e) => edit({ trustedServer: e.target.value })} /></label>
                  <label className="inline-toggle"><span>共享纯文本剪贴板</span><button className="switch" role="switch" aria-label="共享剪贴板"
                    aria-checked={draft.clipboard} disabled={locked} onClick={() => edit({ clipboard: !draft.clipboard })}><span /></button></label>
                </>}
                <div className="form-actions"><button className="button secondary" disabled={locked || !dirty} onClick={() => void runAction("save")}><Save size={16} /> 保存设置</button></div>
              </section>
              <section className="card identity-card">
                <div className="section-heading"><span className="device-icon"><ShieldCheck size={19} /></span><div><h2>本机证书</h2><p>将此指纹填入另一台电脑的连接设置。</p></div></div>
                <div className="certificate">{workspace.fingerprint.match(/.{1,4}/g)?.join(" ")}</div>
                <button className="button secondary" onClick={() => void copy()}><Copy size={16} /> 复制指纹</button>
                <div className="address-box"><strong>{host ? "本机地址" : "当前连接"}</strong>
                  {host ? (workspace.addresses.length ? workspace.addresses.map((ip) => <code key={ip}>{`${ip}:${(status.address || draft.listen).split(":").at(-1) || "24800"}`}</code>) : <span>未检测到可用的 IPv4 地址</span>)
                    : <code>{status.address || draft.server || "尚未配置主机"}</code>}
                </div>
              </section>
            </div>
          )}

          {tab === "activity" && (
            <section className="card activity-card">
              <div className="card-header"><div className="heading-with-icon"><ListChecks size={19} /><h2>连接记录</h2></div>
                <span className="muted">{status.records.length} 条记录</span></div>
              {status.records.length ? (
                <ol className="activity-list">
                  {status.records.slice().reverse().map((record, index) =>
                    <li key={`${record.time}-${index}`}><time>{record.time}</time><i className={`record-dot ${record.level}`} /><span>{record.text}</span></li>)}
                </ol>
              ) : <div className="empty-activity"><ListChecks size={32} /><h3>暂无连接记录</h3><p>启动共享或连接主机后，记录会显示在这里。</p></div>}
            </section>
          )}
        </div>
      </main>
      <footer className="workspace-footer"><span><Keys items={["Esc"]} /> 返回命令面板</span><span><Keys items={["Ctrl", "K"]} /> 搜索命令</span></footer>
      </>}

      {message && <div className={`toast ${message.error ? "toast-error" : ""}`} role={message.error ? "alert" : "status"}>
        {message.error ? <CircleAlert size={19} /> : <CircleCheck size={19} />} <span>{message.text}</span>
        <button className="icon-button" aria-label="关闭提示" onClick={() => setMessage(undefined)}><X size={16} /></button>
      </div>}
      {adding && <NameDialog layout={layout} cell={adding} onClose={() => setAdding(undefined)} onAdd={(name) => add(name, adding)} />}
      {removing && <Modal title="移除屏幕" onClose={() => setRemoving(undefined)}>
        <p className="modal-description">从布局中移除 <strong>{removing}</strong>？保存后，该屏幕将无法连接此主机。</p>
        <div className="modal-actions"><button className="button secondary" onClick={() => setRemoving(undefined)}>取消</button>
          <button className="button danger" onClick={() => remove(removing)}>移除屏幕</button></div>
      </Modal>}
    </div>
  );
}

function Inspector({ name, layout, status, locked, onMove, onRename, onRemove }: {
  name: string; layout: Layout; status: Status; locked: boolean;
  onMove: (name: string, cell: Cell) => void; onRename: (name: string, raw: string) => string; onRemove: () => void;
}) {
  const local = name === layout.primary;
  const device = local ? status.local : status.peers[name];
  const position = layout.screens[name];
  const origin = layout.screens[layout.primary];
  const [value, setValue] = useState(name);
  const [error, setError] = useState("");
  const Icon = local ? Monitor : Laptop;
  function submit(event: FormEvent) { event.preventDefault(); setError(onRename(name, value)); }
  return <section className="card inspector">
    <div className="inspector-title"><h2>屏幕详情</h2></div>
    <div className="device-heading">
      <span className="device-icon"><Icon size={22} /></span>
      <div><strong title={name}>{name}</strong><span>{local ? "本机 · 主屏幕" : device ? "远程设备 · 已连接" : "远程设备 · 离线"}</span></div>
    </div>
    <form onSubmit={submit}>
      <label className="field">屏幕名称
        <div className="inline-edit"><input value={value} onChange={(event) => { setValue(event.target.value); setError(""); }} disabled={locked} />
          {value.trim() !== name && <button type="submit" disabled={locked} className="button subtle compact">确认</button>}
        </div>
      </label>
      {error && <span className="field-error">{error}</span>}
    </form>
    <div className="position-section"><strong>相对主屏位置</strong>
      <div className="coordinates"><span>列 <b>{position.column - origin.column}</b></span><span>行 <b>{position.row - origin.row}</b></span></div>
      {!local && <div className="nudge-row" aria-label="移动屏幕">
        {directions.map((direction, index) => {
          const Move = moveIcons[index];
          return <button key={direction.label} className="icon-button nudge" disabled={locked}
            onClick={() => onMove(name, addCell(position, direction))} title={direction.label} aria-label={direction.label}><Move size={16} /></button>;
        })}
      </div>}
    </div>
    {device?.width > 0 && <p className="resolution">分辨率 <b>{device.width} × {device.height}</b></p>}
    {!local && <button className="button remove-button" disabled={locked} onClick={onRemove}><Trash2 size={15} /> 移除屏幕</button>}
  </section>;
}

function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode }) {
  const [dialog, setDialog] = useState<HTMLDialogElement | null>(null);
  const titleID = useId();
  useEffect(() => { if (dialog && !dialog.open) dialog.showModal(); }, [dialog]);
  return <dialog ref={setDialog} className="modal" aria-labelledby={titleID} onCancel={(event) => { event.preventDefault(); onClose(); }}>
    <div className="modal-header"><h2 id={titleID}>{title}</h2><button className="icon-button" aria-label="关闭窗口" onClick={onClose}><X size={19} /></button></div>
    {children}
  </dialog>;
}

function NameDialog({ layout, cell, onClose, onAdd }: {
  layout: Layout; cell: Cell; onClose: () => void; onAdd: (name: string) => string;
}) {
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const primary = layout.screens[layout.primary];
  function submit(event: FormEvent) {
    event.preventDefault();
    const value = name.trim();
    setError(validateName(layout, value) || onAdd(value));
  }
  return <Modal title="添加屏幕" onClose={onClose}>
    <form onSubmit={submit}>
      <p className="modal-description">填写远程电脑的屏幕名称，放到第 {cell.column - primary.column} 列、第 {cell.row - primary.row} 行。</p>
      <label className="field">屏幕名称<input autoFocus value={name} placeholder="例如 office-laptop" onChange={(event) => { setName(event.target.value); setError(""); }} /></label>
      {error && <p className="field-error" role="alert">{error}</p>}
      <div className="modal-actions"><button className="button secondary" type="button" onClick={onClose}>取消</button>
        <button className="button primary" type="submit"><Plus size={17} /> 添加屏幕</button></div>
    </form>
  </Modal>;
}

createRoot(document.getElementById("root")!).render(<App />);
