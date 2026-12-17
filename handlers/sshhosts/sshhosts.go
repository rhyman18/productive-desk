package sshhosts

import (
	"go.laravel.com/web"

	"app/internal/ssh"
	"app/services"
	"app/support/api"
)

// Store saves the host (or reuses a saved one with the same user, host and port) and opens it.
func Store(r *web.Request) *web.Response {
	var in ssh.Host
	if err := api.Decode(r, &in); err != nil {
		return api.Fail(r, err)
	}
	in.ID = ""
	host, err := services.From(r).SSH.Connect(r, in)
	if err != nil {
		return api.Fail(r, err)
	}
	return api.OK(host)
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if !api.SSHIDPattern.MatchString(id) {
		return api.Fail(r, api.BadRequest("invalid ssh id"))
	}
	if err := services.From(r).SSH.Remove(r, id); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
