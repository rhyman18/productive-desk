package adbdeviceactions

import (
	"net/http"

	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

// Store runs an action on a device; the serial must belong to a device in the last adb snapshot.
func Store(r *web.Request) *web.Response {
	adb := services.From(r).ADB
	serial := r.PathValue("serial")
	var err error
	switch r.PathValue("action") {
	case "mirror":
		err = adb.Mirror(serial)
	case "reconnect":
		err = adb.Reconnect(r, serial)
	case "logcat":
		err = adb.Logcat(r, serial)
	default:
		return api.Fail(r, api.Error{Status: http.StatusNotFound, Msg: "unknown action"})
	}
	if err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
