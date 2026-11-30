//go:build !windows

package main

import (
	"os"
	"os/signal"
	"strconv"
	"syscall"
)

// notifyReload relays SIGUSR1 to c and returns the command that sends it.
func notifyReload(c chan os.Signal) string {
	signal.Notify(c, syscall.SIGUSR1)
	return "kill -SIGUSR1 " + strconv.Itoa(os.Getpid())
}
