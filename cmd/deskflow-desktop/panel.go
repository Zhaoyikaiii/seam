// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	_ "embed"
	"log"

	"deskflow-go/internal/desktopapp"

	"github.com/egoist/mygo"
)

const panelShortcut = "CmdOrCtrl+Alt+Space"

//go:embed icon.png
var trayIcon []byte

var PanelOpened = mygo.NewEvent[bool]("panel-opened")
var PanelHidden = mygo.NewEvent[bool]("panel-hidden")

// Panel binds the resident window actions used by the React command palette.
type Panel struct {
	window   *mygo.Window
	tray     *mygo.Tray
	shortcut bool
	expanded bool
	quitting bool
}

func (p *Panel) ready(controller *desktopapp.Controller) {
	mygo.Theme.SetSource(mygo.ThemeDark)
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "deskflow-go", Icon: trayIcon, ToolTip: "Deskflow Go",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开命令面板", Click: func(*mygo.MenuItem, *mygo.Window) { p.show() }},
			{Label: "停止共享或断开连接", Click: func(*mygo.MenuItem, *mygo.Window) { controller.Stop() }},
			mygo.Separator(),
			{Label: "退出 Deskflow Go", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		}),
	})
	if err != nil {
		log.Printf("tray unavailable: %v", err)
	} else {
		p.tray = tray
		p.tray.OnClick(p.toggle)
	}
	if err := mygo.GlobalShortcut.RegisterWith(panelShortcut, mygo.GlobalShortcutOptions{Description: "打开 Deskflow Go 命令面板"}, p.toggle); err != nil {
		log.Printf("global shortcut %s unavailable: %v", panelShortcut, err)
	} else {
		p.shortcut = true
		desktopapp.SetPanelShortcut(controller, func() { go mygo.RunOnMain(p.show) })
	}
	p.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "Deskflow Go", URL: "/", Frameless: true, AlwaysOnTop: p.resident(),
		Width: 780, Height: 520, MinWidth: 620, MinHeight: 420, CornerRadius: 12,
		BackgroundColor: "#181818",
	})
	p.window.OnClose(func(event *mygo.CloseEvent) {
		if !p.quitting && p.resident() {
			event.PreventDefault()
			p.hide()
		}
	})
	p.show()
}

func (p *Panel) resident() bool { return p.tray != nil || p.shortcut }

func (p *Panel) show() {
	if p.window == nil || p.quitting {
		return
	}
	p.expanded = false
	p.resize()
	p.window.Show()
	p.window.Focus()
	_ = PanelOpened.Emit(p.window, true)
}

func (p *Panel) toggle() {
	if p.window != nil && p.window.IsVisible() {
		p.hide()
	} else {
		p.show()
	}
}

func (p *Panel) hide() {
	p.window.Hide()
	_ = PanelHidden.Emit(p.window, true)
}

func (p *Panel) resize() {
	display := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	area := display.WorkArea
	width, height := 780, 520
	if area.Width > 0 && area.Height > 0 {
		width, height = min(width, area.Width), min(height, area.Height)
	}
	p.window.SetSize(width, height)
	if area.Width > 0 && area.Height > 0 {
		p.window.SetPosition(area.X+(area.Width-width)/2, area.Y+(area.Height-height)/3)
	}
}

// SetExpanded is retained for binding compatibility; the Raycast panel uses one unified window size.
func (p *Panel) SetExpanded(expanded bool) {
	mygo.RunOnMain(func() {
		p.expanded = expanded
	})
}

func (p *Panel) ShortcutAvailable() bool {
	var enabled bool
	mygo.RunOnMain(func() { enabled = p.shortcut })
	return enabled
}

func (p *Panel) Dismiss() {
	mygo.RunOnMain(func() {
		if p.window == nil {
			return
		}
		if p.resident() {
			p.hide()
		} else {
			p.window.Minimize()
		}
	})
}

func (*Panel) Quit() { mygo.App.Quit() }
