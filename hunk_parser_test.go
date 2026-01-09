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

// TestParseRawDiffIntoHunks tests parsing hunks from a raw unified diff file
func TestParseRawDiffIntoHunks(t *testing.T) {
	diffPath := "example-dreamfi.diff"
	if _, err := os.Stat(diffPath); os.IsNotExist(err) {
		t.Skipf("Diff file %s not found, skipping test", diffPath)
	}

	content, err := os.ReadFile(diffPath)
	if err != nil {
		t.Fatalf("Failed to read diff file: %v", err)
	}

	// Test parsing the apiSlice.ts file
	sourceFile := "client/packages/shared/src/store/api/apiSlice.ts"
	destFile := "client/packages/shared/src/store/api/apiSlice.ts"

	removals, additions, mixed, err := parseRawDiffIntoHunks(string(content), sourceFile, destFile)
	if err != nil {
		t.Fatalf("Failed to parse hunks: %v", err)
	}

	// Print results
	fmt.Printf("\n=== File: %s ===\n", sourceFile)
	fmt.Printf("Removal-only hunks: %d\n", len(removals))
	fmt.Printf("Addition-only hunks: %d\n", len(additions))
	fmt.Printf("Mixed hunks: %d\n", len(mixed))

	// The example-dreamfi.diff has multiple @@ sections for this file
	// We should detect multiple hunks, not just one giant hunk
	totalHunks := len(removals) + len(additions) + len(mixed)
	if totalHunks == 0 {
		t.Error("Expected at least one hunk, got zero")
	}

	// We expect multiple hunks for this file (it has 3 @@ sections)
	if totalHunks < 3 {
		t.Errorf("Expected at least 3 hunks based on @@ sections, got %d", totalHunks)
	}

	// Print details of each category
	if len(removals) > 0 {
		fmt.Println("\n--- Removal-only hunks ---")
		for i, hunk := range removals {
			fmt.Printf("Hunk %d (start line: %d, %d lines):\n", i+1, hunk.StartLine, len(hunk.Lines))
			for _, line := range hunk.Lines[:min(3, len(hunk.Lines))] {
				fmt.Printf("  -%s\n", line.Content)
			}
			if len(hunk.Lines) > 3 {
				fmt.Printf("  ... (%d more lines)\n", len(hunk.Lines)-3)
			}
		}
	}

	if len(additions) > 0 {
		fmt.Println("\n--- Addition-only hunks ---")
		for i, hunk := range additions {
			fmt.Printf("Hunk %d (start line: %d, %d lines):\n", i+1, hunk.StartLine, len(hunk.Lines))
			for _, line := range hunk.Lines[:min(3, len(hunk.Lines))] {
				fmt.Printf("  +%s\n", line.Content)
			}
			if len(hunk.Lines) > 3 {
				fmt.Printf("  ... (%d more lines)\n", len(hunk.Lines)-3)
			}
		}
	}

	if len(mixed) > 0 {
		fmt.Println("\n--- Mixed hunks ---")
		for i, hunk := range mixed {
			fmt.Printf("Hunk %d (start line: %d, %d lines):\n", i+1, hunk.StartLine, len(hunk.Lines))
			for _, line := range hunk.Lines[:min(3, len(hunk.Lines))] {
				fmt.Printf("   %s\n", line.Content)
			}
			if len(hunk.Lines) > 3 {
				fmt.Printf("  ... (%d more lines)\n", len(hunk.Lines)-3)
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

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestParseRawDiffIntoHunksSeparateBlocks tests a diff with pure removal and addition hunks
func TestParseRawDiffIntoHunksSeparateBlocks(t *testing.T) {
	// Create a synthetic diff with clear separation between removals and additions
	diffContent := `diff --git a/test.go b/test.go
--- a/test.go
+++ b/test.go
@@ -1,10 +1,10 @@
 func oldFunction() {
-	oldCode1()
-	oldCode2()
-	oldCode3()
+	newCode1()
+	newCode2()
+	newCode3()
 }
@@ -20,5 +20,8 @@
 func anotherFunction() {
-	removedCode()
 }
+func addedFunction() {
+	addedCode()
+}
`

	removals, additions, mixed, err := parseRawDiffIntoHunks(diffContent, "test.go", "test.go")
	if err != nil {
		t.Fatalf("Failed to parse hunks: %v", err)
	}

	fmt.Printf("\n=== Synthetic test ===\n")
	fmt.Printf("Removal-only hunks: %d\n", len(removals))
	fmt.Printf("Addition-only hunks: %d\n", len(additions))
	fmt.Printf("Mixed hunks: %d\n", len(mixed))

	// First @@ section has mixed changes (3 removals + 3 additions adjacent)
	// Second @@ section has 1 removal and 1 addition separated by context
	// We expect: 1 mixed hunk from first section, 1 removal + 1 addition from second section
	expectedMixed := 1
	expectedRemovals := 1
	expectedAdditions := 1

	if len(mixed) != expectedMixed {
		t.Errorf("Expected %d mixed hunks, got %d", expectedMixed, len(mixed))
	}
	if len(removals) != expectedRemovals {
		t.Errorf("Expected %d removal hunks, got %d", expectedRemovals, len(removals))
	}
	if len(additions) != expectedAdditions {
		t.Errorf("Expected %d addition hunks, got %d", expectedAdditions, len(additions))
	}
}
