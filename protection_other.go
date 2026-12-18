//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func showProtected(window *application.WebviewWindow) bool {
	window.Show()
	return true
}
