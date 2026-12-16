// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/myriplane/config"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.izuma.io/conftagz"
)

func TestInitCmd(t *testing.T) {

	tempDir, err := os.MkdirTemp("", "myrictl-test-*")
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.RemoveAll(tempDir)
	})

	// Set up test environment
	originalConfigPath := config.GetCtlConfigFiles().ConfPath
	t.Cleanup(func() {
		config.GetCtlConfigFiles().ConfPath = originalConfigPath
	})

	// Set up root command
	rootCmd := &cobra.Command{Use: "root"}
	conftagz.RegisterCobraCmd("root", rootCmd)

	// Initialize config before running tests
	err = config.PreProcessCtlConfigFiles()
	require.NoError(t, err)
	err = config.PreProcessCtlConfig()
	require.NoError(t, err)

	tests := []struct {
		name          string
		setup         func() error
		cleanup       func()
		userInput     string
		expectedError bool
		errorContains string
		mockReadErr   error
		checkConfig   func(t *testing.T, configPath string)
	}{
		{
			name: "successful initialization with default API URL",
			setup: func() error {
				config.GetCtlConfigFiles().ConfPath = filepath.Join(tempDir, "config.yaml")
				return nil
			},
			userInput:     "y\n",
			expectedError: false,
			checkConfig: func(t *testing.T, configPath string) {
				content, err := os.ReadFile(configPath)
				fmt.Printf("\n%s\n%s\n", "📄 Generated Config:", string(content))
				require.NoError(t, err)
				assert.Contains(t, string(content), defaultAPIUrl)
			},
		},
		{
			name: "existing config file - user declines overwrite",
			setup: func() error {
				configPath := filepath.Join(tempDir, "existing-config.yaml")
				config.GetCtlConfigFiles().ConfPath = configPath
				return os.WriteFile(configPath, []byte("existing config"), 0600)
			},
			userInput:     "n\n",
			expectedError: false,
			checkConfig: func(t *testing.T, configPath string) {
				content, err := os.ReadFile(configPath)
				fmt.Printf("\n%s\n%s\n", ("📄 Existing Config:"), (string(content)))
				require.NoError(t, err)
				assert.Equal(t, "existing config", string(content))
			},
		},
		{
			name: "existing config file - user accepts overwrite",
			setup: func() error {
				configPath := filepath.Join(tempDir, "existing-config.yaml")
				config.GetCtlConfigFiles().ConfPath = configPath
				return os.WriteFile(configPath, []byte("existing config"), 0600)
			},
			userInput:     "y\n",
			expectedError: false,
			checkConfig: func(t *testing.T, configPath string) {
				content, err := os.ReadFile(configPath)
				fmt.Printf("\n%s\n%s\n", ("📄 Overwritten Config:"), (string(content)))
				require.NoError(t, err)
				assert.Contains(t, string(content), defaultAPIUrl)
			},
		},
		{
			name: "error creating config directory",
			setup: func() error {
				// Create a file instead of a directory to cause mkdir failure
				filePath := filepath.Join(tempDir, "invalid")
				_ = os.WriteFile(filePath, []byte("not a dir"), 0600)
				config.GetCtlConfigFiles().ConfPath = filepath.Join(filePath, "config.yaml")
				return nil
			},
			userInput:     "y\n",
			expectedError: true,
			errorContains: "error creating config directory",
		},
		{
			name: "EOF on user input",
			setup: func() error {
				config.GetCtlConfigFiles().ConfPath = filepath.Join(tempDir, "eof-test.yaml")
				return nil
			},
			userInput:     "",
			expectedError: false,
		},
		{
			name: "error on config generation",
			setup: func() error {
				config.GetCtlConfigFiles().ConfPath = ""
				return nil
			},
			userInput:     "y\n",
			expectedError: true,
			errorContains: "config path not set",
		},
		{
			name: "error writing config file",
			setup: func() error {
				configPath := filepath.Join(tempDir, "readonly")
				config.GetCtlConfigFiles().ConfPath = configPath

				err := os.MkdirAll(configPath, 0500)
				if err != nil {
					return err
				}
				return nil
			},
			userInput:     "y\n",
			expectedError: true,
			errorContains: "error writing config file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fmt.Printf("\n%s %s\n", "🔍 Running Test:", tt.name)
			fmt.Println(("----------------------------------------"))

			if tt.setup != nil {
				err := tt.setup()
				require.NoError(t, err)
			}

			oldStdin := os.Stdin
			r, w, err := os.Pipe()
			require.NoError(t, err)
			os.Stdin = r
			t.Cleanup(func() {
				os.Stdin = oldStdin
				_ = r.Close()
				_ = w.Close()
			})

			_, err = w.Write([]byte(tt.userInput))
			require.NoError(t, err)
			_ = w.Close()

			// Create a dummy command for InitCmd
			cmd := &cobra.Command{}

			fmt.Printf("%s %s\n", "📝 Config Path:", config.GetCtlConfigFiles().ConfPath)
			err = InitCmd(cmd, []string{})
			fmt.Printf("%s\n", ("----------------------------------------"))

			if tt.expectedError {
				assert.Error(t, err)
				if tt.errorContains != "" {
					assert.Contains(t, err.Error(), tt.errorContains)
					fmt.Printf("%s %s: %s\n", "❌ Expected Error:", tt.errorContains, err.Error())
				}
			} else {
				assert.NoError(t, err)
				if tt.checkConfig != nil {
					tt.checkConfig(t, config.GetCtlConfigFiles().ConfPath)
				}
				fmt.Printf("%s %s\n", ("✅ Test Passed:"), (tt.name))
			}

			if tt.cleanup != nil {
				tt.cleanup()
			}
		})
	}
}

func TestPromptUserConfirmation(t *testing.T) {

	tests := []struct {
		name           string
		input          string
		expectedResult bool
		expectedError  bool
	}{
		{
			name:           "user confirms with 'y'",
			input:          "y\n",
			expectedResult: true,
			expectedError:  false,
		},
		{
			name:           "user confirms with 'yes'",
			input:          "yes\n",
			expectedResult: true,
			expectedError:  false,
		},
		{
			name:           "user declines with 'n'",
			input:          "n\n",
			expectedResult: false,
			expectedError:  false,
		},
		{
			name:           "user declines with 'no'",
			input:          "no\n",
			expectedResult: false,
			expectedError:  false,
		},
		{
			name:           "user enters empty input",
			input:          "\n",
			expectedResult: false,
			expectedError:  false,
		},
		{
			name:           "user enters invalid input",
			input:          "invalid\n",
			expectedResult: false,
			expectedError:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fmt.Printf("\n%s %s\n", "🔍 Running Test:", tt.name)
			fmt.Println(("----------------------------------------"))

			oldStdin := os.Stdin
			r, w, err := os.Pipe()
			require.NoError(t, err, "Failed to create pipe for stdin")
			os.Stdin = r
			defer func() {
				os.Stdin = oldStdin
				_ = w.Close()
			}()

			fmt.Printf("%s %s\n", "📥 User Input:", tt.input)
			_, err = w.Write([]byte(tt.input))
			require.NoError(t, err, "Failed to write test input")
			_ = w.Close()

			testPrompt := "Test Confirmation"
			fmt.Printf("%s %s\n", "💬 Prompt:", testPrompt)
			result, err := promptUserConfirmation(testPrompt)

			// Verify results
			if tt.expectedError {
				assert.Error(t, err, "Expected an error but got none")
				fmt.Printf("%s %s\n", "❌ Expected Error:", err.Error())
			} else {
				assert.NoError(t, err, "Unexpected error occurred")
				assert.Equal(t, tt.expectedResult, result,
					"Expected result to be %v for input %q, but got %v",
					tt.expectedResult, tt.input, result)
				fmt.Printf("%s %s\n", "🔄 Result:", fmt.Sprintf("%v", result))
			}

			fmt.Printf("%s %s\n", "✅ Test Passed:", (tt.name))
			fmt.Println(("----------------------------------------"))
		})
	}
}
