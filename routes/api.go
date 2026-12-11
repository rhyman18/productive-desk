package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/adbconnections"
	"app/handlers/adbdeviceactions"
	"app/handlers/adbservers"
	"app/handlers/apkinstalls"
	"app/handlers/applaunches"
	"app/handlers/donelaunches"
	"app/handlers/folderlaunches"
	"app/handlers/pomodoroactions"
	"app/handlers/projectlaunches"
	"app/handlers/scratchpad"
	"app/handlers/sshhosts"
	"app/handlers/sshlaunches"
	"app/handlers/state"
	"app/handlers/todaytasks"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/state", state.Show)
	route.Post("/pomodoro/{action}", pomodoroactions.Store)
	route.Post("/open/app/{id}", applaunches.Store)
	route.Post("/open/folder/{id}", folderlaunches.Store)
	route.Post("/open/project/{name}", projectlaunches.Store)
	route.Post("/open/done", donelaunches.Store)
	route.Post("/today/{op}", todaytasks.Store)
	route.Post("/adb/connect", adbconnections.Store)
	route.Post("/adb/start", adbservers.Store)
	route.Post("/adb/install", apkinstalls.Store)
	route.Post("/adb/{serial}/{action}", adbdeviceactions.Store)
	route.Get("/scratch", scratchpad.Show)
	route.Put("/scratch", scratchpad.Update)
	route.Post("/ssh/connect", sshhosts.Store)
	route.Post("/ssh/{id}/open", sshlaunches.Store)
	route.Delete("/ssh/{id}", sshhosts.Destroy)
}
