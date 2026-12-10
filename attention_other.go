//go:build !windows

package main

// Attention would draw the user to the window; it's done only on Windows.
func (a *App) Attention() {}
