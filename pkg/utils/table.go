// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// Row represents a row being built for the TablePrinter.
type Row struct {
	data map[string]string
	tp   *TablePrinter
}

// AddColumn adds a column and its value to the row.
func (r *Row) AddColumn(column, value string) {
	if r.tp.columnWidths != nil {
		if maxWidth, exists := r.tp.columnWidths[column]; exists && len(value) > maxWidth {
			value = value[:maxWidth-3] + "..."
		}
	}
	// if r.tp.truncationFn != nil {
	// 	value = r.tp.truncationFn(column, value)
	// }
	r.data[column] = value
}

// Close adds the row to the TablePrinter.
func (r *Row) Close() {
	r.tp.AddRow(r.data)
}

// TablePrinter manages dynamic columns and rows for printing a table.
type TablePrinter struct {
	columns             []string
	rows                []map[string]string
	truncationFn        func(column, value string) string
	disableDividers     bool
	columnOrder         []string
	columnWidths        map[string]int
	maxTableWidth       int
	maximizeWidthToTerm bool
	defaultWidth        int
}

// TableOption is a function type used for configuring the TablePrinter.
type TableOption func(*TablePrinter)

// WithTruncation sets a truncation function for the TablePrinter.
func WithTruncation(fn func(column, value string) string) TableOption {
	return func(tp *TablePrinter) {
		tp.truncationFn = fn
	}
}

// WithoutDividers disables the horizontal dividers in the table.
func WithoutDividers() TableOption {
	return func(tp *TablePrinter) {
		tp.disableDividers = true
	}
}

// SetMaximizeWidthToTerminal enables automatic resizing of the table to fit the terminal width.
func SetMaximizeWidthToTerminal(fallbackWidth int) TableOption {
	return func(tp *TablePrinter) {
		tp.maximizeWidthToTerm = true
		tp.defaultWidth = fallbackWidth
	}
}

// NewTablePrinter initializes a new TablePrinter instance with optional configurations.
func NewTablePrinter(options ...TableOption) *TablePrinter {
	tp := &TablePrinter{
		columns:             []string{},
		rows:                []map[string]string{},
		columnWidths:        make(map[string]int),
		maxTableWidth:       0,
		maximizeWidthToTerm: false,
		defaultWidth:        80, // Default terminal width if none is set
	}
	for _, opt := range options {
		opt(tp)
	}
	return tp
}

// calculateMaxWidth determines the maximum width to use for the table.
func (tp *TablePrinter) calculateMaxWidth() int {
	if tp.maximizeWidthToTerm {
		termWidth, _, err := term.GetSize(int(os.Stdout.Fd()))
		if err == nil {
			return termWidth
		}
		// Fall back to the default width if the terminal width cannot be determined
		return tp.defaultWidth
	}
	return tp.maxTableWidth
}

// SetColumnWidth sets a specific column's width.
func (tp *TablePrinter) SetColumnWidth(column string, width int) {
	tp.columnWidths[column] = width
}

// SetMaxTableWidth sets the maximum width for the entire table.
func (tp *TablePrinter) SetMaxTableWidth(width int) {
	tp.maxTableWidth = width
}

// NewRow creates a new row for the table.
func (tp *TablePrinter) NewRow() *Row {
	return &Row{
		data: make(map[string]string),
		tp:   tp,
	}
}

// AddRow adds a row to the table. Only specified columns are populated.
func (tp *TablePrinter) AddRow(row map[string]string) {
	// Add columns to the table if they're not already defined
	for col := range row {
		if !tp.columnExists(col) {
			tp.columns = append(tp.columns, col)
		}
	}
	tp.rows = append(tp.rows, row)
}

// SetColumnOrder specifies the order in which columns are printed.
func (tp *TablePrinter) SetColumnOrder(order []string) {
	tp.columnOrder = order
}

// getOrderedColumns returns the columns in the specified order.
// Any columns not included in the order will be added at the end.
func (tp *TablePrinter) getOrderedColumns() []string {
	if tp.columnOrder == nil {
		return tp.columns // Default order
	}

	ordered := []string{}
	seen := map[string]bool{}

	// Add columns in the specified order
	for _, col := range tp.columnOrder {
		if tp.columnExists(col) {
			ordered = append(ordered, col)
			seen[col] = true
		}
	}

	// Add any remaining columns not in the specified order
	for _, col := range tp.columns {
		if !seen[col] {
			ordered = append(ordered, col)
		}
	}

	return ordered
}

// Flush writes the table to stdout.
func (tp *TablePrinter) Flush() error {
	_, err := tp.WriteTo(os.Stdout)
	return err
}

// WriteTo writes the table to the specified writer and returns the number of bytes written.
func (tp *TablePrinter) WriteTo(w io.Writer) (int64, error) {
	orderedColumns := tp.getOrderedColumns()
	tp.maxTableWidth = tp.calculateMaxWidth()
	colWidths := tp.calculateColumnWidths(orderedColumns)

	var totalBytes int64

	// Helper to write to the writer and count bytes
	write := func(data string) error {
		n, err := w.Write([]byte(data))
		totalBytes += int64(n)
		return err
	}

	// Write the header only once
	if !tp.disableDividers {
		if err := tp.writeSeparator(w, orderedColumns, colWidths, write); err != nil {
			return totalBytes, err
		}
	}
	if err := tp.writeRow(w, tp.createHeaderRow(orderedColumns), orderedColumns, colWidths, write); err != nil {
		return totalBytes, err
	}
	if !tp.disableDividers {
		if err := tp.writeSeparator(w, orderedColumns, colWidths, write); err != nil {
			return totalBytes, err
		}
	}

	// Write each row
	for _, row := range tp.rows {
		if err := tp.writeRow(w, row, orderedColumns, colWidths, write); err != nil {
			return totalBytes, err
		}
	}
	if !tp.disableDividers {
		if err := tp.writeSeparator(w, orderedColumns, colWidths, write); err != nil {
			return totalBytes, err
		}
	}

	return totalBytes, nil
}

func (tp *TablePrinter) calculateColumnWidths(orderedColumns []string) map[string]int {
	colWidths := make(map[string]int)

	// Start with the maximum of user-defined widths, header lengths, or content lengths
	for _, col := range orderedColumns {
		if width, ok := tp.columnWidths[col]; ok {
			colWidths[col] = width
		} else {
			colWidths[col] = len(col) // Start with the column header's length
		}
	}

	// Expand column widths based on content
	for _, row := range tp.rows {
		for col, value := range row {
			if len(value) > colWidths[col] && tp.columnWidths[col] == 0 {
				colWidths[col] = len(value)
			}
		}
	}

	// Get the maximum allowed table width
	maxWidth := tp.calculateMaxWidth()

	// Calculate the total width of all columns including separators and padding
	totalWidth := 0
	for _, col := range orderedColumns {
		totalWidth += colWidths[col]
	}
	totalWidth += len(orderedColumns)*3 - 1 // Add separators and padding

	// If the total width exceeds the maximum width, truncate columns proportionally
	if totalWidth > maxWidth {
		excessWidth := totalWidth - maxWidth
		for _, col := range orderedColumns {
			if excessWidth <= 0 {
				break
			}

			// Reduce column width proportionally
			if colWidths[col] > len(col) { // Ensure we don't shrink below the header width
				reduction := min(excessWidth, colWidths[col]-len(col))
				colWidths[col] -= reduction
				excessWidth -= reduction
			}
		}
	} else if totalWidth < maxWidth {
		// Distribute extra space proportionally to fill the table
		remainingSpace := maxWidth - totalWidth
		for _, col := range orderedColumns {
			colWidths[col] += remainingSpace / len(orderedColumns)
		}
	}

	//	fmt.Printf("colWidths: %v\n", colWidths)

	return colWidths
}

// func (tp *TablePrinter) calculateColumnWidths(orderedColumns []string) map[string]int {
// 	colWidths := make(map[string]int)

// 	// Respect user-defined column widths or use header width as the default
// 	for _, col := range orderedColumns {
// 		if width, ok := tp.columnWidths[col]; ok {
// 			colWidths[col] = width
// 		} else {
// 			colWidths[col] = len(col) // Start with the column name's length
// 		}
// 	}

// 	// Adjust column widths based on content
// 	for _, row := range tp.rows {
// 		for col, value := range row {
// 			if len(value) > colWidths[col] && tp.columnWidths[col] == 0 {
// 				colWidths[col] = len(value)
// 			}
// 		}
// 	}

// 	// Adjust for terminal width if maximization is enabled
// 	if tp.maximizeWidthToTerm {
// 		totalWidth := 0
// 		for _, col := range orderedColumns {
// 			totalWidth += colWidths[col]
// 		}

// 		// Account for separators and padding
// 		totalWidth += len(orderedColumns)*3 - 1 // 3 chars per column (space + |) and 1 less separator at the end

// 		// Get the terminal width or use the default
// 		terminalWidth := tp.calculateMaxWidth()

// 		// If total width exceeds the terminal width, scale down proportionally
// 		if totalWidth > terminalWidth {
// 			scaleFactor := float64(terminalWidth) / float64(totalWidth)
// 			for _, col := range orderedColumns {
// 				colWidths[col] = int(float64(colWidths[col]) * scaleFactor)
// 			}
// 		} else if totalWidth < terminalWidth {
// 			// Distribute extra space proportionally
// 			extraSpace := terminalWidth - totalWidth
// 			for _, col := range orderedColumns {
// 				colWidths[col] += extraSpace / len(orderedColumns)
// 			}
// 		}
// 	}

// 	return colWidths
// }

// Remaining methods (writeRow, writeSeparator, etc.) remain unchanged.

func (tp *TablePrinter) columnExists(col string) bool {
	for _, c := range tp.columns {
		if c == col {
			return true
		}
	}
	return false
}

// writeRow writes a single row with the given column widths to the writer.
// func (tp *TablePrinter) writeRow(w io.Writer, row map[string]string, orderedColumns []string, colWidths map[string]int, write func(data string) error) error {
// 	for i, col := range orderedColumns {
// 		value := row[col]
// 		if value == "" {
// 			value = " " // Ensure empty columns still occupy space
// 		}
// 		if err := write(fmt.Sprintf(" %-*s ", colWidths[col], value)); err != nil {
// 			return err
// 		}
// 		if i < len(orderedColumns)-1 {
// 			if err := write("|"); err != nil {
// 				return err
// 			}
// 		}
// 	}
// 	if err := write("\n"); err != nil {
// 		return err
// 	}
// 	return nil
// }

func (tp *TablePrinter) writeRow(w io.Writer, row map[string]string, orderedColumns []string, colWidths map[string]int, write func(data string) error) error {
	for i, col := range orderedColumns {
		value := row[col]

		// Apply truncation function if the value exceeds the column width
		if tp.truncationFn != nil && len(value) > colWidths[col] {
			value = tp.truncationFn(col, value)
		}

		// Ensure empty columns still occupy space
		if value == "" {
			value = " "
		}

		// Write the column value
		if err := write(fmt.Sprintf(" %-*s ", colWidths[col], value)); err != nil {
			return err
		}

		// Write separator if it's not the last column
		if i < len(orderedColumns)-1 {
			if err := write("|"); err != nil {
				return err
			}
		}
	}

	// Write a newline at the end of the row
	if err := write("\n"); err != nil {
		return err
	}

	return nil
}

// writeSeparator writes a horizontal separator line based on column widths to the writer and counts bytes.
func (tp *TablePrinter) writeSeparator(w io.Writer, orderedColumns []string, colWidths map[string]int, write func(data string) error) error {
	for i, col := range orderedColumns {
		if err := write(fmt.Sprintf("-%s-", strings.Repeat("-", colWidths[col]))); err != nil {
			return err
		}
		if i < len(orderedColumns)-1 {
			if err := write("+"); err != nil {
				return err
			}
		}
	}
	if err := write("\n"); err != nil {
		return err
	}
	return nil
}

// createHeaderRow creates a header row using the column names.
func (tp *TablePrinter) createHeaderRow(orderedColumns []string) map[string]string {
	header := make(map[string]string)
	for _, col := range orderedColumns {
		header[col] = col
	}
	return header
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func EllipsisTruncate(column, value string) string {
	const maxLength = 20
	if len(value) > maxLength {
		return value[:maxLength-3] + "..."
	}
	return value
}
