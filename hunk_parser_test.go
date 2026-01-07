package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func TestParseFileIntoHunks(t *testing.T) {
	// Open the repository
	repo, err := openRepository()
	if err != nil {
		t.Fatalf("Failed to open repository: %v", err)
	}

	// Use the commit from example-dreamfi.diff
	commitHash := plumbing.NewHash("cae5542d15f7170fec710916384615e4769a7288")
	commitObj, err := repo.CommitObject(commitHash)
	if err != nil {
		// If the commit isn't available, skip the test
		t.Skipf("Commit %s not found, skipping test: %v", commitHash, err)
	}

	parent, err := commitObj.Parent(0)
	if err != nil {
		t.Fatalf("Failed to get parent commit: %v", err)
	}

	parentTree, err := parent.Tree()
	if err != nil {
		t.Fatalf("Failed to get parent tree: %v", err)
	}

	commitTree, err := commitObj.Tree()
	if err != nil {
		t.Fatalf("Failed to get commit tree: %v", err)
	}

	changes, err := parentTree.Diff(commitTree)
	if err != nil {
		t.Fatalf("Failed to get diff: %v", err)
	}

	if len(changes) == 0 {
		t.Fatal("No changes found in commit")
	}

	// Test the first file that has changes
	testFile := "client/packages/shared/src/store/api/apiSlice.ts"
	var targetChange *object.Change
	for _, change := range changes {
		name := change.To.Name
		if name == "" {
			name = change.From.Name
		}
		if name == testFile {
			targetChange = change
			break
		}
	}

	if targetChange == nil {
		t.Fatalf("File '%s' not found in commit", testFile)
	}

	patch, err := targetChange.Patch()
	if err != nil {
		t.Fatalf("Failed to get patch: %v", err)
	}

	filePatches := patch.FilePatches()
	if len(filePatches) == 0 {
		t.Fatal("No file patches found")
	}

	filePatch := filePatches[0]

	// Parse into hunks
	removals, additions, mixed, err := parseFileIntoHunks(filePatch)
	if err != nil {
		t.Fatalf("Failed to parse hunks: %v", err)
	}

	// Print results
	fmt.Printf("\n=== File: %s ===\n", testFile)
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

	// Verify that hunks have the correct flags set
	for _, hunk := range removals {
		if !hunk.IsRemoval || hunk.IsAddition || hunk.IsMixed {
			t.Errorf("Removal hunk has incorrect flags: IsRemoval=%v, IsAddition=%v, IsMixed=%v",
				hunk.IsRemoval, hunk.IsAddition, hunk.IsMixed)
		}
	}

	for _, hunk := range additions {
		if hunk.IsRemoval || !hunk.IsAddition || hunk.IsMixed {
			t.Errorf("Addition hunk has incorrect flags: IsRemoval=%v, IsAddition=%v, IsMixed=%v",
				hunk.IsRemoval, hunk.IsAddition, hunk.IsMixed)
		}
	}

	for _, hunk := range mixed {
		if hunk.IsRemoval || hunk.IsAddition || !hunk.IsMixed {
			t.Errorf("Mixed hunk has incorrect flags: IsRemoval=%v, IsAddition=%v, IsMixed=%v",
				hunk.IsRemoval, hunk.IsAddition, hunk.IsMixed)
		}
	}
}

// TestParseFileIntoHunksWithDiffFile tests parsing from a diff file
func TestParseFileIntoHunksWithDiffFile(t *testing.T) {
	diffPath := "example-dreamfi.diff"
	if _, err := os.Stat(diffPath); os.IsNotExist(err) {
		t.Skipf("Diff file %s not found, skipping test", diffPath)
	}

	// For this test, we would need to parse the diff file into a FilePatch
	// This is more complex because we need to convert the raw diff into go-git's format
	// For now, this test demonstrates the API usage pattern
	t.Skip("Parsing raw diff files into FilePatch requires additional implementation")
}
