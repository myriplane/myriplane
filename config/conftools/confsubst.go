// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package conftools

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/cbroglie/mustache"
	loglib "github.com/myriplane/log"
	"gopkg.in/yaml.v3"
)

var globalConfVars map[string]string

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("CONFIG", "Configuration subsystem")
}

func init() {
	globalConfVars = make(map[string]string)
}

func setupGlobalConfVars(version string) {
	exepath, _ := os.Executable()
	mydir := filepath.Dir(exepath)

	globalConfVars["myriplaneversion"] = version
	globalConfVars["myriplanedir"] = mydir
	// set all env vars in the map
	for _, e := range os.Environ() {
		pair := strings.SplitN(e, "=", 2)
		globalConfVars["env:"+pair[0]] = pair[1]
	}
}

// mirrors the value in config
// should never change during runtime
var Version string

func SetVersion(version string) {
	Version = version
}

// SubstConfVars merges globalConfVars and the local map, then uses mustache
// to replace placeholders like {{varname}} with their values.
func SubstConfVars(conf string, locals map[string]string) (ret string, err error) {
	if len(globalConfVars) == 0 {
		setupGlobalConfVars(Version)
	}
	// merge the two maps
	confmap := make(map[string]string)
	for k, v := range globalConfVars {
		confmap[k] = v
	}
	for k, v := range locals {
		confmap[k] = v
	}

	tmpl, err := mustache.ParseStringRaw(conf, true)
	if err != nil {
		return
	}

	ret, err = tmpl.Render(confmap)
	if err != nil {
		return
	}

	return
}

// ParseYAMLAndSubstByNode
// performs per-string substitutions (and tries to detect if
// the result is actually bool/int/float).  If the string
// matches the forced type pattern {{bool:var}} or {{int:var}}
// or {{float:var}}, then we skip auto-detection and use
// the forced type.
func ParseYAMLAndSubstByNode(data []byte, cfg interface{}, subs map[string]string, strict bool) error {

	// 1) Unmarshal into a root Node
	var root yaml.Node
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	// if strict {
	// 	decoder.KnownFields(true)
	// }
	if err := decoder.Decode(&root); err != nil && err != io.EOF {
		return fmt.Errorf("yaml decode error: %w", err)
	}

	// 2) Recursively walk all nodes, substituting string scalars
	substituteNode(&root, subs)

	// 3) Finally decode the modified node into the final struct
	if err := root.Decode(cfg); err != nil {
		return fmt.Errorf("decoding into struct failed: %w", err)
	}

	// 4) Validate that all fields in the struct are valid
	if strict {
		var temp map[string]interface{}
		if err := root.Decode(&temp); err != nil {
			return fmt.Errorf("failed to decode into temp map for validation: %w", err)
		}

		// Validate the fields
		if err := validateStructFields(cfg, temp); err != nil {
			return fmt.Errorf("strict validation failed: %w", err)
		}
	}

	return nil
}

// substituteNode walks a yaml.Node tree. Whenever it finds a ScalarNode
// tagged as !!str, it performs variable substitution.
//
// New feature: If the scalar EXACTLY matches {{TYPE:VAR}}, we skip auto
// detection and parse it as that forced TYPE. (TYPE can be "bool", "int", or "float")
func substituteNode(n *yaml.Node, subs map[string]string) {
	// Only apply substitution if it's a scalar of type !!str
	// any subsitution value will lok like {{bool:myvar}} or {{int:myvar}} or {{float:myvar}} or just {{myvar}} - so its a string
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" {
		forcedType, _, forcedMatch, updatedVal := parseForcedTypeAndReplace(n.Value)
		// // Perform the user-defined string substitution (on the entire node value)
		// substed, _ := SubstConfVars(n.Value, subs)

		// // Attempt to see if the ENTIRE substituted string matches
		// // a forced type pattern like {{bool:myvar}} or {{int:myvar}} or {{float:myvar}}
		// // We'll do a second substitution if needed.
		// forcedType, varName, forcedMatch := parseForcedType(substed)
		if forcedMatch {
			// "substed" is something like "{{bool:myvar}}"
			// Next, we do SubstConfVars on the actual varName again,
			// to get the final raw value.
			finalVal, _ := SubstConfVars(updatedVal, subs)

			switch forcedType {
			case "bool":
				// parse as bool
				if _, err := strconv.ParseBool(finalVal); err == nil {
					n.Tag = "!!bool"
					n.Value = finalVal
				} else {
					// If forced parse fails, treat as string
					n.Tag = "!!str"
					n.Value = finalVal
				}
			case "int":
				// parse as int
				if _, err := strconv.ParseInt(finalVal, 10, 64); err == nil {
					n.Tag = "!!int"
					n.Value = finalVal
				} else {
					// fallback to string
					n.Tag = "!!str"
					n.Value = finalVal
				}
			case "float":
				// parse as float
				if _, err := strconv.ParseFloat(finalVal, 64); err == nil {
					n.Tag = "!!float"
					n.Value = finalVal
				} else {
					// fallback to string
					n.Tag = "!!str"
					n.Value = finalVal
				}
			default:
				// unknown forced type? fallback
				n.Tag = "!!str"
				n.Value = finalVal
			}

		} else {
			substed, err := SubstConfVars(updatedVal, subs)
			if err != nil {
				log.Errorf("SubstConfVars failed: %v", err)
			}
			// Otherwise, do the normal approach: auto-detect type
			tag := detectTag(substed)
			n.Value = substed
			n.Tag = tag
		}
	}

	// Recurse into child nodes (mapping keys/values, sequence items, etc.)
	for _, child := range n.Content {
		substituteNode(child, subs)
	}
}

func parseForcedTypeAndReplace(in string) (forcedType, varName string, matched bool, out string) {
	// We'll use a regex like: ^\{\{(bool|int|float):([^}]+)\}\}$
	// This enforces that the entire scalar is exactly that pattern.
	re := regexp.MustCompile(`^\{\{(bool|int|float):([^}]+)\}\}$`)
	m := re.FindStringSubmatch(in)
	if len(m) == 3 {
		return m[1], m[2], true, fmt.Sprintf("{{%s}}", m[2])
	} else {
		// eliminiate any forced type patterns
		re := regexp.MustCompile(`{{[^:}]+:([^}]+)}}`)
		out = re.ReplaceAllString(in, "{{${1}}}")
	}
	return "", "", false, out
}

// detectTag returns the yaml type tag to use based on the string.
// If it parses as bool -> "!!bool", int -> "!!int", float -> "!!float",
// otherwise returns "!!str".
func detectTag(val string) string {
	// Check bool
	if _, err := strconv.ParseBool(val); err == nil {
		return "!!bool"
	}
	// Check int
	if _, err := strconv.ParseInt(val, 10, 64); err == nil {
		return "!!int"
	}
	// Check float
	if _, err := strconv.ParseFloat(val, 64); err == nil {
		return "!!float"
	}
	// Fallback: string
	return "!!str"
}

// validateStructFields checks that all keys in the map correspond to fields in the struct.
func validateStructFields(cfg interface{}, data map[string]interface{}) error {
	cfgType := reflect.TypeOf(cfg)
	if cfgType.Kind() == reflect.Ptr {
		cfgType = cfgType.Elem()
	}

	if cfgType.Kind() != reflect.Struct {
		return errors.New("cfg must be a struct")
	}

	validFields := make(map[string]bool)
	for i := 0; i < cfgType.NumField(); i++ {
		field := cfgType.Field(i)
		yamlTag := field.Tag.Get("yaml")
		if yamlTag != "" && yamlTag != "-" {
			validFields[yamlTag] = true
		} else {
			validFields[field.Name] = true
		}
	}

	for key := range data {
		if !validFields[key] {
			return fmt.Errorf("unknown field: %s", key)
		}
	}

	return nil
}

func SubstConfVarsForStrings(i interface{}, subs map[string]string) error {
	WalkAndProcessStrings(i, func(s string) string {
		v, err := SubstConfVars(s, subs)
		if err != nil {
			log.Errorf("Var substitution failed: %v (input value: %s)", err, s)
			return s
		}
		return v
	})
	return nil
}

// WalkAndProcessStrings recursively walks through any struct or pointer to a struct
// and applies a function to all string fields.
func WalkAndProcessStrings(i interface{}, fn func(string) string) {
	walkValue(reflect.ValueOf(i), fn)
}

func walkValue(val reflect.Value, fn func(string) string) {
	// Follow pointers to their underlying value
	for val.Kind() == reflect.Ptr {
		if val.IsNil() {
			return
		}
		val = val.Elem()
	}

	switch val.Kind() {
	case reflect.Struct:
		for i := 0; i < val.NumField(); i++ {
			field := val.Field(i)
			if !field.CanSet() {
				continue // Skip unexported fields
			}
			walkValue(field, fn)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < val.Len(); i++ {
			walkValue(val.Index(i), fn)
		}
	case reflect.String:
		if val.CanSet() {
			val.SetString(fn(val.String()))
		}
	}
}
