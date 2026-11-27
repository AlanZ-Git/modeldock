package main

import (
	"path/filepath"
	"strings"
)

func childEnvironment(parent []string, root, key string) []string {
	env := []string{}
	systemRoot := "C:\\Windows"
	for _, v := range parent {
		name, _, _ := strings.Cut(v, "=")
		upper := strings.ToUpper(name)
		if upper == "SYSTEMROOT" {
			_, systemRoot, _ = strings.Cut(v, "=")
		}
		if strings.HasPrefix(upper, "LLAMA") || strings.HasPrefix(upper, "GGML") || strings.HasPrefix(upper, "CUDA") || upper == "PROGRAMDATA" || upper == "PATH" || upper == "HOME" || upper == "USERPROFILE" || upper == "APPDATA" || upper == "LOCALAPPDATA" || upper == "XDG_CONFIG_HOME" || upper == "XDG_DATA_HOME" {
			continue
		}
		env = append(env, v)
	}
	home := filepath.Join(root, "state", "daily", "home")
	return append(env, "PATH="+filepath.Join(systemRoot, "System32")+";"+systemRoot, "PROGRAMDATA="+home, "HOME="+home, "USERPROFILE="+home, "APPDATA="+home, "LOCALAPPDATA="+home, "XDG_CONFIG_HOME="+home, "XDG_DATA_HOME="+home, "LLAMACTL_CONFIG_PATH="+filepath.Join(root, "daily", "config.json"), "LLAMACTL_MANAGEMENT_KEYS="+key)
}
