// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

//go:build go1.18
// +build go1.18

package config_test

import (
	"testing"

	"github.com/myriplane/config/conftools"
	"github.com/stretchr/testify/require"
)

// A sample struct to receive our parsed config
type MyConfig struct {
	Foo   string  `yaml:"foo"`
	Bar   bool    `yaml:"bar"`
	Baz   int     `yaml:"baz"`
	Other float64 `yaml:"other"`
	Misc  any     `yaml:"misc"` // Using `any` to test auto-detection
	Nest  struct {
		Enabled bool   `yaml:"enabled"`
		Name    string `yaml:"name"`
	} `yaml:"nest"`
}

func TestForcedTypes(t *testing.T) {
	// We set up a YAML that uses forced types for `bar`, `baz`, `other`
	// and auto-detection for `misc`.
	yamlData := `
foo: "Hello, {{user}}!"
bar: "{{bool:boolval}}"
baz: "{{int:intval}}"
other: "{{float:myfloat}}"
misc: "123"   # This will auto-detect as int
nest:
  enabled: "true"
  name: "nested {{lastname}}"
`

	// This is our final config struct we want to fill
	var cfg MyConfig

	// Our substitution map
	subs := map[string]string{
		"user":     "Alice",
		"boolval":  "true",
		"intval":   "42",
		"myfloat":  "3.14159",
		"lastname": "Smith",
	}

	err := conftools.ParseYAMLAndSubstByNode([]byte(yamlData), &cfg, subs /*strict=*/, false)
	require.NoError(t, err, "ParseYAMLAndSubstByNode should succeed")

	// Validate results
	require.Equal(t, "Hello, Alice!", cfg.Foo)
	require.Equal(t, true, cfg.Bar)      // forced bool
	require.Equal(t, 42, cfg.Baz)        // forced int
	require.Equal(t, 3.14159, cfg.Other) // forced float

	// "123" was auto-detected => int
	switch v := cfg.Misc.(type) {
	case int:
		require.Equal(t, 123, v)
	default:
		t.Fatalf("expected cfg.Misc to be int=123, but got type %T with value %v", v, v)
	}

	// nested checks
	require.True(t, cfg.Nest.Enabled, "nest.enabled should be a bool (true)")
	require.Equal(t, "nested Smith", cfg.Nest.Name)
}

func TestPlainStrings(t *testing.T) {
	// No forced type patterns
	yamlData := `
name: "Hello, {{user}}!"
description: "this is plain text"
`

	type SimpleCfg struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}

	var cfg SimpleCfg
	subs := map[string]string{"user": "Bob"}
	err := conftools.ParseYAMLAndSubstByNode([]byte(yamlData), &cfg, subs, false)
	require.NoError(t, err)

	require.Equal(t, "Hello, Bob!", cfg.Name)
	require.Equal(t, "this is plain text", cfg.Description)
}

func TestAutoDetection(t *testing.T) {
	// We'll intentionally not use forced types
	// so detectTag logic should parse bar as bool, baz as int, pi as float
	yamlData := `
bar: "true"
baz: "1001"
pi: "3.14"
name: "keeps as a string"
`

	type AutoCfg struct {
		Bar  bool    `yaml:"bar"`
		Baz  int     `yaml:"baz"`
		Pi   float64 `yaml:"pi"`
		Name string  `yaml:"name"`
	}

	var cfg AutoCfg
	err := conftools.ParseYAMLAndSubstByNode([]byte(yamlData), &cfg, nil, false)
	require.NoError(t, err)

	require.Equal(t, true, cfg.Bar)
	require.Equal(t, 1001, cfg.Baz)
	require.Equal(t, 3.14, cfg.Pi)
	require.Equal(t, "keeps as a string", cfg.Name)
}

func TestInvalidForcedValue(t *testing.T) {
	// We force "int" on a variable that ends up being non-numeric
	yamlData := `
bad: "{{int:wrongval}}"
ok: "{{bool:rightval}}"
`
	type BadCfg struct {
		Bad int  `yaml:"bad"`
		Ok  bool `yaml:"ok"`
	}

	var cfg BadCfg
	subs := map[string]string{
		"wrongval": "not_an_integer",
		"rightval": "true",
	}
	err := conftools.ParseYAMLAndSubstByNode([]byte(yamlData), &cfg, subs, false)
	require.Error(t, err)

	// Because forced parse for "bad" fails, it should fallback to string in the yaml.Node,
	// and then the final decode => default value 0 for int (since "not_an_integer" won't parse).
	// Actually, yaml library might produce an error or zero, depending on how it handles
	// the mismatch. Let's see what we expect:
	//
	// By default, if the node is "!!str" but the struct field is int, the library
	// might attempt conversion. Typically it fails with an error like:
	// "yaml: unmarshal errors: line x: cannot unmarshal !!str `not_an_...` into int"
	//
	// So we can check if there's an error or if it defaulted to 0.
	//
	// However, we said "no error" above. So let's see how we handle it:
	// The fallback sets node.Tag = "!!str". Then at decode time, the YAML library tries to parse
	// a string into an int field => that typically *does* produce an error.
	//
	// If that is the desired behavior, we can require.Error. Otherwise, if we want to ignore
	// that mismatch, we'd forcibly store it in an "any" or string field.
	//
	// For demonstration, let's see if an error occurred:
	if cfg.Bad != 0 {
		t.Errorf("Expected `bad` to fail parsing and remain 0, but got %d", cfg.Bad)
	}
	require.Equal(t, true, cfg.Ok)
}

func TestMixedContent(t *testing.T) {
	// Tests a mixture of forced types, partial placeholders, and normal text
	yamlData := `
info: "Something {{bool:isCool}} something else"
list:
  - "Hello, {{user}}"
  - "99"
  - "{{float:piValue}}"
`

	type MixedCfg struct {
		Info string `yaml:"info"`
		List []any  `yaml:"list"`
	}

	subs := map[string]string{
		"isCool":  "true",
		"user":    "Eve",
		"piValue": "3.1415926535",
	}

	var cfg MixedCfg
	err := conftools.ParseYAMLAndSubstByNode([]byte(yamlData), &cfg, subs, false)
	require.NoError(t, err)

	// "info" contains partial placeholder => "Something true something else"
	require.Equal(t, "Something true something else", cfg.Info)

	require.Len(t, cfg.List, 3)
	require.Equal(t, "Hello, Eve", cfg.List[0]) // auto-detect => string
	switch v := cfg.List[1].(type) {
	case int:
		require.Equal(t, 99, v)
	default:
		t.Errorf("Expected '99' to auto-detect as int, but got %T", v)
	}

	// Third item is forced float
	switch v := cfg.List[2].(type) {
	case float64:
		require.Equal(t, 3.1415926535, v)
	default:
		t.Errorf("Expected third item to be float64, but got %T", v)
	}
}

func TestEdgeCases(t *testing.T) {
	// 1) No substitution
	yamlData := `literal: "this is just text"`
	var cfg map[string]any
	err := conftools.ParseYAMLAndSubstByNode([]byte(yamlData), &cfg, nil, false)
	require.NoError(t, err)
	require.Equal(t, "this is just text", cfg["literal"])

	// 2) Unexpected forced type => fallback to string
	yamlData2 := `
weird: "{{double:newvar}}"
`
	subs := map[string]string{"newvar": "1.4142"}
	cfg2 := map[string]any{}
	err = conftools.ParseYAMLAndSubstByNode([]byte(yamlData2), &cfg2, subs, false)
	require.NoError(t, err)
	// => fallback to "!!str" => decode as string
	require.Equal(t, 1.4142, cfg2["weird"])

	// 3) Partial forced pattern => doesn't match entire scalar
	yamlData3 := `
partial: "Look a partial: {{int:somevar}} plus text"
`
	cfg3 := map[string]any{}
	subs3 := map[string]string{"somevar": "123"}
	err = conftools.ParseYAMLAndSubstByNode([]byte(yamlData3), &cfg3, subs3, false)
	require.NoError(t, err)

	// => entire string becomes "Look a partial: 123 plus text"
	// => auto-detection won't parse the entire scalar as int because it's not purely numeric
	require.Equal(t, "Look a partial: 123 plus text", cfg3["partial"])
}

func TestStrictMode(t *testing.T) {
	// If we pass strict=true, then YAML library complains if we have extra fields
	yamlData := `
known: "value"
unknownField: "oops"
`
	type StrictCfg struct {
		Known string `yaml:"known"`
	}
	var cfg StrictCfg
	// Because "unknownField" doesn't match any struct field, we should expect an error
	err := conftools.ParseYAMLAndSubstByNode([]byte(yamlData), &cfg, nil, true /*strict*/)
	require.Error(t, err, "Strict mode should fail due to unknownField")
	require.Contains(t, err.Error(), "unknown field")
}
func TestManualRun(t *testing.T) {
	yamlData := `
foo: "Hello, {{user}}"
bar: "{{bool:boolval}}"
`
	var cfg map[string]any
	subs := map[string]string{"user": "Bob", "boolval": "true"}
	err := conftools.ParseYAMLAndSubstByNode([]byte(yamlData), &cfg, subs, false)
	require.NoError(t, err)

	t.Logf("Got config: %#v\n", cfg)
}
