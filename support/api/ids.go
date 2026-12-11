package api

import "regexp"

var IDPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
