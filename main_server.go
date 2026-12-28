//go:build skate_server

package main

import (
	"os"
)

// The web host build excludes the mygo desktop shell so the Linux binary is
// fully static (no libc/libdl dependency) and can run on musl/OpenWrt routers.
func main() {
	if handleKernelHelperModes() {
		return
	}
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}
	runServer(args)
}
