package backends

import (
	"fmt"
	"strings"
)

// NativeExecutable accepts an executable path, not a shell command. Arguments
// belong in args. One enclosing quote pair permits Windows paths with spaces;
// backslashes are literal and are never interpreted as shell escapes.
func NativeExecutable(command string) (string, error) {
	command = strings.TrimSpace(command)
	if len(command) >= 2 && (command[0] == '"' || command[0] == '\'') {
		quote := command[0]
		if command[len(command)-1] != quote {
			return "", fmt.Errorf("invalid executable quoting")
		}
		command = command[1 : len(command)-1]
		if strings.ContainsRune(command, rune(quote)) {
			return "", fmt.Errorf("command must name one executable; use args separately")
		}
	}
	if command == "" || strings.ContainsAny(command, "\x00\r\n\"") {
		return "", fmt.Errorf("invalid executable path")
	}
	return command, nil
}
