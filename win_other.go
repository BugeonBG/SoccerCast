//go:build !windows

package main

import "os"

func alertBox(title, msg string)    {}
func findBrowser() string           { return os.Getenv("SOCCERCAST_BROWSER") }
func focusWindow(title string) bool { return false }
