// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"strings"
	"sync"
	"time"

	timestamppb "google.golang.org/protobuf/types/known/timestamppb"
)

// DefaultMaxEntries is the default maximum capacity if none is specified.
const DefaultMaxEntries = 100

// Transcript holds a list of Entries. It is assumed to be defined elsewhere.
// type Transcript struct {
//     Entries []*Entry
// }
//
// type Entry struct {
//     Message string
//     Time    *timestamppb.Timestamp
//     IsError bool
// }
//
// func (e *Entry) String() string {
//     // Assume a reasonable string representation.
//     return fmt.Sprintf("%s: %s", e.Time.AsTime().Format(time.RFC3339), e.Message)
// }

// TranscriptAdapter now holds a slice of transcripts.
type TranscriptAdapter struct {
	mu          *sync.RWMutex
	transcripts []*Transcript
	maxEntries  int
	debugLevel  int
}

// TranscriptOpt is a functional option for configuring a TranscriptAdapter.
type TranscriptOpt func(*TranscriptAdapter)

// TranscriptOptMaxEntries sets a maximum number of entries in each transcript.
func TranscriptOptMaxEntries(n int) TranscriptOpt {
	return func(t *TranscriptAdapter) {
		if n <= 0 {
			n = DefaultMaxEntries
		}
		t.maxEntries = n
	}
}

// TranscriptOptDebugLevel sets a debug level for the TranscriptAdapter.
func TranscriptOptDebugLevel(n int) TranscriptOpt {
	return func(t *TranscriptAdapter) {
		t.debugLevel = n
	}
}

// NewTranscript creates a new TranscriptAdapter with one freshly allocated Transcript.
func NewTranscript(opts ...TranscriptOpt) *TranscriptAdapter {
	adapter := &TranscriptAdapter{
		mu:         &sync.RWMutex{},
		maxEntries: DefaultMaxEntries,
		transcripts: []*Transcript{
			{
				// Pre-allocate some capacity if you expect many entries.
				Entries: make([]*Entry, 0, 20),
			},
		},
	}
	// Apply options
	for _, opt := range opts {
		opt(adapter)
	}
	// Pre-allocate the slice capacity based on maxEntries.
	adapter.transcripts[0].Entries = make([]*Entry, 0, adapter.maxEntries)

	return adapter
}

// TranscriptAttach wraps an existing Transcript (e.g., one deserialized from protobuf)
// into a new TranscriptAdapter. The adapter will have that transcript as its first (and,
// initially, only) transcript. If the transcript exceeds maxEntries, it is truncated.
func TranscriptAttach(t *Transcript, opts ...TranscriptOpt) *TranscriptAdapter {
	adapter := &TranscriptAdapter{
		mu:          &sync.RWMutex{},
		transcripts: []*Transcript{t},
		maxEntries:  DefaultMaxEntries,
	}

	// Apply options
	for _, opt := range opts {
		opt(adapter)
	}

	adapter.ensureCapacityForTranscript(t)
	return adapter
}

// AttachTranscript appends an additional transcript to the adapter.
// Future log messages will be appended to all transcripts.
func (t *TranscriptAdapter) AttachTranscript(transcript *Transcript) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.transcripts = append(t.transcripts, transcript)
	t.ensureCapacityForTranscript(transcript)
}

// ensureCapacityForTranscript truncates the transcript's entries if needed.
func (t *TranscriptAdapter) ensureCapacityForTranscript(tr *Transcript) {
	if len(tr.Entries) > t.maxEntries {
		excess := len(tr.Entries) - t.maxEntries
		tr.Entries = tr.Entries[excess:]
	}
}

// AddEntry safely appends a new timestamped entry (with the given message) to every transcript.
func (t *TranscriptAdapter) AddEntry(message string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := timestamppb.New(time.Now())
	for _, tr := range t.transcripts {
		tr.Entries = append(tr.Entries, &Entry{
			Message: message,
			Time:    now,
		})
		t.ensureCapacityForTranscript(tr)
	}
}

// AddEntryWithTime safely appends a new entry with a custom time to every transcript.
func (t *TranscriptAdapter) AddEntryWithTime(message string, tm time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()

	ts := timestamppb.New(tm)
	for _, tr := range t.transcripts {
		tr.Entries = append(tr.Entries, &Entry{
			Message: message,
			Time:    ts,
		})
		t.ensureCapacityForTranscript(tr)
	}
}

// Printf formats according to a format specifier and appends the result as an entry to every transcript.
func (t *TranscriptAdapter) Printf(format string, args ...interface{}) {
	t.mu.Lock()
	defer t.mu.Unlock()

	message := fmt.Sprintf(format, args...)
	now := timestamppb.New(time.Now())
	for _, tr := range t.transcripts {
		tr.Entries = append(tr.Entries, &Entry{
			Message: message,
			Time:    now,
		})
		t.ensureCapacityForTranscript(tr)
	}
}

// Errorf formats according to a format specifier and appends the result as an error entry to every transcript.
func (t *TranscriptAdapter) Errorf(format string, args ...interface{}) {
	t.mu.Lock()
	defer t.mu.Unlock()

	message := fmt.Sprintf(format, args...)
	now := timestamppb.New(time.Now())
	for _, tr := range t.transcripts {
		tr.Entries = append(tr.Entries, &Entry{
			Message: message,
			Time:    now,
			IsError: true,
		})
		t.ensureCapacityForTranscript(tr)
	}
}

func (t *TranscriptAdapter) Debugf(format string, args ...interface{}) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.debugLevel > 0 {
		message := fmt.Sprintf(format, args...)
		now := timestamppb.New(time.Now())
		for _, tr := range t.transcripts {
			tr.Entries = append(tr.Entries, &Entry{
				Message:    message,
				Time:       now,
				DebugLevel: 1,
			})
			t.ensureCapacityForTranscript(tr)
		}
	}
}

func (t *TranscriptAdapter) Debug2f(format string, args ...interface{}) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.debugLevel > 1 {
		message := fmt.Sprintf(format, args...)
		now := timestamppb.New(time.Now())
		for _, tr := range t.transcripts {
			tr.Entries = append(tr.Entries, &Entry{
				Message:    message,
				Time:       now,
				DebugLevel: 2,
			})
			t.ensureCapacityForTranscript(tr)
		}
	}
}

// String returns a simple string representation of all transcripts.
func (t *TranscriptAdapter) String() string {
	t.mu.RLock()
	defer t.mu.RUnlock()

	if len(t.transcripts) == 0 {
		return "No transcripts available."
	}

	transcript := t.transcripts[0]

	var entries []string
	for _, entry := range transcript.Entries {
		entries = append(entries, entry.String())
	}

	return fmt.Sprintf("Transcript{Entries: %v}", entries)
}

// PrettyString returns a human-readable representation of all transcripts.
func (t *TranscriptAdapter) PrettyString() string {
	t.mu.RLock()
	defer t.mu.RUnlock()

	if len(t.transcripts) == 0 {
		return "No transcripts available."
	}

	transcript := t.transcripts[0]

	var sb strings.Builder
	for n, entry := range transcript.Entries {
		if entry.IsError {
			sb.WriteString(fmt.Sprintf("%d : %s ERR> %s\n", n, entry.Time.AsTime().Format(time.RFC3339), entry.Message))
		} else {
			if entry.DebugLevel > 0 {
				if entry.DebugLevel == 1 {
					sb.WriteString(fmt.Sprintf("%d : %s DBG> %s\n", n, entry.Time.AsTime().Format(time.RFC3339), entry.Message))
				} else {
					sb.WriteString(fmt.Sprintf("%d : %s DB%d> %s\n", n, entry.Time.AsTime().Format(time.RFC3339), entry.DebugLevel, entry.Message))
				}
			} else {
				sb.WriteString(fmt.Sprintf("%d : %s > %s\n", n, entry.Time.AsTime().Format(time.RFC3339), entry.Message))
			}

		}
	}

	return sb.String()
}

// PrettyStringANSI returns a colorized human-readable representation of all transcripts.
func (t *TranscriptAdapter) PrettyStringANSI() string {
	t.mu.RLock()
	defer t.mu.RUnlock()

	var sb strings.Builder
	const redColor = "\033[31m"
	// const greenColor = "\033[32m" // unused
	const blueColor = "\033[34m"
	const resetColor = "\033[0m"

	if len(t.transcripts) == 0 {
		return "No transcripts available."
	}

	transcript := t.transcripts[0]

	for n, entry := range transcript.Entries {
		if entry.IsError {
			sb.WriteString(fmt.Sprintf("%d : %s %sERR>%s %s\n",
				n,
				entry.Time.AsTime().Format(time.RFC3339),
				redColor,   // Start red
				resetColor, // Reset to default
				entry.Message,
			))
		} else {
			if entry.DebugLevel > 0 {
				if entry.DebugLevel == 1 {
					sb.WriteString(fmt.Sprintf("%d : %s %sDBG>%s %s\n",
						n,
						entry.Time.AsTime().Format(time.RFC3339),
						blueColor,
						resetColor,
						entry.Message,
					))
				} else {
					sb.WriteString(fmt.Sprintf("%d : %s %sDB%d>%s %s\n",
						n,
						entry.Time.AsTime().Format(time.RFC3339),
						blueColor,
						entry.DebugLevel,
						resetColor,
						entry.Message,
					))
				}
			} else {
				sb.WriteString(fmt.Sprintf("%d : %s > %s\n",
					n,
					entry.Time.AsTime().Format(time.RFC3339),
					entry.Message,
				))
			}
		}
	}

	return sb.String()
}

func (t *TranscriptAdapter) DebugLevel() int {
	t.mu.RLock()
	defer t.mu.RUnlock()

	return t.debugLevel
}

func (t *TranscriptAdapter) SetDebugLevel(level int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.debugLevel = level
}

func (t *TranscriptAdapter) Transcript() *Transcript {
	t.mu.RLock()
	defer t.mu.RUnlock()

	if len(t.transcripts) == 0 {
		return nil
	}

	return t.transcripts[0]
}

// Transcripts returns all transcripts attached to the adapter.
func (t *TranscriptAdapter) Transcripts() []*Transcript {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.transcripts
}

type TranscriptPrinter interface {
	Errorf(format string, args ...interface{})
	Printf(format string, args ...interface{})
	Debugf(format string, args ...interface{})
	Debug2f(format string, args ...interface{})
	DebugLevel() int
	SetDebugLevel(level int)
}

// a do-nothing transcript printer
type NoopTranscriptPrinter struct{}

func (t *NoopTranscriptPrinter) Errorf(format string, args ...interface{})  {}
func (t *NoopTranscriptPrinter) Printf(format string, args ...interface{})  {}
func (t *NoopTranscriptPrinter) Debugf(format string, args ...interface{})  {}
func (t *NoopTranscriptPrinter) Debug2f(format string, args ...interface{}) {}
func (t *NoopTranscriptPrinter) DebugLevel() int                            { return 0 }
func (t *NoopTranscriptPrinter) SetDebugLevel(level int)                    {}

// a simeple 'tee' interface to duplicate prints
// across multiple transcripts adapters at the same time
type TranscriptPrinterTee struct {
	transcripts   []TranscriptPrinter
	debugLevel    int
	debuglevelset bool
}

func NewTranscriptPrinterTee(adapters ...TranscriptPrinter) *TranscriptPrinterTee {
	return &TranscriptPrinterTee{
		transcripts: adapters,
	}
}

func (t *TranscriptPrinterTee) AttachPrinter(transcript TranscriptPrinter) {
	t.transcripts = append(t.transcripts, transcript)
}

func (t *TranscriptPrinterTee) Printf(format string, args ...interface{}) {
	for _, tr := range t.transcripts {
		tr.Printf(format, args...)
	}
}

func (t *TranscriptPrinterTee) Errorf(format string, args ...interface{}) {
	for _, tr := range t.transcripts {
		tr.Errorf(format, args...)
	}
}

func (t *TranscriptPrinterTee) Debugf(format string, args ...interface{}) {
	if t.debugLevel > 0 || !t.debuglevelset {
		for _, tr := range t.transcripts {
			tr.Debugf(format, args...)
		}
	}
}

func (t *TranscriptPrinterTee) Debug2f(format string, args ...interface{}) {
	if t.debugLevel > 1 || !t.debuglevelset {
		for _, tr := range t.transcripts {
			tr.Debug2f(format, args...)
		}
	}
}

func (t *TranscriptPrinterTee) DebugLevel() int {
	return t.debugLevel
}

func (t *TranscriptPrinterTee) SetDebugLevel(level int) {
	t.debugLevel = level
	t.debuglevelset = true
}
