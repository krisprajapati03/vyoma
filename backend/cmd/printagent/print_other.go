//go:build !windows

package main

import "errors"

// Installed-printer printing is Windows only. On other systems use a network printer (tcp://ip:9100).
func listPrinters() ([]string, error) { return []string{}, nil }

func printSpooler(name string, data []byte) error {
	return errors.New("printing to an installed printer works on Windows only, use tcp://ip:9100 here")
}
