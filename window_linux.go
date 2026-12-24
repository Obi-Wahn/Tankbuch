package main

import (
	"fmt"
	"os"
	"os/exec"
)

// openWindow nutzt den App-Modus eines Chromium-Browsers, sonst den Standardbrowser.
func openWindow(url string) error {
	for _, b := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
		if p, err := exec.LookPath(b); err == nil {
			if start(p, "--app="+url, "--window-size=1200,900") == nil {
				return nil
			}
		}
	}
	return start("xdg-open", url)
}

func start(name string, args ...string) error {
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "Tankbuch:", err)
	os.Exit(1)
}
