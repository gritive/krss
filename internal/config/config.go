// Package config handles loading and validation of krss YAML configuration files.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"

	"gopkg.in/yaml.v3"
)

// templatePlaceholderRe matches {N} template placeholders (N a non-negative integer).
var templatePlaceholderRe = regexp.MustCompile(`\{(\d+)\}`)

// Publish holds the optional R2 upload configuration.
// Credentials are NOT stored here — they come from the R2_ACCESS_KEY_ID and
// R2_SECRET_ACCESS_KEY environment variables.
type Publish struct {
	AccountID string `yaml:"account_id"`
	Bucket    string `yaml:"bucket"`
}

// Config is the top-level configuration structure.
type Config struct {
	OutputDir string   `yaml:"output_dir"`
	StateDir  string   `yaml:"state_dir"`
	Publish   Publish  `yaml:"publish"`
	Sources   []Source `yaml:"sources"`
}

// FeedSpec holds channel-level metadata for a feed.
type FeedSpec struct {
	Title       string `yaml:"title"`
	Link        string `yaml:"link"`
	Description string `yaml:"description"`
}

// LinkSpec describes how to extract a URL from a scraped element.
// It supports two YAML forms:
//   - bare string: treated as {selector: "<string>"}
//   - mapping: {selector, attr, extract, template}
type LinkSpec struct {
	Selector string `yaml:"selector"`
	Attr     string `yaml:"attr"`
	Extract  string `yaml:"extract"`
	Template string `yaml:"template"`
}

// UnmarshalYAML implements yaml.Unmarshaler to allow link: to be either
// a bare string (selector shorthand) or a full mapping.
func (l *LinkSpec) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		l.Selector = node.Value
		return nil
	case yaml.MappingNode:
		// Use type alias to avoid infinite recursion.
		type linkSpecAlias LinkSpec
		var alias linkSpecAlias
		if err := node.Decode(&alias); err != nil {
			return err
		}
		*l = LinkSpec(alias)
		return nil
	default:
		return fmt.Errorf("link: expected string or mapping, got %v", node.Tag)
	}
}

// HTMLListSpec is the fetch specification for a single listing page scrape.
// It is used inline in html_list sources and as member_defaults / per-member
// overrides in composite sources.
type HTMLListSpec struct {
	URL        string    `yaml:"url"`
	Row        string    `yaml:"row"`
	Title      string    `yaml:"title"`
	Date       string    `yaml:"date"`
	DateFormat string    `yaml:"date_format"`
	Link       *LinkSpec `yaml:"link"`
	MaxPages   int       `yaml:"max_pages"`
	MinItems   int       `yaml:"min_items"`
}

// Source represents one RSS output feed, which may be backed by a single
// listing page (html_list) or multiple pages merged together (composite).
type Source struct {
	Name           string   `yaml:"name"`
	Feed           FeedSpec `yaml:"feed"`
	Type           string   `yaml:"type"`
	HTMLListSpec   `yaml:",inline"`
	MemberDefaults *HTMLListSpec  `yaml:"member_defaults"`
	Members        []HTMLListSpec `yaml:"members"`
}

// MemberSpec returns the effective HTMLListSpec for the member at index i in a
// composite source. The member's own non-zero fields override member_defaults.
// Panics if i is out of range.
func (s *Source) MemberSpec(i int) HTMLListSpec {
	member := s.Members[i]
	defaults := HTMLListSpec{}
	if s.MemberDefaults != nil {
		defaults = *s.MemberDefaults
	}

	result := defaults

	// Override with non-zero member fields.
	if member.URL != "" {
		result.URL = member.URL
	}
	if member.Row != "" {
		result.Row = member.Row
	}
	if member.Title != "" {
		result.Title = member.Title
	}
	if member.Date != "" {
		result.Date = member.Date
	}
	if member.DateFormat != "" {
		result.DateFormat = member.DateFormat
	}
	// member.Link, if present, replaces the whole default link. Clone the
	// chosen LinkSpec so normalizeSpec never mutates the shared member_defaults
	// or member structs.
	if member.Link != nil {
		clone := *member.Link
		result.Link = &clone
	} else if result.Link != nil {
		clone := *result.Link
		result.Link = &clone
	}
	// MaxPages/MinItems use zero-as-sentinel: 0 in a member means "use the
	// default". They are not pre-defaulted on member_defaults or members;
	// normalizeSpec clamps the merged result below. This makes the merge work
	// the same whether or not a member_defaults block is present.
	if member.MaxPages != 0 {
		result.MaxPages = member.MaxPages
	}
	if member.MinItems != 0 {
		result.MinItems = member.MinItems
	}

	normalizeSpec(&result)
	return result
}

// normalizeSpec clamps an HTMLListSpec to its defaults. Safe to call post-merge:
// 0 pages / 0 min-items are never meaningful, and an empty link attr always
// means "href". It mutates spec.Link in place — callers that share the LinkSpec
// pointer must clone it first.
func normalizeSpec(spec *HTMLListSpec) {
	if spec.MaxPages < 1 {
		spec.MaxPages = 1
	}
	if spec.MinItems < 1 {
		spec.MinItems = 1
	}
	if spec.Link != nil && spec.Link.Attr == "" {
		spec.Link.Attr = "href"
	}
}

// Load reads a YAML config file at path and parses it via Parse, wrapping any
// error with the file path for context.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %q: %w", path, err)
	}
	cfg, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("config %q: %w", path, err)
	}
	return cfg, nil
}

// Parse parses YAML config bytes, applies defaults, and validates the result.
// Unknown YAML keys are rejected. It returns the parsed *Config or an error.
func Parse(data []byte) (*Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}

	applyDefaults(&cfg)

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid: %w", err)
	}

	return &cfg, nil
}

// applyDefaults fills in default values after parsing, before validation.
//
// For html_list sources the inline fetch spec is normalized in place. For
// composite sources the raw member_defaults and members are left untouched —
// MemberSpec normalizes each effective spec post-merge, so a missing
// member_defaults block is fine.
func applyDefaults(cfg *Config) {
	for i := range cfg.Sources {
		src := &cfg.Sources[i]
		if src.Type == "html_list" {
			normalizeSpec(&src.HTMLListSpec)
		}
	}
}

// Validate checks the configuration for required fields and consistency.
// It collects all errors and returns them joined.
func (cfg *Config) Validate() error {
	var errs []error

	// Top-level fields.
	if cfg.OutputDir == "" {
		errs = append(errs, errors.New(`"output_dir" is required`))
	}
	if cfg.StateDir == "" {
		errs = append(errs, errors.New(`"state_dir" is required`))
	}
	if len(cfg.Sources) == 0 {
		errs = append(errs, errors.New(`"sources" must not be empty`))
	}

	// publish: block is optional — but if either field is set, both must be set.
	if cfg.Publish.AccountID != "" || cfg.Publish.Bucket != "" {
		if cfg.Publish.AccountID == "" {
			errs = append(errs, errors.New("publish: account_id and bucket must both be set (account_id is missing)"))
		} else if cfg.Publish.Bucket == "" {
			errs = append(errs, errors.New("publish: account_id and bucket must both be set (bucket is missing)"))
		}
	}

	// Per-source validation.
	seen := make(map[string]int) // name → first index
	for i, src := range cfg.Sources {
		srcErrs := validateSource(i, src, seen)
		errs = append(errs, srcErrs...)
	}

	return errors.Join(errs...)
}

// validateSource validates a single source and returns all errors found.
func validateSource(i int, src Source, seen map[string]int) []error {
	var errs []error

	if src.Name == "" {
		errs = append(errs, fmt.Errorf("source[%d]: name is required", i))
	} else if prev, dup := seen[src.Name]; dup {
		errs = append(errs, fmt.Errorf("source[%d]: duplicate name %q (first occurrence at index %d)", i, src.Name, prev))
	} else {
		seen[src.Name] = i
	}

	if src.Type != "html_list" && src.Type != "composite" {
		errs = append(errs, fmt.Errorf("source %q: type must be \"html_list\" or \"composite\", got %q", src.Name, src.Type))
	}

	if src.Feed.Title == "" {
		errs = append(errs, fmt.Errorf("source %q: feed.title is required", src.Name))
	}

	switch src.Type {
	case "html_list":
		if len(src.Members) > 0 || src.MemberDefaults != nil {
			errs = append(errs, fmt.Errorf("source %q: html_list type does not use members/member_defaults", src.Name))
		}
		errs = append(errs, validateHTMLListSpec(src.Name, "", src.HTMLListSpec)...)
	case "composite":
		if inlineHTMLListSpecSet(src.HTMLListSpec) {
			errs = append(errs, fmt.Errorf("source %q: composite type does not use top-level url/row/title/date/date_format/link/max_pages/min_items — put them under members or member_defaults", src.Name))
		}
		if len(src.Members) == 0 {
			errs = append(errs, fmt.Errorf("source %q: composite must have at least one member", src.Name))
		}
		if src.MemberDefaults != nil {
			// Validate link spec in member_defaults independently.
			if src.MemberDefaults.Link != nil {
				errs = append(errs, validateLinkSpec(src.Name, "member_defaults", src.MemberDefaults.Link)...)
			}
		}
		// Validate each member's effective (merged + normalized) spec.
		for j := range src.Members {
			merged := src.MemberSpec(j)
			prefix := fmt.Sprintf("member[%d]", j)
			errs = append(errs, validateHTMLListSpec(src.Name, prefix, merged)...)
		}
	}

	return errs
}

// inlineHTMLListSpecSet reports whether any field of an HTMLListSpec embedded
// inline in a Source was set. Used to detect fetch-spec fields written under a
// composite source, where they would be silently ignored.
func inlineHTMLListSpecSet(spec HTMLListSpec) bool {
	return spec.URL != "" || spec.Row != "" || spec.Title != "" ||
		spec.Date != "" || spec.DateFormat != "" || spec.Link != nil ||
		spec.MaxPages != 0 || spec.MinItems != 0
}

// validateHTMLListSpec validates the required fields of an HTMLListSpec.
// prefix is used in error messages (e.g. "member[0]" or "").
func validateHTMLListSpec(srcName, prefix string, spec HTMLListSpec) []error {
	var errs []error
	fieldPrefix := ""
	if prefix != "" {
		fieldPrefix = prefix + ": "
	}

	if spec.URL == "" {
		errs = append(errs, fmt.Errorf("source %q: %s\"url\" is required", srcName, fieldPrefix))
	}
	if spec.Row == "" {
		errs = append(errs, fmt.Errorf("source %q: %s\"row\" is required", srcName, fieldPrefix))
	}
	if spec.Title == "" {
		errs = append(errs, fmt.Errorf("source %q: %s\"title\" is required", srcName, fieldPrefix))
	}
	if spec.Date != "" && spec.DateFormat == "" {
		errs = append(errs, fmt.Errorf("source %q: %s\"date\" is set but \"date_format\" is missing", srcName, fieldPrefix))
	}
	if spec.Link != nil {
		errs = append(errs, validateLinkSpec(srcName, prefix, spec.Link)...)
	}

	return errs
}

// validateLinkSpec validates paired extract/template fields on a link spec.
func validateLinkSpec(srcName, prefix string, link *LinkSpec) []error {
	var errs []error
	fieldPrefix := ""
	if prefix != "" {
		fieldPrefix = prefix + ": "
	}

	if (link.Extract != "") != (link.Template != "") {
		if link.Extract != "" {
			errs = append(errs, fmt.Errorf("source %q: %slink \"extract\" is set but \"template\" is missing", srcName, fieldPrefix))
		} else {
			errs = append(errs, fmt.Errorf("source %q: %slink \"template\" is set but \"extract\" is missing", srcName, fieldPrefix))
		}
	}

	// Fix #4: validate that the extract regexp compiles and that {N} placeholders
	// in the template are within the capture-group range.
	if link.Extract != "" {
		re, err := regexp.Compile(link.Extract)
		if err != nil {
			errs = append(errs, fmt.Errorf("source %q: %slink \"extract\" regexp %q does not compile: %w", srcName, fieldPrefix, link.Extract, err))
			// Can't check placeholder bounds without a compiled regexp.
			return errs
		}

		if link.Template != "" {
			numGroups := re.NumSubexp()
			for _, m := range templatePlaceholderRe.FindAllStringSubmatch(link.Template, -1) {
				n, _ := strconv.Atoi(m[1])
				if n < 1 || n > numGroups {
					errs = append(errs, fmt.Errorf(
						"source %q: %slink template references {%d} but the extract pattern has only %d capture group(s)",
						srcName, fieldPrefix, n, numGroups,
					))
				}
			}
		}
	}

	return errs
}
