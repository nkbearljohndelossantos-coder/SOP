package web

import "embed"

//go:embed templates/* static/* static/css/* static/js/* static/img/* static/vendor/*
var Assets embed.FS
