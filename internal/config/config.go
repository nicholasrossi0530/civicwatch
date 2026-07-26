// Package config loads the civicwatch JSON config file.
package config

import (
	"encoding/json"
	"fmt"
	"os"
)

type Source struct {
	Kind string `json:"kind"` // only "municode" in v0.1
	CID  string `json:"cid"`
	PPID string `json:"ppid"` // the all-meetings publish page id
}

type Ntfy struct {
	Server string `json:"server"`
	Topic  string `json:"topic"`
}

type SMTP struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	From string `json:"from"`
	To   string `json:"to"`
}

type Config struct {
	DBPath   string   `json:"db_path"`
	Source   Source   `json:"source"`
	Keywords []string `json:"keywords"`
	Ntfy     Ntfy     `json:"ntfy"`
	SMTP     SMTP     `json:"smtp"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if c.DBPath == "" {
		c.DBPath = "data/civicwatch.db"
	}
	if c.Source.Kind == "" {
		c.Source.Kind = "municode"
	}
	if c.Ntfy.Server == "" {
		c.Ntfy.Server = "https://ntfy.sh"
	}
	return &c, nil
}
