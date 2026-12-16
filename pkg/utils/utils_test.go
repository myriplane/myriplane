// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"gopkg.in/yaml.v3"
)

// Add reference to our own package to use WithAppend directly
var _ = WithAppend

func TestRandomBytesNoTrailer(t *testing.T) {
	s, err := GenerateBase64RandomStringNoPadding(10)
	assert.NoError(t, err)
	fmt.Printf("GenerateBase64RandomStringNoTrailer = %s\n", s)
	assert.GreaterOrEqual(t, len(s), 9)
}
func TestURLPathAlt(t *testing.T) {
	s := "http://localhost:8080/a/b/c"
	h, p := GetURLHostPath(s)
	assert.Equal(t, "localhost:8080", h)
	assert.Equal(t, "/a/b/c", p)
}

func TestURLPathAlt2(t *testing.T) {
	s := "http://localhost:8080"
	h, p := GetURLHostPath(s)
	assert.Equal(t, "localhost:8080", h)
	assert.Equal(t, "", p)
}
func TestURLPathAlt3(t *testing.T) {
	s := "keep-alivealhost:8088/jobs/"
	h, p := GetURLHostPath(s)
	assert.Equal(t, "keep-alivealhost:8088", h)
	assert.Equal(t, "/jobs", p)
}
func TestURLPathAlt4(t *testing.T) {
	s := "keep-alivealhost:8088/"
	h, p := GetURLHostPath(s)
	assert.Equal(t, "keep-alivealhost:8088", h)
	assert.Equal(t, "", p)
}

type TestStructYAMLDocModify struct {
	Hello struct {
		World []struct {
			Name string `yaml:"name"`
			Info struct {
				Data1 int    `yaml:"data1"`
				Data2 int    `yaml:"data2"`
				Data3 string `yaml:"data3"`
				Data4 struct {
					Innerdat string `yaml:"innerdat"`
				} `yaml:"data4"`
			} `yaml:"info"`
		} `yaml:"world"`
	} `yaml:"hello"`
}

type TestStructYAMLDocModify2 struct {
	Hello2 struct {
		World []struct {
			Name string `yaml:"name"`
			Info struct {
				Data1 int    `yaml:"data1"`
				Data2 int    `yaml:"data2"`
				Data3 string `yaml:"data3"`
				Data4 struct {
					Innerdat string `yaml:"innerdat"`
				} `yaml:"data4"`
			} `yaml:"info"`
		} `yaml:"world"`
	} `yaml:"hello2"`
}

func TestYAMLDocModify(t *testing.T) {
	var doc yaml.Node

	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
`

	var path = []string{"hello", "world", "1", "info", "data3"}
	err := yaml.Unmarshal([]byte(inputString), &doc)
	if err != nil {
		t.Errorf("error parsing input string: %s", err.Error())
		return
	}

	newVal := yaml.Node{
		//		Tag:   "data3",
		Kind:  yaml.ScalarNode,
		Value: "test2",
	}

	err = setYamlNode(&doc, path, &newVal, WithAppend(true))

	if err != nil {
		t.Errorf("error setting value in input string: %s", err.Error())
		return
	}

	dat, err := yaml.Marshal(&doc)
	if err != nil {
		t.Errorf("error marshalling yaml: %s", err.Error())
		return
	}

	outputString := string(dat)

	fmt.Printf("outputString: %s\n", outputString)
	// Use the outputString as needed
	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(outputString), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling yaml: %s", err.Error())
		return
	}
	assert.Equal(t, "test2", testStruct.Hello.World[1].Info.Data3)
}

func TestYAMLDocModify2(t *testing.T) {
	var doc yaml.Node

	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
`

	var path = []string{"hello", "world", "1", "info", "data2"}
	err := yaml.Unmarshal([]byte(inputString), &doc)
	if err != nil {
		t.Errorf("error parsing input string: %s", err.Error())
		return
	}

	newVal := yaml.Node{
		//		Tag:   "data3",
		Kind:  yaml.ScalarNode,
		Value: "789",
	}

	err = setYamlNode(&doc, path, &newVal, WithAppend(true))

	if err != nil {
		t.Errorf("error setting value in input string: %s", err.Error())
		return
	}

	dat, err := yaml.Marshal(&doc)
	if err != nil {
		t.Errorf("error marshalling yaml: %s", err.Error())
		return
	}

	outputString := string(dat)

	fmt.Printf("outputString: %s\n", outputString)
	// Use the outputString as needed
	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(outputString), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling yaml: %s", err.Error())
		return
	}
	assert.Equal(t, 789, testStruct.Hello.World[1].Info.Data2)

}

func TestYAMLDocModify3(t *testing.T) {
	var doc yaml.Node

	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
`

	var path = []string{"hello", "world", "1", "info", "data4", "innerdat"}
	err := yaml.Unmarshal([]byte(inputString), &doc)
	if err != nil {
		t.Errorf("error parsing input string: %s", err.Error())
		return
	}

	newVal := yaml.Node{
		//		Tag:   "data3",
		Kind:  yaml.ScalarNode,
		Value: "test2",
	}

	err = setYamlNode(&doc, path, &newVal, WithAppend(true))

	if err != nil {
		t.Errorf("error setting value in input string: %s", err.Error())
		return
	}

	dat, err := yaml.Marshal(&doc)
	if err != nil {
		t.Errorf("error marshalling yaml: %s", err.Error())
		return
	}

	outputString := string(dat)

	fmt.Printf("outputString: %s\n", outputString)
	// Use the outputString as needed
	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(outputString), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling yaml: %s", err.Error())
		return
	}
	assert.Equal(t, "test2", testStruct.Hello.World[1].Info.Data4.Innerdat)
}

func TestYamlModifyDoc(t *testing.T) {
	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
`

	if err := os.WriteFile("test.yaml", []byte(inputString), 0644); err != nil {
		t.Fatalf("Failed to write test.yaml: %v", err)
	}

	err := ModifyYamlFile("test.yaml", []string{"hello", "world", "1", "info", "data2"}, &yaml.Node{
		Kind:  yaml.ScalarNode,
		Value: "789",
	}, WithAppend(true))

	if err != nil {
		t.Errorf("error setting value in input string: %s", err.Error())
		return
	}

	dat, err := os.ReadFile("test.yaml")
	if err != nil {
		t.Errorf("error reading file test.yaml: %s", err.Error())
		return
	}
	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling yaml: %s", err.Error())
		return
	}
	assert.Equal(t, 789, testStruct.Hello.World[1].Info.Data2)

}

func TestDeferredRunner1(t *testing.T) {
	r := NewDeferredRunner("test1", 100)
	r.Start()
	assert.NotNil(t, r)
	cnt := 0
	m := sync.Mutex{}
	wg := sync.WaitGroup{}
	wg.Add(1)
	fmt.Printf("...planned pause ~1second\n")
	r.Run("0", func(id string) error {
		m.Lock()
		cnt++
		m.Unlock()
		time.Sleep(time.Millisecond * 333)
		return nil
	}, func(id string, err error) {
		_ = err
	})
	r.Run("1", func(id string) error {
		m.Lock()
		cnt++
		m.Unlock()
		time.Sleep(time.Millisecond * 333)
		return nil
	}, func(id string, err error) {
		_ = err
	})
	r.Run("2", func(id string) error {
		m.Lock()
		cnt++
		m.Unlock()
		time.Sleep(time.Millisecond * 333)
		return nil
	}, func(id string, err error) {
		_ = err
	})
	r.Shutdown(func() {
		wg.Done()
	})
	wg.Wait()
	assert.Equal(t, 3, cnt)
}

func TestDeferredRunner2(t *testing.T) {
	r := NewDeferredRunner("test1", 100)
	r.Start()
	assert.NotNil(t, r)
	cnt := 0
	m := sync.Mutex{}
	wg := sync.WaitGroup{}
	wg.Add(1)
	fmt.Printf("...planned pause ~1second\n")
	r.Run("0", func(id string) error {
		m.Lock()
		cnt++
		m.Unlock()
		time.Sleep(time.Millisecond * 1000)
		return nil
	}, func(id string, err error) {
		_ = err
	})
	r.Run("1", func(id string) error {
		m.Lock()
		cnt++
		m.Unlock()
		time.Sleep(time.Millisecond * 1000)
		return nil
	}, func(id string, err error) {
		_ = err
	})
	r.Run("2", func(id string) error {
		m.Lock()
		cnt++
		m.Unlock()
		time.Sleep(time.Millisecond * 1000)
		return nil
	}, func(id string, err error) {
		_ = err
	})
	r.ShutdownNow(func() {
		wg.Done()
	})
	wg.Wait()
	assert.NotEqual(t, 3, cnt)
}

func TestPrintTree(t *testing.T) {
	// Create a new TreePrinter instance with the root value "Root".
	// Set ascii to true to enable ASCII branches, or false for simple indentation.
	// Set spaceAfterPrintfNode to true to add an empty line after PrintfNode lines.
	tp := NewTreePrinter("Root", true, true)

	// Build the tree structure with formatted node values.
	tp.PushNode("Child %d", 1)
	tp.PushNode("Grandchild %d.%d", 1, 1)
	tp.BoxNode() // This node will be boxed
	tp.BoldNode()
	tp.PrintfNode("Additional info for Grandchild %d.%d", 1, 1)
	tp.PopNode()
	tp.PushNode("Grandchild %d.%d", 1, 2)
	tp.PopNode()
	tp.PopNode()

	tp.PushNode("Child %d", 2)
	tp.PrintfNode("Child %d has some info", 2)
	//	tp.BoxNode() // This node will be boxed
	tp.PushNode("Grandchild %d.%d", 2, 1)
	tp.PopNode()
	tp.PushNode("another one")
	tp.BoldNode()
	tp.PrintfNode("and some more info...")
	tp.PopNode()
	tp.PopNode()

	// Print the tree.
	tp.Flush()
}

func TestEncodeDecodeAlphabet(t *testing.T) {
	var alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var input = []byte("hello world")
	encoded := EncodeBytesToAlphabet(input, alphabet)
	decoded, err := DecodeStringFromAlphabet(encoded, alphabet)
	assert.NoError(t, err)
	assert.Equal(t, input, decoded)
}

func TestEncodeDecodeAlphabet2(t *testing.T) {
	var alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_!$"
	var input = []byte("HI!且丕世丗丘")
	encoded := EncodeBytesToAlphabet(input, alphabet)
	decoded, err := DecodeStringFromAlphabet(encoded, alphabet)
	assert.NoError(t, err)
	assert.Equal(t, input, decoded)
}

func TestTablePrinter(t *testing.T) {
	tp := NewTablePrinter(WithTruncation(EllipsisTruncate), WithoutDividers())
	r := tp.NewRow()
	r.AddColumn("col1", "Hello")
	r.AddColumn("col2", "World")
	r.AddColumn("col3", "truncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncateme")
	r.Close()
	r = tp.NewRow()
	r.AddColumn("col1", "Hello")
	r.AddColumn("col4", "ColumnFOUR")
	r.AddColumn("AnotherColumn", "truncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncateme")
	r.Close()
	tp.SetColumnOrder([]string{"col1", "col3"})
	_ = tp.Flush()
	tp.SetColumnWidth("col1", 33)
	_ = tp.Flush()
	tp.SetMaxTableWidth(80)
	_ = tp.Flush()

	fmt.Printf("-----\n")

	w, err := GetTerminalWidth()
	if err != nil {

		t.Logf("Error getting terminal width: %s\nSetting default width=80", err.Error())
		// Verify the table still renders with default width
		tp.SetMaxTableWidth(80)
	} else {
		t.Logf("terminal width: %d\n", w)
		tp.SetMaxTableWidth(w)
	}
	_ = tp.Flush()
}

func TestTablePrinter2(t *testing.T) {
	tp := NewTablePrinter(WithTruncation(EllipsisTruncate), WithoutDividers(), SetMaximizeWidthToTerminal(80))
	r := tp.NewRow()
	r.AddColumn("col1", "Hello")
	r.AddColumn("col2", "World")
	r.AddColumn("col3", "truncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncateme")
	r.Close()

	w, err := GetTerminalWidth()
	if err != nil {
		t.Logf("error getting terminal width: %s\nUsing default width=80", err.Error())
		tp.SetMaxTableWidth(80)
	} else {
		t.Logf("terminal width: %d\n", w)
		tp.SetMaxTableWidth(w)
	}
	_ = tp.Flush()

	tp = NewTablePrinter(WithTruncation(EllipsisTruncate), WithoutDividers(), SetMaximizeWidthToTerminal(80))
	r = tp.NewRow()
	r.AddColumn("col1", "Hello")
	r.AddColumn("col2", "World")
	r.AddColumn("col3", "truncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncateme")
	r.Close()
	_ = tp.Flush()

	tp = NewTablePrinter(WithTruncation(EllipsisTruncate), WithoutDividers(), SetMaximizeWidthToTerminal(80))
	r = tp.NewRow()
	r.AddColumn("col1", "HelloHelloHelloHelloHelloHelloHelloHelloHelloHelloHelloHello")
	r.AddColumn("col2", "World")
	r.AddColumn("col3", "truncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncatemetruncateme")
	r.Close()
	_ = tp.Flush()

}

func TestGetYamlVal(t *testing.T) {
	yamlDoc := `
foo:
  bar:
    baz: 123
  list:
    - item1
    - item2
nested:
  arr:
    - name: John
      age: 30
    - name: Jane
      age: 25
`

	// expectedFull represents the full YAML document decoded into a generic Go data structure.
	expectedFull := map[string]interface{}{
		"foo": map[string]interface{}{
			"bar": map[string]interface{}{
				"baz": 123,
			},
			"list": []interface{}{"item1", "item2"},
		},
		"nested": map[string]interface{}{
			"arr": []interface{}{
				map[string]interface{}{
					"name": "John",
					"age":  30,
				},
				map[string]interface{}{
					"name": "Jane",
					"age":  25,
				},
			},
		},
	}

	// Define test cases.
	tests := []struct {
		name    string
		path    string
		want    interface{}
		wantErr bool
		errMsg  string
	}{
		{
			name: "Mapping retrieval",
			path: "foo.bar.baz",
			want: 123,
		},
		{
			name: "Sequence retrieval",
			path: "foo.list[0]",
			want: "item1",
		},
		{
			name: "Nested sequence mapping retrieval",
			path: "nested.arr[1].name",
			want: "Jane",
		},
		{
			name: "Empty path returns full document",
			path: "",
			want: expectedFull,
		},
		{
			name:    "Non-existent key returns nil",
			path:    "foo.nonexistent",
			want:    nil,
			wantErr: false,
		},
		{
			name:    "Out-of-range sequence index returns nil",
			path:    "foo.list[5]",
			want:    nil,
			wantErr: false,
		},
		{
			name:    "Invalid bracket syntax returns error",
			path:    "foo.list[1",
			want:    nil,
			wantErr: true,
			errMsg:  "missing closing bracket",
		},
	}

	// Run each test case.
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := GetYamlVal(yamlDoc, tc.path)
			if tc.wantErr {
				if err == nil {
					t.Errorf("expected error for path %q, but got nil", tc.path)
				} else if !strings.Contains(err.Error(), tc.errMsg) {
					t.Errorf("expected error message to contain %q, but got %q", tc.errMsg, err.Error())
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error for path %q: %v", tc.path, err)
					return
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("for path %q, expected: %#v, got: %#v", tc.path, tc.want, got)
				}
			}
		})
	}
}

func TestGetYamlVal2(t *testing.T) {
	yamlDoc := `
apiVersion: tenancy.x-k8s.io/v1alpha1
kind: ClusterVersion
metadata:
  labels:
    controller-tools.k8s.io: "1.0"
  name: myrivc-v1alpha
`
	val, err := GetYamlVal(yamlDoc, "metadata.name")
	valstr, ok := val.(string)
	if !ok {
		t.Errorf("error parsing yaml: %s", err.Error())
	}
	assert.Equal(t, "myrivc-v1alpha", valstr)
}

func TestYamlAddEntryWithIndex(t *testing.T) {
	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
`

	err := os.WriteFile("test_add_index.yaml", []byte(inputString), 0644)
	if err != nil {
		t.Errorf("error writing file: %s", err.Error())
		return
	}

	// Create Bob's data as a struct
	type InfoStruct struct {
		Data1 int    `yaml:"data1"`
		Data2 int    `yaml:"data2"`
		Data3 string `yaml:"data3"`
	}

	type PersonStruct struct {
		Name string     `yaml:"name"`
		Info InfoStruct `yaml:"info"`
	}

	bobData := PersonStruct{
		Name: "Bob",
		Info: InfoStruct{
			Data1: 789,
			Data2: 101112,
			Data3: "Hello Bob",
		},
	}

	// Marshal the struct to YAML
	bobYaml, err := yaml.Marshal(bobData)
	if err != nil {
		t.Errorf("error marshalling Bob data: %s", err.Error())
		return
	}

	// Parse the marshalled YAML into a Node
	var bobNode yaml.Node
	err = yaml.Unmarshal(bobYaml, &bobNode)
	if err != nil {
		t.Errorf("error unmarshalling Bob YAML: %s", err.Error())
		return
	}

	// bobNode is a document node, we need the content (the actual mapping)
	if len(bobNode.Content) > 0 {
		// Note: Index 2 doesn't exist yet, but our modified setYamlNode function should handle this
		err = ModifyYamlFile("test_add_index.yaml", []string{"hello", "world", "2"}, bobNode.Content[0], WithAppend(true))
	} else {
		t.Errorf("error: marshalled Bob node has no content")
		return
	}

	if err != nil {
		t.Errorf("error adding entry to YAML: %s", err.Error())
		return
	}

	// Read the file and verify the structure
	dat, err := os.ReadFile("test_add_index.yaml")
	if err != nil {
		t.Errorf("error reading file test_add_index.yaml: %s", err.Error())
		return
	}

	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify Bob was added correctly at index 2
	assert.Equal(t, 3, len(testStruct.Hello.World))
	assert.Equal(t, "Bob", testStruct.Hello.World[2].Name)
	assert.Equal(t, 789, testStruct.Hello.World[2].Info.Data1)
	assert.Equal(t, 101112, testStruct.Hello.World[2].Info.Data2)
	assert.Equal(t, "Hello Bob", testStruct.Hello.World[2].Info.Data3)

	fmt.Println("DEBUG YAML:\n", string(dat))
	// Exit early for debugging
	// return

	// Clean up
	_ = os.Remove("test_add_index.yaml")
}

func TestYamlModifyWithIndex(t *testing.T) {
	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
    - name: Bob
      info:
        data1: 111
        data2: 22222
        data3: ModifyMe
`

	err := os.WriteFile("test_add_index.yaml", []byte(inputString), 0644)
	if err != nil {
		t.Errorf("error writing file: %s", err.Error())
		return
	}

	// Create Bob's data as a struct
	type InfoStruct struct {
		Data1 int    `yaml:"data1"`
		Data2 int    `yaml:"data2"`
		Data3 string `yaml:"data3"`
	}

	type PersonStruct struct {
		Name string     `yaml:"name"`
		Info InfoStruct `yaml:"info"`
	}

	bobData := PersonStruct{
		Name: "Bob",
		Info: InfoStruct{
			Data1: 789,
			Data2: 101112,
			Data3: "Hello Bob",
		},
	}

	// Marshal the struct to YAML
	bobYaml, err := yaml.Marshal(bobData)
	if err != nil {
		t.Errorf("error marshalling Bob data: %s", err.Error())
		return
	}

	// Parse the marshalled YAML into a Node
	var bobNode yaml.Node
	err = yaml.Unmarshal(bobYaml, &bobNode)
	if err != nil {
		t.Errorf("error unmarshalling Bob YAML: %s", err.Error())
		return
	}

	// bobNode is a document node, we need the content (the actual mapping)
	if len(bobNode.Content) > 0 {
		// Note: Index 2 doesn't exist yet, but our modified setYamlNode function should handle this
		err = ModifyYamlFile("test_add_index.yaml", []string{"hello", "world", "name==Bob"}, bobNode.Content[0])
	} else {
		t.Errorf("error: marshalled Bob node has no content")
		return
	}

	if err != nil {
		t.Errorf("error adding entry to YAML: %s", err.Error())
		return
	}

	// Read the file and verify the structure
	dat, err := os.ReadFile("test_add_index.yaml")
	if err != nil {
		t.Errorf("error reading file test_add_index.yaml: %s", err.Error())
		return
	}

	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify Bob was added correctly at index 2
	assert.Equal(t, 3, len(testStruct.Hello.World))
	assert.Equal(t, "Bob", testStruct.Hello.World[2].Name)
	assert.Equal(t, 789, testStruct.Hello.World[2].Info.Data1)
	assert.Equal(t, 101112, testStruct.Hello.World[2].Info.Data2)
	assert.Equal(t, "Hello Bob", testStruct.Hello.World[2].Info.Data3)

	fmt.Println("DEBUG YAML:\n", string(dat))
	// Exit early for debugging
	// return

	// Clean up
	_ = os.Remove("test_add_index.yaml")
}

func TestYamlModifyCreateWithFieldLookup(t *testing.T) {
	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
`

	if err := os.WriteFile("test_field_lookup.yaml", []byte(inputString), 0644); err != nil {
		t.Fatalf("Failed to write test_field_lookup.yaml: %v", err)
	}

	// Create Bob's data as a struct
	type InfoStruct struct {
		Data1 int    `yaml:"data1"`
		Data2 int    `yaml:"data2"`
		Data3 string `yaml:"data3"`
	}

	type PersonStruct struct {
		Name string     `yaml:"name"`
		Info InfoStruct `yaml:"info"`
	}

	bobData := PersonStruct{
		Name: "Bob",
		Info: InfoStruct{
			Data1: 789,
			Data2: 101112,
			Data3: "Hello Bob",
		},
	}

	// Marshal the struct to YAML
	bobYaml, err := yaml.Marshal(bobData)
	if err != nil {
		t.Errorf("error marshalling Bob data: %s", err.Error())
		return
	}

	// Parse the marshalled YAML into a Node
	var bobNode yaml.Node
	err = yaml.Unmarshal(bobYaml, &bobNode)
	if err != nil {
		t.Errorf("error unmarshalling Bob YAML: %s", err.Error())
		return
	}

	// bobNode is a document node, we need the content (the actual mapping)
	if len(bobNode.Content) > 0 {
		// Use field-based lookup with name==Bob - Bob doesn't exist yet, so a new entry should be created
		err = ModifyYamlFile("test_field_lookup.yaml", []string{"hello", "world", "name==Bob"}, bobNode.Content[0], WithAppend(true))
	} else {
		t.Errorf("error: marshalled Bob node has no content")
		return
	}

	if err != nil {
		t.Errorf("error adding entry to YAML: %s", err.Error())
		return
	}

	// Read the file and verify the structure
	dat, err := os.ReadFile("test_field_lookup.yaml")
	if err != nil {
		t.Errorf("error reading file test_field_lookup.yaml: %s", err.Error())
		return
	}

	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify Bob was added as a new element
	assert.Equal(t, 3, len(testStruct.Hello.World))

	// Find Bob in the array (should be at index 2 but let's verify by name)
	bobFound := false
	for _, person := range testStruct.Hello.World {
		if person.Name == "Bob" {
			bobFound = true
			assert.Equal(t, 789, person.Info.Data1)
			assert.Equal(t, 101112, person.Info.Data2)
			assert.Equal(t, "Hello Bob", person.Info.Data3)
		}
	}
	assert.True(t, bobFound, "Bob entry not found in the YAML")

	fmt.Println("DEBUG YAML:\n", string(dat))
	// Exit early for debugging
	// return

	// Now modify an existing entry
	aliceData := PersonStruct{
		Name: "John", // Keep the same name
		Info: InfoStruct{
			Data1: 555,
			Data2: 666,
			Data3: "Updated John",
		},
	}

	aliceYaml, err := yaml.Marshal(aliceData)
	if err != nil {
		t.Errorf("error marshalling Alice data: %s", err.Error())
		return
	}

	var aliceNode yaml.Node
	err = yaml.Unmarshal(aliceYaml, &aliceNode)
	if err != nil {
		t.Errorf("error unmarshalling Alice YAML: %s", err.Error())
		return
	}

	if len(aliceNode.Content) > 0 {
		// Use field-based lookup to modify an existing entry
		err = ModifyYamlFile("test_field_lookup.yaml", []string{"hello", "world", "name==John"}, aliceNode.Content[0], WithAppend(true))
	} else {
		t.Errorf("error: marshalled Alice node has no content")
		return
	}

	if err != nil {
		t.Errorf("error modifying entry in YAML: %s", err.Error())
		return
	}

	// Read the file again
	dat, err = os.ReadFile("test_field_lookup.yaml")
	if err != nil {
		t.Errorf("error reading file test_field_lookup.yaml: %s", err.Error())
		return
	}

	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify John was updated
	johnFound := false
	for _, person := range testStruct.Hello.World {
		if person.Name == "John" {
			johnFound = true
			assert.Equal(t, 555, person.Info.Data1)
			assert.Equal(t, 666, person.Info.Data2)
			assert.Equal(t, "Updated John", person.Info.Data3)
		}
	}
	assert.True(t, johnFound, "John entry not found or not updated in the YAML")

	// Clean up
	_ = os.Remove("test_field_lookup.yaml")
}

func TestYamlModifyCreateWithFieldLookup2(t *testing.T) {
	var inputString = `
hello:
# some comment
`

	_ = os.WriteFile("test_field_lookup2.yaml", []byte(inputString), 0644)

	// Create Bob's data as a struct
	type InfoStruct struct {
		Data1 int    `yaml:"data1"`
		Data2 int    `yaml:"data2"`
		Data3 string `yaml:"data3"`
	}

	type PersonStruct struct {
		Name string     `yaml:"name"`
		Info InfoStruct `yaml:"info"`
	}

	bobData := PersonStruct{
		Name: "Bob",
		Info: InfoStruct{
			Data1: 789,
			Data2: 101112,
			Data3: "Hello Bob",
		},
	}

	// Marshal the struct to YAML
	bobYaml, err := yaml.Marshal(bobData)
	if err != nil {
		t.Errorf("error marshalling Bob data: %s", err.Error())
		return
	}

	// Parse the marshalled YAML into a Node
	var bobNode yaml.Node
	err = yaml.Unmarshal(bobYaml, &bobNode)
	if err != nil {
		t.Errorf("error unmarshalling Bob YAML: %s", err.Error())
		return
	}

	// bobNode is a document node, we need the content (the actual mapping)
	if len(bobNode.Content) > 0 {
		// Use field-based lookup with name==Bob - Bob doesn't exist yet, so a new entry should be created
		// Explicitly enable empty placeholders to make the test pass
		err = ModifyYamlFile("test_field_lookup2.yaml", []string{"hello", "world", "name==Bob"}, bobNode.Content[0], WithAppend(true), WithEmptyPlaceholders(true))
	} else {
		t.Errorf("error: marshalled Bob node has no content")
		return
	}

	if err != nil {
		t.Errorf("error adding entry to YAML: %s", err.Error())
		return
	}

	// Read the file and verify the structure
	dat, err := os.ReadFile("test_field_lookup2.yaml")
	if err != nil {
		t.Errorf("error reading file test_field_lookup2.yaml: %s", err.Error())
		return
	}

	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify Bob was added as a new element
	assert.Equal(t, 3, len(testStruct.Hello.World))

	// Find Bob in the array (should be at index 2 but let's verify by name)
	bobFound := false
	for _, person := range testStruct.Hello.World {
		if person.Name == "Bob" {
			bobFound = true
			assert.Equal(t, 789, person.Info.Data1)
			assert.Equal(t, 101112, person.Info.Data2)
			assert.Equal(t, "Hello Bob", person.Info.Data3)
		}
	}
	assert.True(t, bobFound, "Bob entry not found in the YAML")

	fmt.Println("DEBUG YAML:\n", string(dat))
	// Exit early for debugging
	// return

	// Now modify an existing entry
	aliceData := PersonStruct{
		Name: "John", // Keep the same name
		Info: InfoStruct{
			Data1: 555,
			Data2: 666,
			Data3: "Updated John",
		},
	}

	aliceYaml, err := yaml.Marshal(aliceData)
	if err != nil {
		t.Errorf("error marshalling Alice data: %s", err.Error())
		return
	}

	var aliceNode yaml.Node
	err = yaml.Unmarshal(aliceYaml, &aliceNode)
	if err != nil {
		t.Errorf("error unmarshalling Alice YAML: %s", err.Error())
		return
	}

	if len(aliceNode.Content) > 0 {
		// Use field-based lookup to modify an existing entry
		err = ModifyYamlFile("test_field_lookup2.yaml", []string{"hello", "world", "name==John"}, aliceNode.Content[0], WithAppend(true), WithEmptyPlaceholders(true))
	} else {
		t.Errorf("error: marshalled Alice node has no content")
		return
	}

	if err != nil {
		t.Errorf("error modifying entry in YAML: %s", err.Error())
		return
	}

	// Read the file again
	dat, err = os.ReadFile("test_field_lookup2.yaml")
	if err != nil {
		t.Errorf("error reading file test_field_lookup2.yaml: %s", err.Error())
		return
	}

	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify John was updated
	johnFound := false
	for _, person := range testStruct.Hello.World {
		if person.Name == "John" {
			johnFound = true
			assert.Equal(t, 555, person.Info.Data1)
			assert.Equal(t, 666, person.Info.Data2)
			assert.Equal(t, "Updated John", person.Info.Data3)
		}
	}
	assert.True(t, johnFound, "John entry not found or not updated in the YAML")

	// Clean up
	// os.Remove("test_field_lookup2.yaml")
}

func TestYamlModifyCreateWithFieldLookup3(t *testing.T) {
	var inputString = `
hello:
# some comment
`

	_ = os.WriteFile("test_field_lookup2.yaml", []byte(inputString), 0644)

	// Create Bob's data as a struct
	type InfoStruct struct {
		Data1 int    `yaml:"data1"`
		Data2 int    `yaml:"data2"`
		Data3 string `yaml:"data3"`
	}

	type PersonStruct struct {
		Name string     `yaml:"name"`
		Info InfoStruct `yaml:"info"`
	}

	bobData := PersonStruct{
		Name: "Bob",
		Info: InfoStruct{
			Data1: 789,
			Data2: 101112,
			Data3: "Hello Bob",
		},
	}

	// Marshal the struct to YAML
	bobYaml, err := yaml.Marshal(bobData)
	if err != nil {
		t.Errorf("error marshalling Bob data: %s", err.Error())
		return
	}

	// Parse the marshalled YAML into a Node
	var bobNode yaml.Node
	err = yaml.Unmarshal(bobYaml, &bobNode)
	if err != nil {
		t.Errorf("error unmarshalling Bob YAML: %s", err.Error())
		return
	}

	// bobNode is a document node, we need the content (the actual mapping)
	if len(bobNode.Content) > 0 {
		// Use field-based lookup with name==Bob in hello2.world - doesn't exist yet, so a new structure should be created
		// Explicitly enable empty placeholders to make the test pass
		err = ModifyYamlFile("test_field_lookup2.yaml", []string{"hello2", "world", "name==Bob"}, bobNode.Content[0], WithAppend(true), WithEmptyPlaceholders(true))
	} else {
		t.Errorf("error: marshalled Bob node has no content")
		return
	}

	if err != nil {
		t.Errorf("error adding entry to YAML: %s", err.Error())
		return
	}

	// Read the file and verify the structure
	dat, err := os.ReadFile("test_field_lookup2.yaml")
	if err != nil {
		t.Errorf("error reading file test_field_lookup2.yaml: %s", err.Error())
		return
	}

	var testStruct TestStructYAMLDocModify2
	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify Bob was added as a new element
	assert.Equal(t, 3, len(testStruct.Hello2.World))

	// Find Bob in the array (should be at index 2 but let's verify by name)
	bobFound := false
	for _, person := range testStruct.Hello2.World {
		if person.Name == "Bob" {
			bobFound = true
			assert.Equal(t, 789, person.Info.Data1)
			assert.Equal(t, 101112, person.Info.Data2)
			assert.Equal(t, "Hello Bob", person.Info.Data3)
		}
	}
	assert.True(t, bobFound, "Bob entry not found in the YAML")

	fmt.Println("DEBUG YAML:\n", string(dat))
	// Exit early for debugging
	// return

	// Now modify an existing entry
	aliceData := PersonStruct{
		Name: "John", // Keep the same name
		Info: InfoStruct{
			Data1: 555,
			Data2: 666,
			Data3: "Updated John",
		},
	}

	aliceYaml, err := yaml.Marshal(aliceData)
	if err != nil {
		t.Errorf("error marshalling Alice data: %s", err.Error())
		return
	}

	var aliceNode yaml.Node
	err = yaml.Unmarshal(aliceYaml, &aliceNode)
	if err != nil {
		t.Errorf("error unmarshalling Alice YAML: %s", err.Error())
		return
	}

	if len(aliceNode.Content) > 0 {
		// Use field-based lookup to modify an existing entry
		err = ModifyYamlFile("test_field_lookup2.yaml", []string{"hello2", "world", "name==John"}, aliceNode.Content[0], WithAppend(true), WithEmptyPlaceholders(true))
	} else {
		t.Errorf("error: marshalled Alice node has no content")
		return
	}

	if err != nil {
		t.Errorf("error modifying entry in YAML: %s", err.Error())
		return
	}

	// Read the file again
	dat, err = os.ReadFile("test_field_lookup2.yaml")
	if err != nil {
		t.Errorf("error reading file test_field_lookup2.yaml: %s", err.Error())
		return
	}

	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify John was updated
	johnFound := false
	for _, person := range testStruct.Hello2.World {
		if person.Name == "John" {
			johnFound = true
			assert.Equal(t, 555, person.Info.Data1)
			assert.Equal(t, 666, person.Info.Data2)
			assert.Equal(t, "Updated John", person.Info.Data3)
		}
	}
	assert.True(t, johnFound, "John entry not found or not updated in the YAML")

	// Clean up
	// os.Remove("test_field_lookup2.yaml")
}

func TestYamlModifyCreateWithFieldLookupOverwrite(t *testing.T) {
	var inputString = `
hello2:
# some comment
  world:
    - name: John
      info:
    - name: Bob
      info:
        data1: 123
        data2: 456
`

	_ = os.WriteFile("test_field_lookup2.yaml", []byte(inputString), 0644)

	// Create Bob's data as a struct
	type InfoStruct struct {
		Data1 int    `yaml:"data1"`
		Data2 int    `yaml:"data2"`
		Data3 string `yaml:"data3"`
	}

	type PersonStruct struct {
		Name string     `yaml:"name"`
		Info InfoStruct `yaml:"info"`
	}

	bobData := PersonStruct{
		Name: "John",
		Info: InfoStruct{
			Data1: 789,
			Data2: 101112,
			Data3: "Hello John",
		},
	}

	// Marshal the struct to YAML
	bobYaml, err := yaml.Marshal(bobData)
	if err != nil {
		t.Errorf("error marshalling Bob data: %s", err.Error())
		return
	}

	// Parse the marshalled YAML into a Node
	var bobNode yaml.Node
	err = yaml.Unmarshal(bobYaml, &bobNode)
	if err != nil {
		t.Errorf("error unmarshalling Bob YAML: %s", err.Error())
		return
	}

	// bobNode is a document node, we need the content (the actual mapping)
	if len(bobNode.Content) > 0 {
		// Use field-based lookup with name==Bob - Bob doesn't exist yet, so a new entry should be created
		err = ModifyYamlFile("test_field_lookup2.yaml", []string{"hello2", "world", "name==John"}, bobNode.Content[0], WithAppend(true))
	} else {
		t.Errorf("error: marshalled Bob node has no content")
		return
	}

	if err != nil {
		t.Errorf("error adding entry to YAML: %s", err.Error())
		return
	}

	// Read the file and verify the structure
	dat, err := os.ReadFile("test_field_lookup2.yaml")
	if err != nil {
		t.Errorf("error reading file test_field_lookup2.yaml: %s", err.Error())
		return
	}

	var testStruct TestStructYAMLDocModify2
	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify no new elements were added
	assert.Equal(t, 2, len(testStruct.Hello2.World))

	if len(testStruct.Hello2.World) != 2 {
		t.Errorf("error: expected 2 entry in Hello2.World, got %d", len(testStruct.Hello2.World))
		return
	}

	// Find John in the array (should be at index 2 but let's verify by name)
	johnFound := false
	for _, person := range testStruct.Hello2.World {
		if person.Name == "John" {
			johnFound = true
			assert.Equal(t, 789, person.Info.Data1)
			assert.Equal(t, 101112, person.Info.Data2)
			assert.Equal(t, "Hello John", person.Info.Data3)
		}
	}
	assert.True(t, johnFound, "John entry not found in the YAML")

	fmt.Println("DEBUG YAML:\n", string(dat))
	// Clean up
	// os.Remove("test_field_lookup2.yaml")
}

// Test for the strict (non-append) behavior
func TestYamlModifyStrict(t *testing.T) {
	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
`

	_ = os.WriteFile("test_strict.yaml", []byte(inputString), 0644)

	// Create Charlie's data as a struct
	type InfoStruct struct {
		Data1 int    `yaml:"data1"`
		Data2 int    `yaml:"data2"`
		Data3 string `yaml:"data3"`
	}

	type PersonStruct struct {
		Name string     `yaml:"name"`
		Info InfoStruct `yaml:"info"`
	}

	charlieData := PersonStruct{
		Name: "Charlie",
		Info: InfoStruct{
			Data1: 999,
			Data2: 888,
			Data3: "Hello Charlie",
		},
	}

	// Marshal the struct to YAML
	charlieYaml, err := yaml.Marshal(charlieData)
	if err != nil {
		t.Errorf("error marshalling Charlie data: %s", err.Error())
		return
	}

	// Parse the marshalled YAML into a Node
	var charlieNode yaml.Node
	err = yaml.Unmarshal(charlieYaml, &charlieNode)
	if err != nil {
		t.Errorf("error unmarshalling Charlie YAML: %s", err.Error())
		return
	}

	// Try to modify a non-existent entry with strict mode (shouldAppend=false)
	if len(charlieNode.Content) > 0 {
		// Charlie doesn't exist and shouldAppend is false, so this should fail
		err = ModifyYamlFile("test_strict.yaml", []string{"hello", "world", "name==Charlie"}, charlieNode.Content[0], WithAppend(false))
		// Expect an error here
		assert.Error(t, err, "Expected an error when using strict mode with non-existent entry")
		assert.Contains(t, err.Error(), "no sequence element found", "Error should mention the missing element")
	} else {
		t.Errorf("error: marshalled Charlie node has no content")
		return
	}

	// Try to modify an existing entry with strict mode
	johnData := PersonStruct{
		Name: "John",
		Info: InfoStruct{
			Data1: 111,
			Data2: 222,
			Data3: "Updated John Strictly",
		},
	}

	johnYaml, err := yaml.Marshal(johnData)
	if err != nil {
		t.Errorf("error marshalling John data: %s", err.Error())
		return
	}

	var johnNode yaml.Node
	err = yaml.Unmarshal(johnYaml, &johnNode)
	if err != nil {
		t.Errorf("error unmarshalling John YAML: %s", err.Error())
		return
	}

	// This should succeed because the entry exists
	if len(johnNode.Content) > 0 {
		err = ModifyYamlFile("test_strict.yaml", []string{"hello", "world", "name==John"}, johnNode.Content[0], WithAppend(false))
		assert.NoError(t, err, "Expected no error when using strict mode with existing entry")
	} else {
		t.Errorf("error: marshalled John node has no content")
		return
	}

	// Verify the changes
	dat, err := os.ReadFile("test_strict.yaml")
	if err != nil {
		t.Errorf("error reading file test_strict.yaml: %s", err.Error())
		return
	}

	var testStruct TestStructYAMLDocModify
	err = yaml.Unmarshal([]byte(dat), &testStruct)
	if err != nil {
		t.Errorf("error unmarshalling YAML: %s", err.Error())
		return
	}

	// Verify John was updated
	johnFound := false
	for _, person := range testStruct.Hello.World {
		if person.Name == "John" {
			johnFound = true
			assert.Equal(t, 111, person.Info.Data1)
			assert.Equal(t, 222, person.Info.Data2)
			assert.Equal(t, "Updated John Strictly", person.Info.Data3)
		}
	}
	assert.True(t, johnFound, "John entry not found or not updated in the YAML")

	// Verify Charlie was NOT added
	for _, person := range testStruct.Hello.World {
		assert.NotEqual(t, "Charlie", person.Name, "Charlie should not have been added")
	}

	// Clean up
	_ = os.Remove("test_strict.yaml")
}

// Test the convenience wrapper functions
func TestYamlModifyConvenienceWrappers(t *testing.T) {
	var inputString = `
hello:
# some comment
  world:
    - name: John
      info:
    - name: Name
      info:
        data1: 123
        data2: 456
`

	// Test ModifyYamlFileWithAppend
	_ = os.WriteFile("test_append_wrapper.yaml", []byte(inputString), 0644)

	// Create a simple node for a new entry
	newEntry := &yaml.Node{
		Kind: yaml.MappingNode,
		Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Value: "name"},
			{Kind: yaml.ScalarNode, Value: "Dave"},
			{Kind: yaml.ScalarNode, Value: "info"},
			{
				Kind: yaml.MappingNode,
				Content: []*yaml.Node{
					{Kind: yaml.ScalarNode, Value: "data1"},
					{Kind: yaml.ScalarNode, Value: "333"},
				},
			},
		},
	}

	// This should succeed because ModifyYamlFileWithAppend has shouldAppend=true
	err := ModifyYamlFileWithAppend("test_append_wrapper.yaml", []string{"hello", "world", "name==Dave"}, newEntry)
	assert.NoError(t, err, "Expected no error when using ModifyYamlFileWithAppend")

	// Test ModifyYamlFileStrict
	_ = os.WriteFile("test_strict_wrapper.yaml", []byte(inputString), 0644)

	// This should fail because ModifyYamlFileStrict has shouldAppend=false and Dave doesn't exist
	err = ModifyYamlFileStrict("test_strict_wrapper.yaml", []string{"hello", "world", "name==Dave"}, newEntry)
	assert.Error(t, err, "Expected an error when using ModifyYamlFileStrict with non-existent entry")

	// But this should succeed because John exists
	err = ModifyYamlFileStrict("test_strict_wrapper.yaml", []string{"hello", "world", "name==John"}, newEntry)
	assert.NoError(t, err, "Expected no error when using ModifyYamlFileStrict with existing entry")

	// Clean up
	_ = os.Remove("test_append_wrapper.yaml")
	_ = os.Remove("test_strict_wrapper.yaml")
}

func TestExtractStringsJSONPath(t *testing.T) {
	j := []byte(`{
               "organizations": { "tenantId": "single-id" },
              "multi": { "tenantId": ["id1", "id2"] }
        }`)
	strings, err := ExtractStringsJSONPath(j, "$.multi.tenantId")
	assert.NoError(t, err)
	assert.Equal(t, []string{"id1", "id2"}, strings)
}

func TestExtractFirstStringJSONPath(t *testing.T) {
	j := []byte(`{
              "organizations": { "tenantId": "single-id" },
              "multi": { "tenantId": ["id1", "id2"] }
        }`)
	first, err := ExtractFirstStringJSONPath(j, "$.multi.tenantId")
	assert.NoError(t, err)
	assert.Equal(t, "id1", first)
}

func TestExtractStringsJSONPath2(t *testing.T) {
	j := []byte(`{
              "organizations": { "tenantId": "single-id" },
              "multi": { "tenantId": "id1" }
        }`)
	first, err := ExtractFirstStringJSONPath(j, "$.multi.tenantId")
	assert.NoError(t, err)
	assert.Equal(t, "id1", first)
}
