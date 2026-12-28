package main

import (
	"log"
	"os"

	"skate/internal/kernelhost"
)

// handleKernelHelperModes dispatches the elevated kernel helper and Windows
// helper service modes before either host (desktop or web server) starts.
func handleKernelHelperModes() bool {
	if specPath, ok := kernelhost.HelperSpecPath(os.Args); ok {
		if err := kernelhost.Run(specPath); err != nil {
			log.Printf("kernel helper: %v", err)
			os.Exit(1)
		}
		return true
	}
	if handled, err := kernelhost.MaybeRunService(os.Args); handled {
		if err != nil {
			log.Printf("kernel service: %v", err)
			os.Exit(1)
		}
		return true
	}
	if handled, err := kernelhost.MaybeInstallService(os.Args); handled {
		if err != nil {
			log.Printf("install kernel service: %v", err)
			os.Exit(1)
		}
		return true
	}
	return false
}
