package main

import (
	"regexp"
	"strings"
)

// AnchorCandidate represents a potential anchor line for splitting hunks
type AnchorCandidate struct {
	LineIdx         int     // Index in hunk.Lines
	Line            Line    // The actual line
	Score           float64 // Combined anchor score (0-1)
	Length          int     // Line length (without leading whitespace)
	LeadingSpaces   int     // Number of leading spaces/tabs
	UniquenessScore float64 // How unique is this line
}

// scoreAnchor calculates how good a line is as an anchor
// Based on: length (longer better), leading whitespace (less better), uniqueness
func scoreAnchor(line Line, lineIdx int, allLines []Line) AnchorCandidate {
	content := line.Content
	normalized := line.Normalized

	// Skip empty lines
	if strings.TrimSpace(normalized) == "" {
		return AnchorCandidate{LineIdx: lineIdx, Line: line, Score: 0.0}
	}

	// Count leading whitespace
	leadingSpaces := 0
	for _, ch := range content {
		if ch == ' ' {
			leadingSpaces++
		} else if ch == '\t' {
			leadingSpaces += 4 // Count tab as 4 spaces
		} else {
			break
		}
	}

	// Length of content (without leading whitespace)
	trimmed := strings.TrimSpace(content)
	length := len(trimmed)

	// Score length: longer lines are better anchors
	lengthScore := 0.0
	if length > 80 {
		lengthScore = 1.0
	} else if length > 40 {
		lengthScore = 0.8
	} else if length > 20 {
		lengthScore = 0.5
	} else {
		lengthScore = 0.2
	}

	// Score leading whitespace: less indentation = better anchor
	// Normalize to 0-1 where 0 spaces = 1.0, 20+ spaces = 0.0
	whitespaceScore := 1.0
	if leadingSpaces > 20 {
		whitespaceScore = 0.0
	} else if leadingSpaces > 0 {
		whitespaceScore = 1.0 - (float64(leadingSpaces) / 20.0)
	}

	// Score uniqueness: count occurrences of normalized line
	uniquenessScore := 1.0
	occurrences := 0
	for _, other := range allLines {
		if other.Normalized == normalized {
			occurrences++
		}
	}
	if occurrences > 1 {
		uniquenessScore = 1.0 / float64(occurrences)
	}

	// Combined score (weighted)
	totalScore := lengthScore*0.4 + whitespaceScore*0.4 + uniquenessScore*0.2

	return AnchorCandidate{
		LineIdx:         lineIdx,
		Line:            line,
		Score:           totalScore,
		Length:          length,
		LeadingSpaces:   leadingSpaces,
		UniquenessScore: uniquenessScore,
	}
}

// findBestUnmatchedAnchor finds the best anchor line that hasn't been matched yet
func findBestUnmatchedAnchor(hunk *Hunk, usedLines map[int]bool, allLines []Line) *AnchorCandidate {
	var bestAnchor *AnchorCandidate

	for i, line := range hunk.Lines {
		if usedLines[i] {
			continue // Already matched
		}

		candidate := scoreAnchor(line, i, allLines)

		// Minimum threshold for being an anchor
		if candidate.Score < 0.5 {
			continue
		}

		if bestAnchor == nil || candidate.Score > bestAnchor.Score {
			bestAnchor = &candidate
		}
	}

	return bestAnchor
}

// MatchedSection represents a section of matched lines between removal and addition hunks
type MatchedSection struct {
	RemovalHunk   *Hunk
	AdditionHunk  *Hunk
	RemovalStart  int // Starting index in removal hunk
	RemovalEnd    int // Ending index in removal hunk (inclusive)
	AdditionStart int // Starting index in addition hunk
	AdditionEnd   int // Ending index in addition hunk (inclusive)
	MatchScore    float64
	AnchorLine    string // The anchor line that initiated this match
}

// findAnchorInAdditions finds the best match for an anchor line in addition hunks
func findAnchorInAdditions(anchor *AnchorCandidate, additionHunks []*Hunk, usedAdditionLines map[*Hunk]map[int]bool) (*Hunk, int, float64) {
	var bestHunk *Hunk
	var bestIdx int
	bestScore := 0.0

	for _, addHunk := range additionHunks {
		if usedAdditionLines[addHunk] == nil {
			usedAdditionLines[addHunk] = make(map[int]bool)
		}

		for i, addLine := range addHunk.Lines {
			if usedAdditionLines[addHunk][i] {
				continue // Already matched
			}

			score := fuzzyMatchScore(anchor.Line.Normalized, addLine.Normalized)

			// Require very high similarity for anchor matching
			if score >= 0.98 && score > bestScore {
				bestScore = score
				bestHunk = addHunk
				bestIdx = i
			}
		}
	}

	if bestHunk == nil {
		return nil, 0, 0.0
	}

	return bestHunk, bestIdx, bestScore
}

// expandMatch expands a match bidirectionally from an anchor point
func expandMatch(
	removalHunk *Hunk,
	additionHunk *Hunk,
	anchorRemIdx int,
	anchorAddIdx int,
	usedRemovalLines map[int]bool,
	usedAdditionLines map[int]bool,
) MatchedSection {

	matchThreshold := 0.70 // Lines must be 70% similar to continue expansion

	// Expand forward
	remIdx := anchorRemIdx + 1
	addIdx := anchorAddIdx + 1

	for remIdx < len(removalHunk.Lines) && addIdx < len(additionHunk.Lines) {
		if usedRemovalLines[remIdx] || usedAdditionLines[addIdx] {
			break
		}

		score := fuzzyMatchScore(removalHunk.Lines[remIdx].Normalized, additionHunk.Lines[addIdx].Normalized)

		if score < matchThreshold {
			break
		}

		remIdx++
		addIdx++
	}

	matchedForward := remIdx - anchorRemIdx - 1

	// Expand backward
	remIdx = anchorRemIdx - 1
	addIdx = anchorAddIdx - 1

	for remIdx >= 0 && addIdx >= 0 {
		if usedRemovalLines[remIdx] || usedAdditionLines[addIdx] {
			break
		}

		score := fuzzyMatchScore(removalHunk.Lines[remIdx].Normalized, additionHunk.Lines[addIdx].Normalized)

		if score < matchThreshold {
			break
		}

		remIdx--
		addIdx--
	}

	matchedBackward := anchorRemIdx - remIdx - 1

	// Calculate overall match score for this section
	totalLines := matchedForward + matchedBackward + 1
	remStart := anchorRemIdx - matchedBackward
	remEnd := anchorRemIdx + matchedForward
	addStart := anchorAddIdx - matchedBackward
	addEnd := anchorAddIdx + matchedForward

	// Calculate match score for the section
	matchedCount := 0
	for i := 0; i < totalLines; i++ {
		remLine := removalHunk.Lines[remStart+i]
		addLine := additionHunk.Lines[addStart+i]
		if remLine.Normalized == addLine.Normalized {
			matchedCount++
		}
	}

	matchScore := float64(matchedCount) / float64(totalLines)

	return MatchedSection{
		RemovalHunk:   removalHunk,
		AdditionHunk:  additionHunk,
		RemovalStart:  remStart,
		RemovalEnd:    remEnd,
		AdditionStart: addStart,
		AdditionEnd:   addEnd,
		MatchScore:    matchScore,
		AnchorLine:    removalHunk.Lines[anchorRemIdx].Content,
	}
}

// matchHunksWithAnchors performs anchor-based iterative matching
func matchHunksWithAnchors(removalHunks, additionHunks []*Hunk) []MatchedSection {
	var sections []MatchedSection

	// Collect all lines for uniqueness scoring
	var allLines []Line
	for _, hunk := range removalHunks {
		allLines = append(allLines, hunk.Lines...)
	}
	for _, hunk := range additionHunks {
		allLines = append(allLines, hunk.Lines...)
	}

	// Track used lines
	usedRemovalLines := make(map[*Hunk]map[int]bool)
	usedAdditionLines := make(map[*Hunk]map[int]bool)

	for _, remHunk := range removalHunks {
		usedRemovalLines[remHunk] = make(map[int]bool)
	}
	for _, addHunk := range additionHunks {
		usedAdditionLines[addHunk] = make(map[int]bool)
	}

	// Iteratively find anchors and match
	maxIterations := 100 // Prevent infinite loops
	iteration := 0

	for iteration < maxIterations {
		iteration++

		// Find best unmatched anchor across all removal hunks
		var bestAnchor *AnchorCandidate
		var bestRemovalHunk *Hunk

		for _, remHunk := range removalHunks {
			anchor := findBestUnmatchedAnchor(remHunk, usedRemovalLines[remHunk], allLines)
			if anchor != nil && (bestAnchor == nil || anchor.Score > bestAnchor.Score) {
				bestAnchor = anchor
				bestRemovalHunk = remHunk
			}
		}

		// No more good anchors found
		if bestAnchor == nil {
			break
		}

		// Find match for this anchor in addition hunks
		addHunk, addIdx, _ := findAnchorInAdditions(bestAnchor, additionHunks, usedAdditionLines)

		if addHunk == nil {
			// No match found for this anchor, mark it as used and continue
			usedRemovalLines[bestRemovalHunk][bestAnchor.LineIdx] = true
			continue
		}

		// Expand the match bidirectionally
		section := expandMatch(
			bestRemovalHunk,
			addHunk,
			bestAnchor.LineIdx,
			addIdx,
			usedRemovalLines[bestRemovalHunk],
			usedAdditionLines[addHunk],
		)

		// Mark all matched lines as used
		for i := section.RemovalStart; i <= section.RemovalEnd; i++ {
			usedRemovalLines[bestRemovalHunk][i] = true
		}
		for i := section.AdditionStart; i <= section.AdditionEnd; i++ {
			usedAdditionLines[addHunk][i] = true
		}

		sections = append(sections, section)
	}

	return sections
}

// Helper to collapse multiple spaces (for normalization improvement)
var multiSpaceRegex = regexp.MustCompile(`\s+`)

func normalizeWhitespace(s string) string {
	s = strings.TrimSpace(s)
	s = multiSpaceRegex.ReplaceAllString(s, " ")
	return s
}
