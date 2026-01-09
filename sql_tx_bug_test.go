package main

import (
	"strings"
	"testing"
)

// TestTypeParameterBug tests that subtle type parameter changes are highlighted
// This simulates a bug where a generic type parameter is accidentally changed
func TestTypeParameterBug(t *testing.T) {
	// Synthetic diff showing a subtle type parameter bug
	diffContent := `--- a/pkg/handler/processor.go
+++ b/pkg/handler/processor.go
@@ -100,44 +100,6 @@ func ProcessItems() {
 	return result
 }
 
-type BatchWorker struct {
-	config WorkerConfig[BatchJobArgs]
-}
-
-func RegisterBatchWorker(workers *WorkerRegistry) *BatchWorker {
-	worker := &BatchWorker{}
-	workers.Add(worker)
-	return worker
-}
-
-func (w *BatchWorker) Execute(ctx context.Context, job *Job[BatchJobArgs]) error {
-	client := GetClientFromContext[DatabaseTx](ctx)
-	return ProcessRecords(client, ctx)
-}
-
-func ProcessRecords(dbClient *Client[DatabaseTx], ctx context.Context) error {
-	logger := GetLogger()
-
-	cutoffDate := time.Now().AddDate(0, 0, -30)
-
-	logger.Debug("Processing with cutoff", "date", cutoffDate)
-
-	ids, err := FindOldRecords(cutoffDate)
-	if err != nil {
-		logger.Error("Query failed", "error", err.Error())
-		return WrapError(err)
-	}
-
-	for _, id := range ids {
-		_, err := dbClient.Insert(ctx, JobArgs{ID: id}, nil)
-		if err != nil {
-			logger.Error("Insert failed", "id", id, "error", err.Error())
-			return WrapError(err)
-		}
-	}
-
-	return nil
-}
-
 func HelperFunction() {
 }
 
--- a/pkg/work/workers.go
+++ b/pkg/work/workers.go
@@ -50,3 +50,41 @@ func Initialize() {
 	return nil
 }
 
+type BatchWorker struct {
+	config WorkerConfig[BatchJobArgs]
+}
+
+func RegisterBatchWorker(workers *WorkerRegistry) *BatchWorker {
+	worker := &BatchWorker{}
+	workers.Add(worker)
+	return worker
+}
+
+func (w *BatchWorker) Execute(ctx context.Context, job *Job[BatchJobArgs]) error {
+	client := GetClientFromContext[*DatabaseTx](ctx)
+	return ProcessRecords(client, ctx)
+}
+
+func ProcessRecords(dbClient *Client[*DatabaseTx], ctx context.Context) error {
+	logger := GetLogger()
+
+	cutoffDate := time.Now().AddDate(0, 0, -30)
+
+	logger.Debug("Processing with cutoff", "date", cutoffDate)
+
+	ids, err := FindOldRecords(cutoffDate)
+	if err != nil {
+		logger.Error("Query failed", "error", err.Error())
+		return WrapError(err)
+	}
+
+	for _, id := range ids {
+		_, err := dbClient.Insert(ctx, JobArgs{ID: id}, nil)
+		if err != nil {
+			logger.Error("Insert failed", "id", id, "error", err.Error())
+			return WrapError(err)
+		}
+	}
+
+	return nil
+}
+
`

	// Parse hunks
	allRemovals, allAdditions, err := parseAllHunksGlobally(diffContent)
	if err != nil {
		t.Fatalf("Failed to parse diff: %v", err)
	}

	t.Logf("Parsed %d removal hunks, %d addition hunks", len(allRemovals), len(allAdditions))

	// Should have exactly 1 removal and 1 addition (both pure)
	if len(allRemovals) != 1 {
		t.Errorf("Expected 1 removal hunk, got %d", len(allRemovals))
	}
	if len(allAdditions) != 1 {
		t.Errorf("Expected 1 addition hunk, got %d", len(allAdditions))
	}

	// Check that removal contains DatabaseTx (without pointer)
	foundOriginalType := false
	for _, line := range allRemovals[0].Lines {
		if strings.Contains(line.Content, "[DatabaseTx]") {
			foundOriginalType = true
			break
		}
	}
	if !foundOriginalType {
		t.Error("Removal hunk should contain DatabaseTx type parameter")
	}

	// Check that addition contains *DatabaseTx (with pointer)
	foundChangedType := false
	for _, line := range allAdditions[0].Lines {
		if strings.Contains(line.Content, "[*DatabaseTx]") {
			foundChangedType = true
			break
		}
	}
	if !foundChangedType {
		t.Error("Addition hunk should contain *DatabaseTx type parameter")
	}

	// Run matching
	matchedSections := matchHunksWithAnchors(allRemovals, allAdditions)

	t.Logf("Found %d matched sections", len(matchedSections))

	// Debug: show all matches
	for i, section := range matchedSections {
		t.Logf("  Match %d: score=%.2f, removal[%d:%d], addition[%d:%d]",
			i, section.MatchScore,
			section.RemovalStart, section.RemovalEnd,
			section.AdditionStart, section.AdditionEnd)
	}

	if len(matchedSections) == 0 {
		t.Fatal("Expected at least one matched section")
	}

	// Should have one high-quality match covering most of the code
	bestMatch := matchedSections[0]
	for _, section := range matchedSections {
		matchedLines := section.RemovalEnd - section.RemovalStart + 1
		bestMatchLines := bestMatch.RemovalEnd - bestMatch.RemovalStart + 1
		if matchedLines > bestMatchLines {
			bestMatch = section
		}
	}

	t.Logf("Best match: score=%.2f, covers %d lines",
		bestMatch.MatchScore,
		bestMatch.RemovalEnd-bestMatch.RemovalStart+1)

	// Find the match that includes the type parameter change
	var bugMatch *MatchedSection
	for i := range matchedSections {
		section := &matchedSections[i]
		foundOriginal := false
		foundChanged := false

		// Check if this match includes original type
		for j := section.RemovalStart; j <= section.RemovalEnd; j++ {
			if strings.Contains(allRemovals[0].Lines[j].Content, "[DatabaseTx]") {
				foundOriginal = true
				break
			}
		}

		// Check if this match includes changed type
		for j := section.AdditionStart; j <= section.AdditionEnd; j++ {
			if strings.Contains(allAdditions[0].Lines[j].Content, "[*DatabaseTx]") {
				foundChanged = true
				break
			}
		}

		if foundOriginal && foundChanged {
			bugMatch = section
			break
		}
	}

	if bugMatch == nil {
		t.Fatal("No match found containing both type parameter variants")
	}

	t.Logf("Bug match: score=%.2f%%, covers %d lines",
		bugMatch.MatchScore*100,
		bugMatch.RemovalEnd-bugMatch.RemovalStart+1)

	// The match should be high quality (>= 85%) but not perfect (<100%)
	// because of the type parameter change
	if bugMatch.MatchScore >= 1.0 {
		t.Errorf("Bug match score should be less than 100%% due to type parameter change, got %.2f%%", bugMatch.MatchScore*100)
	}
	if bugMatch.MatchScore < 0.85 {
		t.Errorf("Bug match score too low: %.2f%% (expected >= 85%%)", bugMatch.MatchScore*100)
	}

	t.Logf("✓ Type parameter bug is highlighted in partial match (score: %.1f%%)", bugMatch.MatchScore*100)
}
