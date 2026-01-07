package main

import (
	"fmt"

	"github.com/go-git/go-git/v5/plumbing/format/diff"
)

// DemoParseFileIntoHunks demonstrates the parseFileIntoHunks function
// This can be called from a main function or test to see how it works
func DemoParseFileIntoHunks(filePatch diff.FilePatch) {
	removals, additions, mixed, err := parseFileIntoHunks(filePatch)
	if err != nil {
		fmt.Printf("Error parsing hunks: %v\n", err)
		return
	}

	from, to := filePatch.Files()
	fromPath := "unknown"
	toPath := "unknown"
	if from != nil {
		fromPath = from.Path()
	}
	if to != nil {
		toPath = to.Path()
	}

	fmt.Printf("\n=== File: %s -> %s ===\n", fromPath, toPath)
	fmt.Printf("Removal-only hunks: %d\n", len(removals))
	fmt.Printf("Addition-only hunks: %d\n", len(additions))
	fmt.Printf("Mixed hunks: %d\n", len(mixed))

	// Print details of each category
	if len(removals) > 0 {
		fmt.Println("\n--- Removal-only hunks ---")
		for i, hunk := range removals {
			fmt.Printf("Hunk %d (start line: %d, %d lines):\n", i+1, hunk.StartLine, len(hunk.Lines))
			for _, line := range hunk.Lines {
				fmt.Printf("  -%s\n", line.Content)
			}
		}
	}

	if len(additions) > 0 {
		fmt.Println("\n--- Addition-only hunks ---")
		for i, hunk := range additions {
			fmt.Printf("Hunk %d (start line: %d, %d lines):\n", i+1, hunk.StartLine, len(hunk.Lines))
			for _, line := range hunk.Lines {
				fmt.Printf("  +%s\n", line.Content)
			}
		}
	}

	if len(mixed) > 0 {
		fmt.Println("\n--- Mixed hunks ---")
		for i, hunk := range mixed {
			fmt.Printf("Hunk %d (start line: %d, %d lines):\n", i+1, hunk.StartLine, len(hunk.Lines))
			for _, line := range hunk.Lines {
				fmt.Printf("   %s\n", line.Content)
			}
		}
	}

	fmt.Println()
}
