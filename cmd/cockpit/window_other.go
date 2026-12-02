//go:build !windows

package main

// setupWindow shapes the console window on Windows; elsewhere the terminal app owns its window.
func setupWindow() {}
