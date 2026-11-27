package config

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// LoadConfig loads configuration with the following precedence:
// 1. Hardcoded defaults
// 2. .env file
// 3. Config file (with env var expansion)
// 4. LLAMACTL_* environment variable overrides
func LoadConfig(configPath string) (AppConfig, error) {
	// 1. Start with defaults
	defaultDataDir := getDefaultDataDir()
	cfg := getDefaultConfig(defaultDataDir)

	cfg.ConfigPath = configPath
	if configPath == "" {
		for _, path := range getDefaultConfigLocations() {
			if info, e := os.Stat(path); e == nil && info.Mode().IsRegular() {
				cfg.ConfigPath = path
				break
			}
		}
	}
	if cfg.ConfigPath != "" {
		cfg.ConfigPath, _ = filepath.Abs(cfg.ConfigPath)
	}

	// 2. Load .env file
	loadDotEnv(configPath)

	// 3. Load from config file with env var expansion
	data, err := readConfigFile(configPath)
	if err != nil {
		return cfg, err
	}
	if data != nil {
		data = expandEnvVars(data)
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return AppConfig{}, fmt.Errorf("invalid software configuration")
		}
	}

	// If local node is not defined in nodes, add it with default config
	if _, ok := cfg.Nodes[cfg.LocalNode]; !ok {
		cfg.Nodes[cfg.LocalNode] = NodeConfig{}
	}

	// 4. Override with environment variables
	loadEnvVars(&cfg)

	if cfg.Auth.OIDC.Enabled() && !cfg.Auth.RequireManagementAuth {
		log.Printf("Warning: auth.oidc is enabled but require_management_auth is false; " +
			"management endpoints stay unauthenticated and OIDC login only adds session support.")
	}

	// Set default directories if not specified
	if cfg.Instances.LogsDir == "" {
		cfg.Instances.LogsDir = filepath.Join(cfg.DataDir, "logs")
	}
	if cfg.Instances.InstancesDir == "" {
		cfg.Instances.InstancesDir = filepath.Join(cfg.DataDir, "instances")
	}
	if cfg.Database.Path == "" {
		cfg.Database.Path = filepath.Join(cfg.DataDir, "llamactl.db")
	}

	// Validate port range
	if cfg.Instances.PortRange[0] <= 0 || cfg.Instances.PortRange[1] <= 0 || cfg.Instances.PortRange[0] >= cfg.Instances.PortRange[1] {
		return AppConfig{}, fmt.Errorf("invalid port range: %v", cfg.Instances.PortRange)
	}

	if err := cfg.GPU.Validate(); err != nil {
		return AppConfig{}, err
	}
	return cfg, nil
}

// readConfigFile attempts to read config from file with fallback locations.
// Returns nil data if no config file is found (not an error).
func readConfigFile(configPath string) ([]byte, error) {
	var configLocations []string

	if configPath != "" {
		data, err := os.ReadFile(configPath)
		if err != nil {
			return nil, fmt.Errorf("selected software configuration unavailable")
		}
		return data, nil
	} else {
		configLocations = getDefaultConfigLocations()
	}

	for _, path := range configLocations {
		if data, err := os.ReadFile(path); err == nil {
			log.Printf("Read config at %s", path)
			return data, nil
		}
	}

	return nil, nil
}

// SanitizedCopy returns a copy of the AppConfig with sensitive information removed
func (cfg *AppConfig) SanitizedCopy() (AppConfig, error) {
	// Public UI defaults only. Never serialize the whole config then redact: raw
	// argv, environments, headers, URLs and future settings may contain secrets.
	publicBackend := func(b BackendSettings) BackendSettings {
		out := BackendSettings{Command: b.Command}
		if b.Docker != nil {
			out.Docker = &DockerSettings{Enabled: b.Docker.Enabled, Image: b.Docker.Image}
		}
		return out
	}
	out := AppConfig{Version: cfg.Version, CommitHash: cfg.CommitHash, BuildTime: cfg.BuildTime, LocalNode: cfg.LocalNode}
	out.Auth.RequireManagementAuth = cfg.Auth.RequireManagementAuth
	out.Auth.RequireInferenceAuth = cfg.Auth.RequireInferenceAuth
	out.Backends = BackendConfig{LlamaCpp: publicBackend(cfg.Backends.LlamaCpp), VLLM: publicBackend(cfg.Backends.VLLM), MLX: publicBackend(cfg.Backends.MLX), Custom: map[string]BackendSettings{}}
	for name, b := range cfg.Backends.Custom {
		out.Backends.Custom[name] = publicBackend(b)
	}
	out.Instances = InstancesConfig{PortRange: cfg.Instances.PortRange, MaxInstances: cfg.Instances.MaxInstances, MaxRunningInstances: cfg.Instances.MaxRunningInstances, DefaultIdleTimeout: cfg.Instances.DefaultIdleTimeout, DefaultAutoRestart: cfg.Instances.DefaultAutoRestart, DefaultMaxRestarts: cfg.Instances.DefaultMaxRestarts, DefaultRestartDelay: cfg.Instances.DefaultRestartDelay, DefaultOnDemandStart: cfg.Instances.DefaultOnDemandStart}
	return out, nil
}
