package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "removes leading whitespace",
			input:    "    hello world",
			expected: "hello world",
		},
		{
			name:     "removes trailing whitespace",
			input:    "hello world    ",
			expected: "hello world",
		},
		{
			name:     "removes both leading and trailing",
			input:    "   hello world   ",
			expected: "hello world",
		},
		{
			name:     "collapses internal whitespace",
			input:    "hello    world",
			expected: "hello world",
		},
		{
			name:     "handles tabs",
			input:    "\t\thello world\t\t",
			expected: "hello world",
		},
		{
			name:     "handles empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "handles whitespace-only string",
			input:    "    ",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := normalize(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestColorize(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		color    string
		noColor  bool
		expected string
	}{
		{
			name:     "with color enabled",
			text:     "hello",
			color:    colorRed,
			noColor:  false,
			expected: "\033[31mhello\033[0m",
		},
		{
			name:     "with color disabled",
			text:     "hello",
			color:    colorRed,
			noColor:  true,
			expected: "hello",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Save and restore the global noColor flag
			oldNoColor := noColor
			defer func() { noColor = oldNoColor }()

			noColor = tt.noColor
			result := colorize(tt.text, tt.color)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestFuzzyMatchScore(t *testing.T) {
	tests := []struct {
		name      string
		s1        string
		s2        string
		expected  float64
		threshold float64 // minimum expected
	}{
		{
			name:      "identical strings",
			s1:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			s2:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			expected:  1.0,
			threshold: 1.0,
		},
		{
			name:      "whitespace differences only",
			s1:        "client  :=  riverpro.ClientFromContext[pgx.Tx](ctx)",
			s2:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			expected:  1.0,
			threshold: 1.0,
		},
		{
			name:      "sql.Tx bug - high similarity with small difference",
			s1:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			s2:        "client := riverpro.ClientFromContext[*sql.Tx](ctx)",
			expected:  0.9,
			threshold: 0.85,
		},
		{
			name:      "type rename - high similarity",
			s1:        "export type HandlerCardAcceptor = {",
			s2:        "export type LedgerCardAcceptor = {",
			expected:  0.9,
			threshold: 0.85,
		},
		{
			name:      "completely different",
			s1:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			s2:        "if err != nil { return err }",
			expected:  0.2,
			threshold: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			score := fuzzyMatchScore(tt.s1, tt.s2)
			t.Logf("Score: %.2f", score)
			assert.GreaterOrEqual(t, score, tt.threshold, "Score should be at least threshold")
			if tt.expected == 1.0 {
				assert.Equal(t, 1.0, score, "Should be perfect match")
			}
		})
	}
}
