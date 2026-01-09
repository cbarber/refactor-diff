package main

import (
	"testing"
)

func TestScoreAnchor(t *testing.T) {
	tests := []struct {
		name         string
		line         Line
		allLines     []Line
		minScore     float64
		expectHigher bool // If true, expect score > minScore
	}{
		{
			name: "long line with no indentation",
			line: Line{
				Content:    "func (w *TransactionSaveWorker) Work(ctx context.Context, job *river.Job[TransactionSaveJobArgs]) error {",
				Normalized: "func (w *TransactionSaveWorker) Work(ctx context.Context, job *river.Job[TransactionSaveJobArgs]) error {",
			},
			allLines: []Line{
				{Normalized: "func (w *TransactionSaveWorker) Work(ctx context.Context, job *river.Job[TransactionSaveJobArgs]) error {"},
				{Normalized: "return nil"},
			},
			minScore:     0.7,
			expectHigher: true,
		},
		{
			name: "short indented line",
			line: Line{
				Content:    "		return nil",
				Normalized: "return nil",
			},
			allLines: []Line{
				{Normalized: "return nil"},
				{Normalized: "return nil"},
				{Normalized: "return nil"},
			},
			minScore:     0.5,
			expectHigher: false, // Should be lower due to short length, indentation, and repetition
		},
		{
			name: "empty line",
			line: Line{
				Content:    "",
				Normalized: "",
			},
			allLines:     []Line{{Normalized: ""}},
			minScore:     0.0,
			expectHigher: false,
		},
		{
			name: "unique medium-length line with some indentation",
			line: Line{
				Content:    "	type TransactionSaveJobArgs struct {",
				Normalized: "type TransactionSaveJobArgs struct {",
			},
			allLines: []Line{
				{Normalized: "type TransactionSaveJobArgs struct {"},
				{Normalized: "return nil"},
			},
			minScore:     0.5,
			expectHigher: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candidate := scoreAnchor(tt.line, 0, tt.allLines)

			if tt.expectHigher && candidate.Score <= tt.minScore {
				t.Errorf("Expected score > %.2f, got %.2f", tt.minScore, candidate.Score)
			}
			if !tt.expectHigher && candidate.Score > tt.minScore {
				t.Errorf("Expected score <= %.2f, got %.2f", tt.minScore, candidate.Score)
			}

			t.Logf("Score: %.2f (length=%d, spaces=%d, uniqueness=%.2f)",
				candidate.Score, candidate.Length, candidate.LeadingSpaces, candidate.UniquenessScore)
		})
	}
}

func TestExpandMatch(t *testing.T) {
	// Create two hunks with a matching section
	removalHunk := &Hunk{
		Lines: []Line{
			{Content: "package main", Normalized: "package main"},
			{Content: "import (", Normalized: "import ("},
			{Content: "func Worker() {", Normalized: "func Worker() {"},
			{Content: "	client := riverpro.ClientFromContext[pgx.Tx](ctx)", Normalized: "client := riverpro.ClientFromContext[pgx.Tx](ctx)"},
			{Content: "	return nil", Normalized: "return nil"},
			{Content: "}", Normalized: "}"},
		},
	}

	additionHunk := &Hunk{
		Lines: []Line{
			{Content: "package work", Normalized: "package work"},
			{Content: "import (", Normalized: "import ("},
			{Content: "func Worker() {", Normalized: "func Worker() {"},
			{Content: "	client := riverpro.ClientFromContext[*sql.Tx](ctx)", Normalized: "client := riverpro.ClientFromContext[*sql.Tx](ctx)"},
			{Content: "	return nil", Normalized: "return nil"},
			{Content: "}", Normalized: "}"},
		},
	}

	// Anchor on "func Worker() {" which is index 2 in both
	usedRemoval := make(map[int]bool)
	usedAddition := make(map[int]bool)

	section := expandMatch(removalHunk, additionHunk, 2, 2, usedRemoval, usedAddition)

	// Expansion will include "import (" since it matches (70% threshold)
	// Should match lines 1-5 (import through closing brace)
	// Package line differs so it stops there
	if section.RemovalStart != 1 {
		t.Errorf("Expected RemovalStart=1, got %d", section.RemovalStart)
	}
	if section.RemovalEnd != 5 {
		t.Errorf("Expected RemovalEnd=5, got %d", section.RemovalEnd)
	}
	if section.AdditionStart != 1 {
		t.Errorf("Expected AdditionStart=1, got %d", section.AdditionStart)
	}
	if section.AdditionEnd != 5 {
		t.Errorf("Expected AdditionEnd=5, got %d", section.AdditionEnd)
	}

	t.Logf("Matched section: removal[%d:%d] → addition[%d:%d], score=%.2f",
		section.RemovalStart, section.RemovalEnd, section.AdditionStart, section.AdditionEnd, section.MatchScore)
}

func TestMatchHunksWithAnchors_SimpleCrossFileMove(t *testing.T) {
	// Simulate code moved from one file to another
	removalHunk := &Hunk{
		Lines: []Line{
			{Content: "func TransactionSaveWorker() error {", Normalized: "func TransactionSaveWorker() error {"},
			{Content: "	client := riverpro.ClientFromContext[pgx.Tx](ctx)", Normalized: "client := riverpro.ClientFromContext[pgx.Tx](ctx)"},
			{Content: "	return nil", Normalized: "return nil"},
			{Content: "}", Normalized: "}"},
		},
	}

	additionHunk := &Hunk{
		Lines: []Line{
			{Content: "func TransactionSaveWorker() error {", Normalized: "func TransactionSaveWorker() error {"},
			{Content: "	client := riverpro.ClientFromContext[pgx.Tx](ctx)", Normalized: "client := riverpro.ClientFromContext[pgx.Tx](ctx)"},
			{Content: "	return nil", Normalized: "return nil"},
			{Content: "}", Normalized: "}"},
		},
	}

	sections := matchHunksWithAnchors([]*Hunk{removalHunk}, []*Hunk{additionHunk})

	if len(sections) != 1 {
		t.Fatalf("Expected 1 matched section, got %d", len(sections))
	}

	section := sections[0]
	if section.MatchScore < 1.0 {
		t.Errorf("Expected perfect match (1.0), got %.2f", section.MatchScore)
	}

	// Should match entire hunk
	if section.RemovalEnd-section.RemovalStart+1 != 4 {
		t.Errorf("Expected 4 lines matched, got %d", section.RemovalEnd-section.RemovalStart+1)
	}

	t.Logf("Found cross-file match: %d lines, score=%.2f", section.RemovalEnd-section.RemovalStart+1, section.MatchScore)
}

func TestMatchHunksWithAnchors_PartialMatch(t *testing.T) {
	// Large hunk with only partial match
	// Note: The client line has a subtle change that causes low fuzzy match score
	// So expansion will stop before including it
	removalHunk := &Hunk{
		Lines: []Line{
			{Content: "func UnrelatedFunction1() {", Normalized: "func UnrelatedFunction1() {"},
			{Content: "	doSomething()", Normalized: "doSomething()"},
			{Content: "}", Normalized: "}"},
			{Content: "func TransactionSaveWorker() error {", Normalized: "func TransactionSaveWorker() error {"}, // This should match
			{Content: "	ctx := context.Background()", Normalized: "ctx := context.Background()"},
			{Content: "	client := riverpro.Client(ctx)", Normalized: "client := riverpro.Client(ctx)"},
			{Content: "	return nil", Normalized: "return nil"},
			{Content: "}", Normalized: "}"},
			{Content: "func UnrelatedFunction2() {", Normalized: "func UnrelatedFunction2() {"},
			{Content: "	doSomethingElse()", Normalized: "doSomethingElse()"},
			{Content: "}", Normalized: "}"},
		},
	}

	additionHunk := &Hunk{
		Lines: []Line{
			{Content: "func TransactionSaveWorker() error {", Normalized: "func TransactionSaveWorker() error {"},
			{Content: "	ctx := context.Background()", Normalized: "ctx := context.Background()"},
			{Content: "	client := riverpro.NewClient(ctx)", Normalized: "client := riverpro.NewClient(ctx)"}, // Changed: Client → NewClient
			{Content: "	return nil", Normalized: "return nil"},
			{Content: "}", Normalized: "}"},
		},
	}

	sections := matchHunksWithAnchors([]*Hunk{removalHunk}, []*Hunk{additionHunk})

	// The algorithm may find multiple sections if there are multiple anchors
	// What matters is that we find the TransactionSaveWorker section
	if len(sections) == 0 {
		t.Fatalf("Expected at least 1 matched section, got %d", len(sections))
	}

	// Find the section that includes TransactionSaveWorker (should be the largest)
	var mainSection *MatchedSection
	for i := range sections {
		sectionSize := sections[i].RemovalEnd - sections[i].RemovalStart + 1
		if mainSection == nil || sectionSize > (mainSection.RemovalEnd-mainSection.RemovalStart+1) {
			mainSection = &sections[i]
		}
	}

	// Should match the TransactionSaveWorker section (lines 3-7 in removal)
	if mainSection.RemovalStart > 3 {
		t.Errorf("Expected RemovalStart <= 3, got %d", mainSection.RemovalStart)
	}
	if mainSection.RemovalEnd < 3 {
		t.Errorf("Expected RemovalEnd >= 3 (at least the function signature), got %d", mainSection.RemovalEnd)
	}

	// The section should include at least the function signature and first line
	sectionSize := mainSection.RemovalEnd - mainSection.RemovalStart + 1
	if sectionSize < 2 {
		t.Errorf("Expected at least 2 lines matched, got %d", sectionSize)
	}

	t.Logf("Found partial match: removal[%d:%d] → addition[%d:%d], score=%.2f, %d lines",
		mainSection.RemovalStart, mainSection.RemovalEnd, mainSection.AdditionStart, mainSection.AdditionEnd,
		mainSection.MatchScore, sectionSize)
}

func TestMatchHunksWithAnchors_NoMatch(t *testing.T) {
	removalHunk := &Hunk{
		Lines: []Line{
			{Content: "func CompletelyDifferentFunction() {", Normalized: "func CompletelyDifferentFunction() {"},
			{Content: "	x := 1", Normalized: "x := 1"},
			{Content: "}", Normalized: "}"},
		},
	}

	additionHunk := &Hunk{
		Lines: []Line{
			{Content: "func AnotherUnrelatedFunction() {", Normalized: "func AnotherUnrelatedFunction() {"},
			{Content: "	y := 2", Normalized: "y := 2"},
			{Content: "}", Normalized: "}"},
		},
	}

	sections := matchHunksWithAnchors([]*Hunk{removalHunk}, []*Hunk{additionHunk})

	// The closing braces "}" might match since they're identical
	// But the meaningful lines (function signatures and body) should not match
	// So we accept 0 or 1 sections (if 1, it should be just the closing brace)
	if len(sections) > 1 {
		t.Errorf("Expected 0-1 matched sections, got %d", len(sections))
	}

	if len(sections) == 1 {
		// If there's a match, it should be very small (just closing brace)
		matchedLines := sections[0].RemovalEnd - sections[0].RemovalStart + 1
		if matchedLines > 1 {
			t.Errorf("Expected tiny match (closing brace), got %d lines", matchedLines)
		}
		t.Logf("Found minimal match: %d line(s)", matchedLines)
	} else {
		t.Log("Correctly identified no matches")
	}
}

func TestNormalizeWhitespace(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "UserId    string",
			expected: "UserId string",
		},
		{
			input:    "  	UserId       string  	",
			expected: "UserId string",
		},
		{
			input:    "func     Foo(x   int)",
			expected: "func Foo(x int)",
		},
	}

	for _, tt := range tests {
		result := normalizeWhitespace(tt.input)
		if result != tt.expected {
			t.Errorf("normalizeWhitespace(%q) = %q, want %q", tt.input, result, tt.expected)
		}
	}
}
