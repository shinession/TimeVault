package main

// The icon and the version information of timevault.exe are the resource file rsrc_windows_amd64.syso, which "go build"
// links in by itself. "go generate ./cmd/timevault-server" rebuilds it from winres/: the icon is the logo of the pages
// (web/assets/img/logo.svg) drawn at 16 to 256 pixels. The tool is started with "go run" at a fixed version and is not a
// dependency of go.mod. winres/winres.json names the version too, so it is raised with the version of main.go.
//
//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64
