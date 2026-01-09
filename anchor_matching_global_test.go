package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestGlobalMatchingNoDuplicates tests that code matched in one file pair
// doesn't show as unmatched in another file pair when one source file
// is split into multiple destinations
func TestGlobalMatchingNoDuplicates(t *testing.T) {
	// Simulate: fileA splits into fileB and fileC
	// Code block X moves from fileA to fileB
	// Code block Y moves from fileA to fileC

	// fileA removals
	removalHunkX := &Hunk{
		FilePath: "fileA.go",
		Lines: []Line{
			{Content: "func FunctionX() {", Normalized: "func FunctionX() {"},
			{Content: "    return 42", Normalized: "return 42"},
			{Content: "}", Normalized: "}"},
		},
		StartLine: 10,
		IsRemoval: true,
	}

	removalHunkY := &Hunk{
		FilePath: "fileA.go",
		Lines: []Line{
			{Content: "func FunctionY() {", Normalized: "func FunctionY() {"},
			{Content: "    return 99", Normalized: "return 99"},
			{Content: "}", Normalized: "}"},
		},
		StartLine: 20,
		IsRemoval: true,
	}

	// fileB additions (contains X)
	additionHunkX := &Hunk{
		FilePath: "fileB.go",
		Lines: []Line{
			{Content: "func FunctionX() {", Normalized: "func FunctionX() {"},
			{Content: "    return 42", Normalized: "return 42"},
			{Content: "}", Normalized: "}"},
		},
		StartLine:  5,
		IsAddition: true,
	}

	// fileC additions (contains Y)
	additionHunkY := &Hunk{
		FilePath: "fileC.go",
		Lines: []Line{
			{Content: "func FunctionY() {", Normalized: "func FunctionY() {"},
			{Content: "    return 99", Normalized: "return 99"},
			{Content: "}", Normalized: "}"},
		},
		StartLine:  15,
		IsAddition: true,
	}

	allRemovals := []*Hunk{removalHunkX, removalHunkY}
	allAdditions := []*Hunk{additionHunkX, additionHunkY}

	// Run global anchor matching
	allSections := matchHunksWithAnchors(allRemovals, allAdditions)

	// Filter by threshold
	const minMatchThreshold = 0.85
	matchedSections := []MatchedSection{}
	for _, section := range allSections {
		if section.MatchScore >= minMatchThreshold {
			matchedSections = append(matchedSections, section)
		}
	}

	// Should have 2 matches: X→X and Y→Y
	assert.Len(t, matchedSections, 2, "Should find 2 perfect matches")

	// Build global matched ranges
	globalMatchedRemovalRanges := make(map[*Hunk][]LineRange)
	globalMatchedAdditionRanges := make(map[*Hunk][]LineRange)

	for _, section := range matchedSections {
		globalMatchedRemovalRanges[section.RemovalHunk] = append(
			globalMatchedRemovalRanges[section.RemovalHunk],
			LineRange{Start: section.RemovalStart, End: section.RemovalEnd},
		)
		globalMatchedAdditionRanges[section.AdditionHunk] = append(
			globalMatchedAdditionRanges[section.AdditionHunk],
			LineRange{Start: section.AdditionStart, End: section.AdditionEnd},
		)
	}

	// Now check file pair: fileA → fileB
	// Should only show X as matched, Y should NOT appear as unmatched
	// because it was matched globally (in fileA → fileC)

	fileBSections := []MatchedSection{}
	for _, section := range matchedSections {
		if section.RemovalHunk.FilePath == "fileA.go" && section.AdditionHunk.FilePath == "fileB.go" {
			fileBSections = append(fileBSections, section)
		}
	}

	assert.Len(t, fileBSections, 1, "fileA→fileB should have 1 match (FunctionX)")

	// Extract unmatched portions for fileA using GLOBAL matches
	unmatchedRemovalPortions := extractUnmatchedPortions([]*Hunk{removalHunkX, removalHunkY}, globalMatchedRemovalRanges)

	// Should have NO unmatched portions because both X and Y were matched globally
	assert.Len(t, unmatchedRemovalPortions, 0, "No unmatched removals - both X and Y matched globally")

	// Similarly for fileA → fileC pair
	fileCSections := []MatchedSection{}
	for _, section := range matchedSections {
		if section.RemovalHunk.FilePath == "fileA.go" && section.AdditionHunk.FilePath == "fileC.go" {
			fileCSections = append(fileCSections, section)
		}
	}

	assert.Len(t, fileCSections, 1, "fileA→fileC should have 1 match (FunctionY)")

	// Unmatched portions for additions in fileB (should be none)
	unmatchedAdditionPortionsB := extractUnmatchedPortions([]*Hunk{additionHunkX}, globalMatchedAdditionRanges)
	assert.Len(t, unmatchedAdditionPortionsB, 0, "No unmatched additions in fileB")
}

// TestGlobalMatchingWithDEPRECATEDComment tests the specific case from the bug report
func TestGlobalMatchingWithDEPRECATEDComment(t *testing.T) {
	// Code with DEPRECATED comment that moves from onboarding → verification workers
	deprecatedCode := []Line{
		{Content: "// TODO: DEPRECATED - worker left for any jobs still executing during deployment - remove after 2026-01-01", Normalized: "// TODO: DEPRECATED - worker left for any jobs still executing during deployment - remove after 2026-01-01"},
		{Content: "// This job(verification call + ledger call) may exceed 1.5s (usually 2–2.5s). We need to call GetVerificationJobStatus API to fetch the result.", Normalized: "// This job(verification call + ledger call) may exceed 1.5s (usually 2–2.5s). We need to call GetVerificationJobStatus API to fetch the result."},
		{Content: "func (w *VerificationWorker) Work(ctx context.Context, job *river.Job[VerificationJobArgs]) error {", Normalized: "func (w *VerificationWorker) Work(ctx context.Context, job *river.Job[VerificationJobArgs]) error {"},
		{Content: "	var result VerificationJobResult", Normalized: "var result VerificationJobResult"},
		{Content: "", Normalized: ""},
		{Content: "	user, err := dao.MasterUserRecordDao{}.FindOneByUserId(job.Args.UserId)", Normalized: "user, err := dao.MasterUserRecordDao{}.FindOneByUserId(job.Args.UserId)"},
	}

	removalHunk := &Hunk{
		FilePath:  "onboardingSubmitUserDataToVerificationHandler.go",
		Lines:     deprecatedCode,
		StartLine: 175,
		IsRemoval: true,
	}

	additionHunk := &Hunk{
		FilePath:   "verificationWorkers.go",
		Lines:      deprecatedCode,
		StartLine:  14,
		IsAddition: true,
	}

	allRemovals := []*Hunk{removalHunk}
	allAdditions := []*Hunk{additionHunk}

	// Run anchor matching
	sections := matchHunksWithAnchors(allRemovals, allAdditions)

	// Should find a perfect match
	assert.GreaterOrEqual(t, len(sections), 1, "Should find at least 1 match")

	if len(sections) > 0 {
		// Check that it's a high-quality match (should be 100% for identical code)
		assert.GreaterOrEqual(t, sections[0].MatchScore, 0.99, "Should be nearly perfect match for identical code")

		// The entire hunk should be matched
		assert.Equal(t, 0, sections[0].RemovalStart, "Should match from start")
		assert.Equal(t, len(deprecatedCode)-1, sections[0].RemovalEnd, "Should match to end")
	}

	// Build global matched ranges
	globalMatchedRemovalRanges := make(map[*Hunk][]LineRange)
	for _, section := range sections {
		globalMatchedRemovalRanges[section.RemovalHunk] = append(
			globalMatchedRemovalRanges[section.RemovalHunk],
			LineRange{Start: section.RemovalStart, End: section.RemovalEnd},
		)
	}

	// Extract unmatched portions - should be NONE
	unmatchedPortions := extractUnmatchedPortions([]*Hunk{removalHunk}, globalMatchedRemovalRanges)
	assert.Len(t, unmatchedPortions, 0, "DEPRECATED code should be fully matched, not show as unmatched removal")
}
