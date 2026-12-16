// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"os"

	"golang.org/x/term"
)

func GetTerminalWidth() (int, error) {
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		return 0, err
	}
	return width, nil
}
