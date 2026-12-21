package main

import (
	"log"
	"os"
	"sync/atomic"

	"github.com/egoist/mygo"

	"skate/internal/app"
	"skate/internal/kernelhost"
)

func main() {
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

	core := app.NewCore("")
	mygo.Bind(app.NewAppService(core))
	mygo.Bind(app.NewSettingsService(core))
	mygo.Bind(app.NewNodesService(core))
	mygo.Bind(app.NewRuntimeService(core))
	mygo.Bind(app.NewProbeService(core))
	mygo.Bind(app.NewStrategiesService(core))
	mygo.Bind(app.NewGroupsService(core))
	mygo.Bind(app.NewRuleTestService(core))
	mygo.Bind(app.NewDataService(core))
	mygo.Bind(app.NewDesktopService())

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
		dataDir, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Fatalf("resolve data dir: %v", err)
		}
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
			ID:             "main",
			Icon:           trayIconPNG(),
			IconIsTemplate: true,
			ToolTip:        "skate",
			Menu:           buildMenu(),
		}); err != nil {
			log.Printf("tray unavailable: %v", err)
		} else {
			tray = t
			core.SetStateObserver(func() {
				if tray == nil {
					return
				}
				if st := runtimeSvc.Status(); st.Running {
					tray.SetToolTip("skate · 运行中 · " + st.StrategyName)
				} else {
					tray.SetToolTip("skate · 未运行")
				}
				tray.SetMenu(buildMenu())
			})
		}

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
	items = append(items,
		&mygo.MenuItem{Label: "切换策略", Submenu: strategyItems},
		mygo.Separator(),
		&mygo.MenuItem{Label: "打开主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { showWindow() }},
		&mygo.MenuItem{Label: "退出 skate", Click: func(*mygo.MenuItem, *mygo.Window) {
			quitting.Store(true)
			mygo.App.Quit()
		}},
	)
	return mygo.NewMenu(items)
}
