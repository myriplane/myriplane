// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// If syscall.Exec succeeds, this function NEVER returns.
func ExecWithEnv(command string, args []string, envMap map[string]string) error {
	// Gather the existing environment variables.
	oldEnv := os.Environ()

	// Prepare a new environment slice.
	// We'll keep track of which keys we've set/updated so we don't add them twice.
	newEnv := make([]string, 0, len(oldEnv)+len(envMap))
	setVars := make(map[string]bool, len(envMap))

	// First, replace existing keys if they appear in envMap.
	// If not in envMap, just carry them forward.
	for _, kv := range oldEnv {
		// e.g. "KEY=VALUE"
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 {
			// Malformed env variable—just keep it.
			newEnv = append(newEnv, kv)
			continue
		}
		key, val := parts[0], parts[1]

		if newVal, ok := envMap[key]; ok {
			// Replace with the new value from envMap
			newEnv = append(newEnv, key+"="+newVal)
			setVars[key] = true
		} else {
			// No override, keep the old variable
			newEnv = append(newEnv, key+"="+val)
		}
	}

	// Now add any new variables from envMap that weren't already replaced.
	for k, v := range envMap {
		if !setVars[k] {
			newEnv = append(newEnv, k+"="+v)
		}
	}

	// Look up the absolute path for the command using exec.LookPath
	absPath, err := exec.LookPath(command)
	if err != nil {
		return fmt.Errorf("failed to look up path for %q: %w", command, err)
	}

	// argv[0] is typically the command name, followed by the given args.
	argv := append([]string{absPath}, args...)

	// If syscall.Exec succeeds, the current process is replaced and never returns.
	return syscall.Exec(absPath, argv, newEnv)
}

// ExecWithEnvCommand spawns a child process with a merged environment, hooking
// up stdio for interactivity. Returns once the child exits.
func ExecWithEnvCommandStartAndWait(command string, args []string, envMap map[string]string) error {
	// Merge environment
	oldEnv := os.Environ()
	newEnv := make([]string, 0, len(oldEnv)+len(envMap))
	setVars := make(map[string]bool, len(envMap))

	for _, kv := range oldEnv {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) == 2 {
			key := parts[0]
			val := parts[1]
			if newVal, ok := envMap[key]; ok {
				newEnv = append(newEnv, key+"="+newVal)
				setVars[key] = true
			} else {
				newEnv = append(newEnv, key+"="+val)
			}
		} else {
			newEnv = append(newEnv, kv)
		}
	}
	for k, v := range envMap {
		if !setVars[k] {
			newEnv = append(newEnv, k+"="+v)
		}
	}

	cmd := exec.Command(command, args...)
	cmd.Env = newEnv

	// Hook up the same TTY/stdio so it's interactive
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Start and wait
	return cmd.Run()
}

// ExecWithEnvFork spawns a new child process (fork), then in the child does exec
// with the given environment variables (envMap). The parent process waits for
// the child to finish. This does NOT replace the current process.
func ExecWithEnvFork(command string, args []string, envMap map[string]string) error {
	// Gather the existing environment variables.
	oldEnv := os.Environ()

	// Prepare a new environment slice, replacing/adding vars in envMap.
	newEnv := make([]string, 0, len(oldEnv)+len(envMap))
	setVars := make(map[string]bool, len(envMap))

	for _, kv := range oldEnv {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 {
			// Malformed environment variable
			newEnv = append(newEnv, kv)
			continue
		}
		key, val := parts[0], parts[1]
		if newVal, ok := envMap[key]; ok {
			newEnv = append(newEnv, key+"="+newVal)
			setVars[key] = true
		} else {
			newEnv = append(newEnv, key+"="+val)
		}
	}
	// Add any new vars that weren't already set
	for k, v := range envMap {
		if !setVars[k] {
			newEnv = append(newEnv, k+"="+v)
		}
	}

	// Look up absolute path for the command
	absPath, err := exec.LookPath(command)
	if err != nil {
		return fmt.Errorf("failed to look up path for %q: %w", command, err)
	}

	// argv[0] is the command itself, followed by the actual args
	argv := append([]string{absPath}, args...)

	// Build ProcAttr: specify the environment and standard I/O FDs
	procAttr := &syscall.ProcAttr{
		Env: newEnv,
		Files: []uintptr{
			os.Stdin.Fd(),  // Child's stdin
			os.Stdout.Fd(), // Child's stdout
			os.Stderr.Fd(), // Child's stderr
		},
	}

	// Fork+exec: create a child process, in which we exec the shell (or whatever command).
	pid, err := syscall.ForkExec(absPath, argv, procAttr)
	if err != nil {
		return fmt.Errorf("fork+exec failed: %w", err)
	}

	// In the parent process: wait for child to exit.
	var ws syscall.WaitStatus
	_, err = syscall.Wait4(pid, &ws, 0, nil)
	if err != nil {
		return fmt.Errorf("wait4 failed: %w", err)
	}

	if ws.Exited() {
		code := ws.ExitStatus()
		if code != 0 {
			return fmt.Errorf("child exited with status %d", code)
		}
		// child exited normally with status 0
		return nil
	}
	// If it didn't exit normally, handle that
	return fmt.Errorf("child did not exit normally")
}
