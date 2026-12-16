// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestNewTranscript verifies that a new TranscriptAdapter has one transcript with no entries.
func TestTranscriptNewTranscript(t *testing.T) {
	adapter := NewTranscript()
	if adapter == nil {
		t.Fatal("NewTranscript returned nil")
	}

	if len(adapter.transcripts) != 1 {
		t.Errorf("expected 1 transcript, got %d", len(adapter.transcripts))
	}

	transcript := adapter.Transcript()
	if transcript == nil {
		t.Fatal("Transcript() returned nil")
	}

	if len(transcript.Entries) != 0 {
		t.Errorf("expected 0 entries, got %d", len(transcript.Entries))
	}
}

// TestTranscriptOptMaxEntries verifies that the max entries option is honored and excess entries are truncated.
func TestTranscriptTranscriptOptMaxEntries(t *testing.T) {
	const maxEntries = 3
	adapter := NewTranscript(TranscriptOptMaxEntries(maxEntries))

	// Add more entries than maxEntries.
	for i := 0; i < 5; i++ {
		adapter.AddEntry(fmt.Sprintf("Entry %d", i))
	}

	transcript := adapter.Transcript()
	if len(transcript.Entries) != maxEntries {
		t.Errorf("expected transcript to have %d entries, got %d", maxEntries, len(transcript.Entries))
	}

	// The remaining entries should be the last maxEntries entries.
	for i, entry := range transcript.Entries {
		expected := fmt.Sprintf("Entry %d", i+2) // Expect entries 2,3,4 to remain.
		if entry.Message != expected {
			t.Errorf("expected message %q, got %q", expected, entry.Message)
		}
	}
}

// TestTranscriptAttach creates a transcript with extra entries and then attaches it,
// expecting it to be truncated to the adapter's maxEntries.
// func TestTranscriptAttach(t *testing.T) {
// 	// Create a transcript with 10 entries.
// 	transcript := &Transcript{
// 		Entries: make([]*Entry, 0, 20),
// 	}
// 	for i := 0; i < 10; i++ {
// 		transcript.Entries = append(transcript.Entries, &Entry{
// 			Message: fmt.Sprintf("Message %d", i),
// 			Time:    timestamppb.New(time.Now()),
// 		})
// 	}

// 	const maxEntries = 5
// 	adapter := TranscriptAttach(transcript, TranscriptOptMaxEntries(maxEntries))
// 	if len(transcript.Entries) != maxEntries {
// 		t.Errorf("expected transcript to be truncated to %d entries, got %d", maxEntries, len(transcript.Entries))
// 	}

// 	// Check that the transcript contains the last maxEntries messages.
// 	for i, entry := range transcript.Entries {
// 		expected := fmt.Sprintf("Message %d", i+5) // Expect messages 5,6,7,8,9.
// 		if entry.Message != expected {
// 			t.Errorf("expected message %q, got %q", expected, entry.Message)
// 		}
// 	}
// }

// TestAttachTranscript verifies that additional transcripts can be attached and that new entries are added to all.
func TestTranscriptAttachTranscript(t *testing.T) {
	adapter := NewTranscript()

	// Create a second transcript (empty).
	secondTranscript := &Transcript{
		Entries: make([]*Entry, 0, 20),
	}
	adapter.AttachTranscript(secondTranscript)

	if len(adapter.Transcripts()) != 2 {
		t.Errorf("expected 2 transcripts, got %d", len(adapter.Transcripts()))
	}

	// Add an entry; it should be appended to both transcripts.
	adapter.AddEntry("Hello")
	for i, tr := range adapter.Transcripts() {
		if len(tr.Entries) != 1 {
			t.Errorf("transcript %d expected to have 1 entry, got %d", i, len(tr.Entries))
		}
		if tr.Entries[0].Message != "Hello" {
			t.Errorf("transcript %d expected message %q, got %q", i, "Hello", tr.Entries[0].Message)
		}
	}
}

// TestAddEntryWithTime checks that an entry with a specified time is added correctly.
func TestTranscriptAddEntryWithTime(t *testing.T) {
	adapter := NewTranscript()
	testTime := time.Date(2025, time.February, 21, 15, 0, 0, 0, time.UTC)
	adapter.AddEntryWithTime("Timed Entry", testTime)

	transcript := adapter.Transcript()
	if len(transcript.Entries) != 1 {
		t.Errorf("expected 1 entry, got %d", len(transcript.Entries))
	}

	entry := transcript.Entries[0]
	if !entry.Time.AsTime().Equal(testTime) {
		t.Errorf("expected entry time %v, got %v", testTime, entry.Time.AsTime())
	}
}

// TestPrintfAndErrorf ensures that Printf and Errorf add entries with correct formatting and error flag.
func TestTranscriptPrintfAndErrorf(t *testing.T) {
	adapter := NewTranscript()
	adapter.SetDebugLevel(2)
	adapter.Printf("Hello %s", "World")
	adapter.Errorf("Error %d", 404)
	adapter.Debugf("Debug %s", "Message")
	adapter.Debug2f("Debug2 %s", "Message")

	transcript := adapter.Transcript()
	if len(transcript.Entries) != 4 {
		t.Errorf("expected 4 entries, got %d", len(transcript.Entries))
	}

	entry1 := transcript.Entries[0]
	if entry1.Message != "Hello World" {
		t.Errorf("expected first entry 'Hello World', got %q", entry1.Message)
	}
	if entry1.IsError {
		t.Errorf("expected first entry to not be error, but it is flagged as error")
	}

	entry2 := transcript.Entries[1]
	if entry2.Message != "Error 404" {
		t.Errorf("expected second entry 'Error 404', got %q", entry2.Message)
	}
	if !entry2.IsError {
		t.Errorf("expected second entry to be error, but it is not flagged as error")
	}

	entry3 := transcript.Entries[2]
	if entry3.Message != "Debug Message" {
		t.Errorf("expected third entry 'Debug Message', got %q", entry3.Message)
	}
	if entry3.DebugLevel != 1 {
		t.Errorf("expected third entry to have debug level 1, got %d", entry3.DebugLevel)
	}

	entry4 := transcript.Entries[3]
	if entry4.Message != "Debug2 Message" {
		t.Errorf("expected fourth entry 'Debug2 Message', got %q", entry4.Message)
	}
	if entry4.DebugLevel != 2 {
		t.Errorf("expected fourth entry to have debug level 2, got %d", entry4.DebugLevel)
	}
}

// TestStringMethods checks that the String, PrettyString, and PrettyStringANSI methods
// produce output containing the expected entry messages.
func TestTranscriptStringMethods(t *testing.T) {
	adapter := NewTranscript()
	adapter.AddEntry("First")
	adapter.Errorf("Second Error")

	str := adapter.String()
	if !strings.Contains(str, "First") || !strings.Contains(str, "Second Error") {
		t.Errorf("String() output missing expected entries: %s", str)
	}

	prettyStr := adapter.PrettyString()
	if !strings.Contains(prettyStr, "ERR>") {
		t.Errorf("PrettyString() output missing error indicator: %s", prettyStr)
	}

	prettyANSI := adapter.PrettyStringANSI()
	if !strings.Contains(prettyANSI, "ERR>") {
		t.Errorf("PrettyStringANSI() output missing error indicator: %s", prettyANSI)
	}
}
