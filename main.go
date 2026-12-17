package main

import (
	"log"

	"github.com/egoist/mygo"

	"skate/internal/app"
)

func main() {
	core := app.NewCore("")
	mygo.Bind(app.NewAppService(core))
	mygo.Bind(app.NewSettingsService(core))
	mygo.Bind(app.NewNodesService(core))
	mygo.Bind(app.NewRuntimeService(core))
	mygo.Bind(app.NewProbeService(core))
	mygo.Bind(app.NewStrategiesService(core))
	mygo.Bind(app.NewRuleTestService(core))

	mygo.App.WhenReady(func() {
		dataDir, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Fatalf("resolve data dir: %v", err)
		}
		core.SetDataDir(dataDir)
		if err := core.Open(); err != nil {
			log.Printf("open store: %v", err)
		}
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { core.Close() })

		mygo.NewWindow(mygo.WindowOptions{
			Title:           "skate",
			Width:           1080,
			Height:          720,
			MinWidth:        840,
			MinHeight:       560,
			BackgroundColor: "light-dark(#f5f6f8, #0e1014)",
			StateKey:        "main",
			URL:             "/",
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
