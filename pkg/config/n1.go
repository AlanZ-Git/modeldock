package config

// N1 is locally administered. Paths and engine identity cannot be supplied by
// remote evaluation clients. Zero limits select finite engineering defaults.
// StrataModel binds an inventoried content manifest to a locally approved run
// configuration and native engine. Neither file can be selected by a remote caller.
type StrataModel struct {
	Config        string `yaml:"config" json:"config"`
	ConfigSHA256  string `yaml:"config_sha256" json:"config_sha256"`
	EngineSHA256  string `yaml:"engine_sha256" json:"engine_sha256"`
	ModelName     string `yaml:"model_name" json:"model_name"`
	EngineVersion string `yaml:"engine_version" json:"engine_version"`
}

type LLMFitConfig struct {
	Command string `yaml:"command"`
	SHA256  string `yaml:"sha256"`
}

type N1Config struct {
	StrataModels                   map[string]StrataModel `yaml:"strata_models"`
	LLMFit                         LLMFitConfig           `yaml:"llmfit"`
	Instance                       string                 `yaml:"instance"`
	Roots                          map[string]string      `yaml:"roots"`
	EngineIdentity                 string                 `yaml:"engine_identity"`
	FitCommand                     string                 `yaml:"fit_command"`
	FitSHA256                      string                 `yaml:"fit_sha256"`
	AdministratorReadOnlyPlacement bool                   `yaml:"administrator_read_only_placement"`
	MaxWallSeconds                 int                    `yaml:"max_wall_seconds"`
	MaxRequests                    int64                  `yaml:"max_requests"`
	MaxTokens                      int64                  `yaml:"max_tokens"`
	MaxBytes                       int64                  `yaml:"max_bytes"`
	MaxBodyBytes                   int64                  `yaml:"max_body_bytes"`
	DeliveryTTLSeconds             int                    `yaml:"delivery_ttl_seconds"`
	ServiceAbsoluteSeconds         int                    `yaml:"service_absolute_seconds"`
}
