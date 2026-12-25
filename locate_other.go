//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func steamRoots() []string {
	h, _ := os.UserHomeDir()
	return []string{filepath.Join(h, ".steam", "steam"), filepath.Join(h, ".local", "share", "Steam")}
}
func extraDirs() []string         { return nil }
func drives() []string            { return []string{"/"} }
func openWindow(url string) error { return exec.Command("xdg-open", url).Start() }
func showFolder(p string) error   { return exec.Command("xdg-open", p).Start() }
func alert(msg string)            { fmt.Fprintln(os.Stderr, msg) }

func shadowCopies(dir string) []string { return nil }
func runningGames() []running          { return nil }

func iconsChanged(string) {}

func onlyOne() (<-chan struct{}, bool) { return nil, true }
