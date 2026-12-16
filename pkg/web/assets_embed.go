package web

import "embed"

//go:embed static/*
var StaticFiles embed.FS

// ReadShellHTML returns the embedded browser UI HTML template.
func ReadShellHTML() (string, error) {
	b, err := StaticFiles.ReadFile("static/index.html")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ReadShellJS returns the embedded unified ES5 browser UI shell script.
func ReadShellJS() (string, error) {
	b, err := StaticFiles.ReadFile("static/if.js")
	if err != nil {
		return "", err
	}
	return string(b), nil
}
