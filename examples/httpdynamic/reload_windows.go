package main

import "os"

// notifyReload does nothing: Windows has no SIGUSR1, so the data file is only
// read at startup.
func notifyReload(c chan os.Signal) string {
	return ""
}
