package main

import (
	"strings"
	"testing"
)

// TestStructMove tests that a struct moved between files is correctly matched
func TestStructMove(t *testing.T) {
	// Synthetic diff showing a struct move
	diffContent := `--- a/pkg/handler/transactions.go
+++ b/pkg/handler/transactions.go
@@ -100,20 +100,6 @@ func ProcessTransactions() {
 	return results
 }
 
-type PaymentDetails struct {
-	Provider string ` + "`json:\"provider\"`" + `
-	Amount   int    ` + "`json:\"amount\"`" + `
-	Currency string ` + "`json:\"currency\"`" + `
-	Status   string ` + "`json:\"status\"`" + `
-}
-
-var validStatuses = map[string]bool{
-	"pending": true, "approved": true, "rejected": true,
-}
-
 func UpdateRecords() {
 }
 
--- a/pkg/payment/types.go
+++ b/pkg/payment/types.go
@@ -10,3 +15,17 @@ func GetDefaultSettings() string {
 	return "default"
 }
 
+type PaymentDetails struct {
+	Provider string ` + "`json:\"provider\"`" + `
+	Amount   int    ` + "`json:\"amount\"`" + `
+	Currency string ` + "`json:\"currency\"`" + `
+	Status   string ` + "`json:\"status\"`" + `
+}
+
+var validStatuses = map[string]bool{
+	"pending": true, "approved": true, "rejected": true,
+}
+
`

	// Parse hunks
	allRemovals, allAdditions, err := parseAllHunksGlobally(diffContent)
	if err != nil {
		t.Fatalf("Failed to parse diff: %v", err)
	}

	t.Logf("Parsed %d removal hunks, %d addition hunks", len(allRemovals), len(allAdditions))

	// Verify we have pure hunks
	for i, hunk := range allRemovals {
		t.Logf("Removal hunk %d: %d lines from %s", i, len(hunk.Lines), hunk.FilePath)
		// Check it's pure removal
		for _, line := range hunk.Lines {
			if !line.IsRemoval {
				t.Errorf("Removal hunk %d contains non-removal line: %s", i, line.Content)
			}
		}
	}

	for i, hunk := range allAdditions {
		t.Logf("Addition hunk %d: %d lines to %s", i, len(hunk.Lines), hunk.FilePath)
		// Check it's pure addition
		for _, line := range hunk.Lines {
			if !line.IsAddition {
				t.Errorf("Addition hunk %d contains non-addition line: %s", i, line.Content)
			}
		}
	}

	// Run matching
	matchedSections := matchHunksWithAnchors(allRemovals, allAdditions)

	t.Logf("Found %d matched sections", len(matchedSections))

	// Look for CardAcceptor struct match
	foundCardAcceptorMatch := false
	foundStatesMatch := false

	for i, section := range matchedSections {
		t.Logf("Match %d: score=%.2f, removal[%d:%d] from %s, addition[%d:%d] to %s",
			i, section.MatchScore,
			section.RemovalStart, section.RemovalEnd, section.RemovalHunk.FilePath,
			section.AdditionStart, section.AdditionEnd, section.AdditionHunk.FilePath)

		// Check if this match includes the struct
		for j := section.RemovalStart; j <= section.RemovalEnd; j++ {
			if strings.Contains(section.RemovalHunk.Lines[j].Content, "type PaymentDetails struct") {
				foundCardAcceptorMatch = true
				t.Logf("  -> Found struct match (score: %.2f)", section.MatchScore)

				// Should be a perfect or near-perfect match
				if section.MatchScore < 0.95 {
					t.Errorf("Struct match score too low: %.2f (expected >= 0.95)", section.MatchScore)
				}
			}
			if strings.Contains(section.RemovalHunk.Lines[j].Content, "var validStatuses = map[string]bool") {
				foundStatesMatch = true
				t.Logf("  -> Found map match (score: %.2f)", section.MatchScore)
			}
		}
	}

	if !foundCardAcceptorMatch {
		t.Error("Struct was not matched!")

		// Debug: show what we have
		t.Log("Removal hunks:")
		for i, hunk := range allRemovals {
			t.Logf("  Hunk %d from %s:", i, hunk.FilePath)
			for j, line := range hunk.Lines {
				if strings.Contains(line.Content, "PaymentDetails") {
					t.Logf("    [%d] %s", j, line.Content)
				}
			}
		}

		t.Log("Addition hunks:")
		for i, hunk := range allAdditions {
			t.Logf("  Hunk %d to %s:", i, hunk.FilePath)
			for j, line := range hunk.Lines {
				if strings.Contains(line.Content, "PaymentDetails") {
					t.Logf("    [%d] %s", j, line.Content)
				}
			}
		}
	}

	if !foundStatesMatch {
		t.Error("Map was not matched!")
	}
}
