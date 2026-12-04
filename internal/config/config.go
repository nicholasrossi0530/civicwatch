// Package config loads per-city JSON configs.
//
// Public city config lives in cities/<slug>.json (committed, no secrets).
// Personal values (ntfy topic, home address, alternate db path) go in
// cities/<slug>.local.json, which is gitignored and overlays the base.
// Scalars in the overlay replace the base; the watch lists (developments,
// addresses) are merged, so personal watch entries stay out of the repo.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type Source struct {
	Kind string `json:"kind"`           // municode, civicplus, or legistar
	CID  string `json:"cid,omitempty"`  // municode client id; legistar client
	PPID string `json:"ppid,omitempty"` // municode all-meetings publish page id
	URL  string `json:"url,omitempty"`  // civicplus site base URL
	Mode string `json:"mode,omitempty"` // legistar: "api" or "html"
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

// Watch is the alerting watch set. Keywords come from the top-level list;
// everything here is additive to it. Case numbers are watched
// automatically (every entities.kind='case').
type Watch struct {
	// Developments are watched project or subdivision names; a new item
	// mentioning one, or a decision on one, alerts.
	Developments []string `json:"developments,omitempty"`
	// Addresses are watched street addresses (exact-ish text match).
	Addresses []string `json:"addresses,omitempty"`
	// HomeAddress or HomeSubdivision anchor the near-home trigger
	// (rezoning, specific use permit, industrial items within HomeRadius).
	// Personal values; they belong in cities/<slug>.local.json.
	HomeAddress     string `json:"home_address,omitempty"`
	HomeSubdivision string `json:"home_subdivision,omitempty"`
	HomeRadius      string `json:"home_radius,omitempty"` // default 1mi
	// MoneyThreshold alerts on new money entities at or above it whose
	// context tag is in MoneyTags (default bond/CO and spend/contract).
	MoneyThreshold float64  `json:"money_threshold,omitempty"`
	MoneyTags      []string `json:"money_tags,omitempty"`
}

// Config describes one city. Boards and Cadence are informational for
// humans reading the config; the portal itself is authoritative for both.
type Config struct {
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Timezone    string   `json:"timezone"`
	DBPath      string   `json:"db_path"`
	Source      Source   `json:"source"`
	Swagit      string   `json:"swagit,omitempty"`
	Boards      []string `json:"boards,omitempty"`
	Cadence     string   `json:"cadence,omitempty"`
	Keywords    []string `json:"keywords"`
	Watch       Watch    `json:"watch,omitempty"`
	Ntfy        Ntfy     `json:"ntfy"`
	SMTP        SMTP     `json:"smtp"`
	HomeAddress string   `json:"home_address,omitempty"`
}

// ReportDir is where this city's generated reports go.
func (c *Config) ReportDir() string { return "reports/" + c.Slug }

func (c *Config) applyDefaults() error {
	if c.Slug == "" {
		return fmt.Errorf("config missing slug")
	}
	if c.Name == "" {
		words := strings.Fields(strings.ReplaceAll(c.Slug, "-", " "))
		for i, w := range words {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
		c.Name = strings.Join(words, " ")
	}
	if c.Timezone == "" {
		c.Timezone = "America/Chicago"
	}
	if c.DBPath == "" {
		c.DBPath = "data/" + c.Slug + ".db"
	}
	if c.Source.Kind == "" {
		c.Source.Kind = "municode"
	}
	if c.Ntfy.Server == "" {
		c.Ntfy.Server = "https://ntfy.sh"
	}
	return nil
}

func loadInto(c *Config, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

// CityPath returns the base config path for a slug.
func CityPath(slug string) string { return "cities/" + slug + ".json" }

// LoadCity loads cities/<slug>.json plus the optional
// cities/<slug>.local.json overlay.
func LoadCity(slug string) (*Config, error) {
	var c Config
	if err := loadInto(&c, CityPath(slug)); err != nil {
		return nil, err
	}
	if _, err := os.Stat("cities/" + slug + ".local.json"); err == nil {
		// List fields in the watch set are additive across the overlay, so
		// a personal development (a home subdivision) can live in the
		// gitignored local file without restating the public list.
		devs := append([]string(nil), c.Watch.Developments...)
		addrs := append([]string(nil), c.Watch.Addresses...)
		c.Watch.Developments, c.Watch.Addresses = nil, nil
		if err := loadInto(&c, "cities/"+slug+".local.json"); err != nil {
			return nil, err
		}
		c.Watch.Developments = union(devs, c.Watch.Developments)
		c.Watch.Addresses = union(addrs, c.Watch.Addresses)
	}
	if c.Slug == "" {
		c.Slug = slug
	}
	return &c, c.applyDefaults()
}

// union returns a followed by the entries of b not already in a,
// compared case-insensitively.
func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range append(append([]string(nil), a...), b...) {
		k := strings.ToLower(strings.TrimSpace(v))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, v)
	}
	return out
}

// Load reads one explicit config file (no overlay). Kept for -config and
// for the legacy single-city civicwatch.json, which predates slugs.
func Load(path string) (*Config, error) {
	var c Config
	if err := loadInto(&c, path); err != nil {
		return nil, err
	}
	if c.Slug == "" {
		// Legacy civicwatch.json was Manor-only and had no slug.
		c.Slug = "manor"
		if c.Name == "" {
			c.Name = "Manor"
		}
		if c.DBPath == "" {
			c.DBPath = "data/civicwatch.db"
		}
	}
	return &c, c.applyDefaults()
}
