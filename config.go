package agent

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config is the top-level agent configuration file.
type Config struct {
	AI AIConfig `yaml:"ai"`
}

// AIConfig holds the model provider settings.
type AIConfig struct {
	Provider string `yaml:"provider"`
	BaseURL  string `yaml:"base_url"`
	APIKey   string `yaml:"api_key"`
	Model    string `yaml:"model"`
}

// LoadConfig reads a YAML config file and returns the parsed Config.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	return &cfg, nil
}

// ToModel returns a Model built from the AI config.
func (c *AIConfig) ToModel() Model {
	return Model{
		ID:        c.Model,
		Name:      c.Model,
		API:       "openai-completions",
		Provider:  c.Provider,
		BaseURL:   c.BaseURL,
		Reasoning: true,
	}
}

// StreamOptions returns stream options with the configured API key.
func (c *AIConfig) StreamOptions() *StreamOptions {
	return &StreamOptions{APIKey: c.APIKey}
}
