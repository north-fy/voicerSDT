package main

import (
	"embed"
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/north/voicer/internal/services"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/trayicon.png
var trayIcon []byte

func init() {
	// Register custom events so the binding generator produces typed helpers.
	application.RegisterEvent[string]("state")
	application.RegisterEvent[string]("answer:start")
	application.RegisterEvent[string]("answer:delta")
	application.RegisterEvent[string]("answer:done")
	application.RegisterEvent[string]("ui:view")
	application.RegisterEvent[float64]("audio:level")
	application.RegisterEvent[services.PartialPayload]("transcript:partial")
	application.RegisterEvent[int]("session:started")
	application.RegisterEvent[services.FinalPayload]("transcript:final")
	application.RegisterEvent[services.STTStatusPayload]("stt:status")
	application.RegisterEvent[services.ErrorPayload]("error")
}

func main() {
	// Queue relaunches until WebView2 is ready, including simultaneous starts.
	var single *application.SingleInstanceOptions
	relaunch := make(chan struct{}, 1)
	if runtime.GOOS == "windows" {
		single = &application.SingleInstanceOptions{
			UniqueID: "dev.north.voicer",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				select {
				case relaunch <- struct{}{}:
				default:
				}
			},
		}
	}
	appService := services.NewAppService()

	app := application.New(application.Options{
		Name:           "Voicer",
		SingleInstance: single,
		Description:    "AI interview assistant",
		Services: []application.Service{
			application.NewService(appService),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		// Route the last window close through Quit so Wails runs shutdown
		// hooks and removes the notification icon before the message loop exits.
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
		Mac: application.MacOptions{
			// No Dock icon: Voicer lives in the menu bar.
			ActivationPolicy: application.ActivationPolicyAccessory,
			// Hiding the overlay must not quit the app.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		OnShutdown: appService.Shutdown,
	})

	overlay := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                     "overlay",
		Title:                    "Voicer",
		Hidden:                   runtime.GOOS == "windows",
		Width:                    380,
		Height:                   560,
		MinWidth:                 380,
		MaxWidth:                 380,
		MinHeight:                64,
		Frameless:                true,
		AlwaysOnTop:              true,
		DisableResize:            true,
		BackgroundType:           application.BackgroundTypeTransparent,
		BackgroundColour:         application.NewRGBA(0, 0, 0, 0),
		ContentProtectionEnabled: true,
		Windows:                  application.WindowsWindow{DisableFramelessWindowDecorations: true},
		Mac: application.MacWindow{
			// An NSPanel is the least intrusive overlay: it can float above
			// fullscreen calls without becoming the active application.
			WindowClass: application.MacWindowClassPanel,
			WindowLevel: application.MacWindowLevelFloating,
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary |
				application.MacWindowCollectionBehaviorStationary |
				application.MacWindowCollectionBehaviorIgnoresCycle,
			PanelPreferences: application.MacPanelPreferences{
				FloatingPanel:          true,
				NonActivating:          true,
				BecomesKeyOnlyIfNeeded: true,
			},
			InvisibleTitleBarHeight: 44,
			DisableShadow:           true,
		},
		URL: "/",
	})

	if runtime.GOOS == "windows" {
		overlay.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
			if app.Context().Err() == nil {
				app.Quit()
			}
		})
	}

	positionOverlay := func() {
		screen := app.Screen.GetPrimary()
		if screen == nil {
			return
		}
		const margin = 24
		x := screen.WorkArea.X + screen.WorkArea.Width - 380 - margin
		y := screen.WorkArea.Y + margin
		overlay.SetPosition(x, y)
	}
	positionOverlay()
	// The screen list may be populated slightly after startup.
	go func() {
		time.Sleep(500 * time.Millisecond)
		positionOverlay()
	}()

	showOverlay := func() {
		if !showProtected(overlay) {
			log.Print("voicer: capture exclusion unavailable, keeping overlay hidden")
			app.Dialog.Error().SetMessage("Windows не подтвердила защиту от захвата экрана. Панель скрыта. Нужна Windows 10 версии 2004 или новее.").Show()
		}
	}
	toggleOverlay := func() {
		if overlay.IsVisible() {
			overlay.Hide()
			return
		}
		showOverlay()
	}

	showSettings := func() {
		app.Event.Emit("ui:view", "settings")
		showOverlay()
	}

	// Menu bar tray.
	tray := app.SystemTray.New()
	// A template icon lets macOS tint the glyph for light and dark menu bars.
	if runtime.GOOS == "windows" {
		tray.SetIcon(trayIcon)
	} else {
		tray.SetTemplateIcon(trayIcon)
	}
	tray.SetTooltip("Voicer")
	trayMenu := app.Menu.New()
	trayMenu.Add("Показать / скрыть").OnClick(func(*application.Context) {
		toggleOverlay()
	})
	trayMenu.Add("Настройки").OnClick(func(*application.Context) {
		showSettings()
	})
	trayMenu.Add("Ответить").OnClick(func(*application.Context) {
		showOverlay()
		appService.Ask(services.AskInput{})
	})
	trayMenu.AddSeparator()
	trayMenu.Add("Выход").OnClick(func(*application.Context) {
		app.Quit()
	})
	tray.SetMenu(trayMenu)
	tray.OnClick(toggleOverlay)

	// Global shortcuts. Wails handles Carbon on macOS and RegisterHotKey on
	// Windows, so these keep working when the app is not focused.
	registerShortcut := func(accelerator string, callback func()) {
		if err := app.GlobalShortcut.Register(accelerator, callback); err != nil {
			log.Printf("voicer: cannot register shortcut %s: %v", accelerator, err)
		}
	}
	registerShortcut("CmdOrCtrl+Shift+H", toggleOverlay)
	registerShortcut("CmdOrCtrl+Shift+L", func() {
		appService.ToggleListening()
	})
	registerShortcut("CmdOrCtrl+Shift+A", func() {
		showOverlay()
		appService.Ask(services.AskInput{})
	})

	// Development helpers: start capture and/or ask a question from the
	// current transcript without touching the hotkeys, so the full pipeline can
	// be verified from a terminal.
	var initialShow sync.Once
	overlay.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		if runtime.GOOS == "windows" {
			initialShow.Do(func() {
				showOverlay()
				go func() {
					for {
						select {
						case <-app.Context().Done():
							return
						case <-relaunch:
							showOverlay()
						}
					}
				}()
			})
		}
		if os.Getenv("VOICER_AUTOSTART_LISTEN") == "1" {
			go appService.StartListening()
		}
		if raw := strings.TrimSpace(os.Getenv("VOICER_AUTOSTART_ASK")); raw != "" {
			delay := 5
			if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
				delay = seconds
			}
			question := strings.TrimSpace(os.Getenv("VOICER_AUTOSTART_QUESTION"))
			go func() {
				time.Sleep(time.Duration(delay) * time.Second)
				appService.Ask(services.AskInput{Question: question})
			}()
		}
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
