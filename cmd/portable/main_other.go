//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "This portable launcher only supports Windows x64. Build it on the development host with GOOS=windows GOARCH=amd64.")
	os.Exit(1)
}
