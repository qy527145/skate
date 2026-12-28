package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"skate/internal/app"
	"skate/internal/desktop"
	"skate/internal/kernelhost"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		runServer(os.Args[2:])
		return
	}
	if specPath, ok := kernelhost.HelperSpecPath(os.Args); ok {
		if err := kernelhost.Run(specPath); err != nil {
			log.Printf("kernel helper: %v", err)
			os.Exit(1)
		}
		return
	}
	if handled, err := kernelhost.MaybeRunService(os.Args); handled {
		if err != nil {
			log.Printf("kernel service: %v", err)
			os.Exit(1)
		}
		return
	}
	if handled, err := kernelhost.MaybeInstallService(os.Args); handled {
		if err != nil {
			log.Printf("install kernel service: %v", err)
			os.Exit(1)
		}
		return
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	dataDir, err := skateDataDir()
	if err != nil {
		log.Fatalf("resolve data dir: %v", err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatalf("create data dir: %v", err)
	}
	mygo.App.SetPath(mygo.PathUserData, dataDir)

	core := app.NewCore("")
	core.SetMode("desktop")
	core.SetFileDialog(desktop.NewFileDialog())
	core.SetUpdateBackend(desktop.NewUpdateBackend(core))
	mygo.Bind(app.NewAppService(core))
	mygo.Bind(app.NewSettingsService(core))
	mygo.Bind(app.NewNodesService(core))
	mygo.BindAs("RuntimeService", desktop.NewRuntimeService(core))
	mygo.BindAs("ProbeService", desktop.NewProbeService(core))
	mygo.Bind(app.NewStrategiesService(core))
	mygo.Bind(app.NewGroupsService(core))
	mygo.Bind(app.NewRuleSetService(core))
	mygo.Bind(app.NewRuleTemplateService(core))
	mygo.Bind(app.NewRuleTestService(core))
	mygo.Bind(app.NewCaptureService(core))
	mygo.Bind(app.NewRewriteService(core))
	mygo.Bind(app.NewDiagnosticsService(core))
	mygo.Bind(app.NewDataService(core))
	mygo.BindAs("UpdateService", desktop.NewUpdateService(core))
	mygo.Bind(desktop.NewDesktopService())

	var mainWin *mygo.Window
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		show := func() {
			if mainWin != nil {
				mainWin.Show()
				mainWin.Focus()
			}
		}
		if mygo.App.IsReady() {
			show()
		} else {
			mygo.App.WhenReady(show)
		}
	})

	mygo.App.WhenReady(func() {
		core.SetDataDir(dataDir)
		if err := core.Open(); err != nil {
			log.Printf("open store: %v", err)
		}

		var quitting atomic.Bool
		// Mark the quit before any window close runs: Cmd+Q and the app menu
		// close windows as part of the quit sequence, and the window's OnClose
		// handler must not turn those closes into hide-to-tray.
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
			quitting.Store(true)
		})
		mygo.App.OnQuitCanceled(func() {
			quitting.Store(false)
		})
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
			quitting.Store(true)
			mygo.GlobalShortcut.UnregisterAll()
			core.Close()
		})

		hidden := mygo.App.WasOpenedAtLogin()
		mainWin = mygo.NewWindow(mygo.WindowOptions{
			Title:           "skate",
			Width:           1080,
			Height:          720,
			MinWidth:        840,
			MinHeight:       560,
			BackgroundColor: "light-dark(#f5f6f8, #0e1014)",
			StateKey:        "main",
			URL:             "/",
			Hidden:          hidden,
		})

		settings := app.NewSettingsService(core)
		runtimeSvc := app.NewRuntimeService(core)
		strategiesSvc := app.NewStrategiesService(core)
		if err := runtimeSvc.AutoStart(); err != nil {
			log.Printf("auto-start proxy: %v", err)
		}
		showWindow := func() {
			mainWin.Show()
			mainWin.Focus()
		}

		// Tray / menu bar icon. Mygo needs a ready app; if it fails (for
		// example on a platform without a status area) the app still works.
		var tray *mygo.Tray
		buildMenu := func() *mygo.Menu {
			return buildTrayMenu(runtimeSvc, strategiesSvc, settings, showWindow, &quitting)
		}
		if t, err := mygo.NewTray(mygo.TrayOptions{
			ID:              "main",
			Icon:            trayIconPNG(),
			IconIsTemplate:  true,
			MonospacedTitle: true,
			ToolTip:         "skate",
			Menu:            buildMenu(),
		}); err != nil {
			log.Printf("tray unavailable: %v", err)
		} else {
			tray = t
			core.SetStateObserver(func() {
				if tray == nil {
					return
				}
				if st := runtimeSvc.Status(); st.Running {
					tray.SetToolTip(trayTooltip(runtimeSvc, st))
				} else {
					tray.SetToolTip("skate · 未运行")
					tray.SetTitle("")
				}
				tray.SetMenu(buildMenu())
			})
			// Keep the menu bar title and tooltip fresh with live traffic
			// rates while the proxy is running.
			go func() {
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				for range ticker.C {
					if tray == nil {
						return
					}
					st := runtimeSvc.Status()
					if !st.Running {
						tray.SetTitle("")
						continue
					}
					rate := runtimeSvc.TrafficRate()
					tray.SetTitle(fmt.Sprintf("↓%s ↑%s", compactRate(rate.Down), compactRate(rate.Up)))
					tray.SetToolTip(trayTooltip(runtimeSvc, st))
				}
			}()
		}
		registerShortcuts(runtimeSvc, settings)

		// Closing the main window hides it to the tray unless the user
		// turned that off in settings.
		mainWin.OnClose(func(e *mygo.CloseEvent) {
			if quitting.Load() || tray == nil {
				return
			}
			all, err := settings.All()
			if err != nil || all["closeToTray"] == "0" {
				return
			}
			e.PreventDefault()
			mainWin.Hide()
		})
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if quitting.Load() || mainWin == nil {
				return
			}
			if !hasVisibleWindows && tray != nil {
				showWindow()
			}
		})

	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func buildTrayMenu(runtimeSvc *app.RuntimeService, strategiesSvc *app.StrategiesService, settings *app.SettingsService, showWindow func(), quitting *atomic.Bool) *mygo.Menu {
	st := runtimeSvc.Status()
	stateText := "未运行"
	if st.Phase == "probing" {
		stateText = "测试中"
	} else if st.Running {
		stateText = "运行中"
		if st.StrategyName != "" {
			stateText += " · " + st.StrategyName
		}
	}
	items := []*mygo.MenuItem{
		{Label: "状态：" + stateText, Disabled: true},
	}
	if st.Running {
		items = append(items, &mygo.MenuItem{
			Label: "停止代理",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go func() { _, _ = runtimeSvc.Stop() }()
			},
		})
	} else {
		items = append(items, &mygo.MenuItem{
			Label: "开启代理",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go func() {
					sysProxy := false
					if all, err := settings.All(); err == nil {
						sysProxy = all["systemProxy"] == "1"
					}
					_, _ = runtimeSvc.Start(st.Strategy, sysProxy)
				}()
			},
		})
	}
	if st.Running && st.SystemProxySupported {
		items = append(items, &mygo.MenuItem{
			Label:   "设为系统代理",
			Type:    mygo.MenuItemCheckbox,
			Checked: st.SystemProxy,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go func() { _, _ = runtimeSvc.SetSystemProxy(!st.SystemProxy) }()
			},
		})
	}
	items = append(items, mygo.Separator())

	var strategyItems []*mygo.MenuItem
	if list, err := strategiesSvc.List(); err == nil {
		for _, s := range list {
			id := s.ID
			strategyItems = append(strategyItems, &mygo.MenuItem{
				Label:   s.Name,
				Type:    mygo.MenuItemRadio,
				Checked: s.ID == st.Strategy,
				Click: func(*mygo.MenuItem, *mygo.Window) {
					go func() { _, _ = runtimeSvc.SetStrategy(id) }()
				},
			})
		}
	}
	if len(strategyItems) == 0 {
		strategyItems = append(strategyItems, &mygo.MenuItem{Label: "暂无策略", Disabled: true})
	}
	items = append(items, &mygo.MenuItem{Label: "切换策略", Submenu: strategyItems})
	if st.Running {
		if nodeMenu := buildNodeSwitchMenu(runtimeSvc, st); nodeMenu != nil {
			items = append(items, nodeMenu)
		}
	}
	shortcutHint := "全局快捷键：⌘⇧P 启停代理，⌘⇧O 切换系统代理"
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		shortcutHint = "全局快捷键：Ctrl+Shift+P 启停代理，Ctrl+Shift+O 切换系统代理"
	}
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: shortcutHint, Disabled: true},
		&mygo.MenuItem{Label: "打开主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { showWindow() }},
		&mygo.MenuItem{Label: "退出 skate", Click: func(*mygo.MenuItem, *mygo.Window) {
			quitting.Store(true)
			mygo.App.Quit()
		}},
	)
	return mygo.NewMenu(items)
}

// compactRate renders a byte rate like 1.3M or 32K for the menu bar title.
func compactRate(bytesPerSecond int64) string {
	if bytesPerSecond < 1024 {
		return fmt.Sprintf("%dB", bytesPerSecond)
	}
	units := []string{"K", "M", "G", "T"}
	value := float64(bytesPerSecond)
	unit := "K"
	for _, u := range units {
		value /= 1024
		unit = u
		if value < 1024 || u == "T" {
			break
		}
	}
	if value >= 100 {
		return fmt.Sprintf("%.0f%s", value, unit)
	}
	return fmt.Sprintf("%.1f%s", value, unit)
}

func formatRate(rate int64) string {
	if rate < 1024 {
		return fmt.Sprintf("%d B/s", rate)
	}
	return compactRate(rate) + "B/s"
}

func trayTooltip(runtimeSvc *app.RuntimeService, st app.RuntimeStatus) string {
	tip := "skate · 运行中"
	if st.StrategyName != "" {
		tip += " · " + st.StrategyName
	}
	rate := runtimeSvc.TrafficRate()
	if rate.Down > 0 || rate.Up > 0 {
		tip += " · ↓" + formatRate(rate.Down) + " ↑" + formatRate(rate.Up)
	}
	return tip
}

// buildNodeSwitchMenu builds a submenu that switches the current node of
// each manually selectable group straight from the tray.
func buildNodeSwitchMenu(runtimeSvc *app.RuntimeService, st app.RuntimeStatus) *mygo.MenuItem {
	var groupMenus []*mygo.MenuItem
	for _, g := range st.Groups {
		if len(g.Members) == 0 {
			continue
		}
		switch g.Type {
		case "select", "fallback", "selector":
		default:
			continue
		}
		var nodeItems []*mygo.MenuItem
		for _, m := range g.Members {
			if m.NodeID == "" {
				continue
			}
			groupID, nodeID := g.ID, m.NodeID
			checked := m.NodeID == g.NowNodeID || (g.NowNodeID == "" && g.Now != "" && m.Name == g.Now)
			nodeItems = append(nodeItems, &mygo.MenuItem{
				Label:    m.Name,
				Type:     mygo.MenuItemRadio,
				Checked:  checked,
				KeepOpen: true,
				Click: func(*mygo.MenuItem, *mygo.Window) {
					go func() { _ = runtimeSvc.SelectGroupNode(groupID, nodeID) }()
				},
			})
		}
		if len(nodeItems) == 0 {
			continue
		}
		groupMenus = append(groupMenus, &mygo.MenuItem{Label: g.Name, Submenu: nodeItems})
	}
	if len(groupMenus) == 0 {
		return nil
	}
	return &mygo.MenuItem{Label: "切换节点", Submenu: groupMenus}
}

// registerShortcuts binds global shortcuts: CmdOrCtrl+Shift+P toggles the
// proxy and CmdOrCtrl+Shift+O toggles the system proxy while running.
func registerShortcuts(runtimeSvc *app.RuntimeService, settings *app.SettingsService) {
	if err := mygo.GlobalShortcut.RegisterWith("CmdOrCtrl+Shift+P", mygo.GlobalShortcutOptions{Description: "切换代理"}, func() {
		go func() {
			st := runtimeSvc.Status()
			if st.Running {
				_, _ = runtimeSvc.Stop()
				return
			}
			sysProxy := false
			if all, err := settings.All(); err == nil {
				sysProxy = all["systemProxy"] == "1"
			}
			_, _ = runtimeSvc.Start(st.Strategy, sysProxy)
		}()
	}); err != nil {
		log.Printf("register shortcut toggle proxy: %v", err)
	}
	if err := mygo.GlobalShortcut.RegisterWith("CmdOrCtrl+Shift+O", mygo.GlobalShortcutOptions{Description: "切换系统代理"}, func() {
		go func() {
			st := runtimeSvc.Status()
			if !st.Running || !st.SystemProxySupported {
				return
			}
			_, _ = runtimeSvc.SetSystemProxy(!st.SystemProxy)
		}()
	}); err != nil {
		log.Printf("register shortcut toggle system proxy: %v", err)
	}
}

// skateDataDir returns the directory holding all skate data. Development and
// installed builds share it, so settings and data carry across either.
func skateDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".skate"), nil
}
