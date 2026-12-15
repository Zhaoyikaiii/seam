// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"log"

	"deskflow-go/internal/desktopapp"
	"deskflow-go/internal/matrix"

	"github.com/egoist/mygo"
)

//go:embed icon.png
var trayIcon []byte

var PanelOpened = mygo.NewEvent[bool]("panel-opened")
var PanelHidden = mygo.NewEvent[bool]("panel-hidden")

// Panel binds the resident window actions used by the React command palette.
type Panel struct {
	controller *desktopapp.Controller
	window     *mygo.Window
	tray       *mygo.Tray
	shortcut   bool
	accel      string
	expanded   bool
	quitting   bool
}

func (p *Panel) ready(controller *desktopapp.Controller) {
	p.controller = controller
	mygo.Theme.SetSource(mygo.ThemeDark)
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "deskflow-go", Icon: trayIcon, ToolTip: "Deskflow Go",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开命令面板", Click: func(*mygo.MenuItem, *mygo.Window) { p.show() }},
			{Label: "断开所有设备", Click: func(*mygo.MenuItem, *mygo.Window) { controller.Stop() }},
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

	accel := controller.PanelShortcut()
	if err := mygo.GlobalShortcut.RegisterWith(accel, mygo.GlobalShortcutOptions{Description: "打开 Deskflow Go 命令面板"}, p.toggle); err != nil {
		log.Printf("global shortcut %s unavailable: %v", accel, err)
	} else {
		p.shortcut = true
		p.accel = accel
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

func (p *Panel) unregisterShortcut() {
	if p.shortcut && p.accel != "" {
		mygo.GlobalShortcut.Unregister(p.accel)
		p.shortcut = false
		p.accel = ""
	}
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

// SetExpanded is retained for binding compatibility; the panel uses one unified window size.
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

// Shortcut returns the currently configured global summon shortcut chord.
func (p *Panel) Shortcut() string {
	var current string
	mygo.RunOnMain(func() {
		if p.accel != "" {
			current = p.accel
		} else if p.controller != nil {
			current = p.controller.PanelShortcut()
		} else {
			current = matrix.DefaultPanelShortcut()
		}
	})
	return current
}

// SetShortcut dynamically re-registers the global summon shortcut and persists it.
func (p *Panel) SetShortcut(chord string) (string, error) {
	norm := matrix.NormalizeChord(chord)
	if norm == "" {
		return "", errors.New("无效的全局快捷键格式")
	}
	var regErr error
	mygo.RunOnMain(func() {
		prev := p.accel
		wasReg := p.shortcut
		if wasReg && prev == norm {
			return
		}
		if wasReg && prev != "" {
			mygo.GlobalShortcut.Unregister(prev)
		}
		if err := mygo.GlobalShortcut.RegisterWith(norm, mygo.GlobalShortcutOptions{Description: "打开 Deskflow Go 命令面板"}, p.toggle); err != nil {
			// Roll back to previous shortcut if OS rejected the new one.
			if wasReg && prev != "" {
				if rbErr := mygo.GlobalShortcut.RegisterWith(prev, mygo.GlobalShortcutOptions{Description: "打开 Deskflow Go 命令面板"}, p.toggle); rbErr == nil {
					p.shortcut = true
					p.accel = prev
				} else {
					p.shortcut = false
					p.accel = ""
				}
			}
			regErr = fmt.Errorf("无法注册全局快捷键 %s（可能与其他应用冲突）: %w", norm, err)
			return
		}
		p.shortcut = true
		p.accel = norm
		if p.controller != nil {
			desktopapp.SetPanelShortcut(p.controller, func() { go mygo.RunOnMain(p.show) })
		}
	})
	if regErr != nil {
		return "", regErr
	}
	if p.controller != nil {
		return p.controller.UpdatePanelShortcut(norm)
	}
	return norm, nil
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
