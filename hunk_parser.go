package main

import (
	"bufio"
	"fmt"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/diff"
)

// parseFileIntoHunks extracts hunks from a FilePatch and categorizes them.
// A hunk is a contiguous sequence of Add or Delete operations (not Equal).
// Returns three slices: removal-only hunks, addition-only hunks, and mixed hunks.
func parseFileIntoHunks(filePatch diff.FilePatch) (removals, additions, mixed []*Hunk, err error) {
	from, to := filePatch.Files()
	var sourcePath, destPath string
	if from != nil {
		sourcePath = from.Path()
	}
	if to != nil {
		destPath = to.Path()
	}

	if filePatch.IsBinary() {
		return nil, nil, nil, nil
	}

	chunks := filePatch.Chunks()
	if len(chunks) == 0 {
		return nil, nil, nil, nil
	}

	var currentHunk *Hunk
	var currentHunkHasAdds bool
	var currentHunkHasDeletes bool
	lineNum := 0

	// Helper to finalize the current hunk
	finalizeHunk := func() {
		if currentHunk == nil || len(currentHunk.Lines) == 0 {
			return
		}

		// Categorize the hunk based on what operations it contains
		if currentHunkHasDeletes && !currentHunkHasAdds {
			currentHunk.IsRemoval = true
			currentHunk.IsAddition = false
			currentHunk.IsMixed = false
			currentHunk.FilePath = sourcePath
			removals = append(removals, currentHunk)
		} else if currentHunkHasAdds && !currentHunkHasDeletes {
			currentHunk.IsRemoval = false
			currentHunk.IsAddition = true
			currentHunk.IsMixed = false
			currentHunk.FilePath = destPath
			additions = append(additions, currentHunk)
		} else if currentHunkHasAdds && currentHunkHasDeletes {
			currentHunk.IsRemoval = false
			currentHunk.IsAddition = false
			currentHunk.IsMixed = true
			currentHunk.FilePath = sourcePath
			mixed = append(mixed, currentHunk)
		}

		// Reset for next hunk
		currentHunk = nil
		currentHunkHasAdds = false
		currentHunkHasDeletes = false
	}

	for _, chunk := range chunks {
		op := chunk.Type()
		content := chunk.Content()

		switch op {
		case diff.Equal:
			// Equal operations end the current hunk
			finalizeHunk()

		case diff.Add, diff.Delete:
			// Start a new hunk if we don't have one
			if currentHunk == nil {
				currentHunk = &Hunk{
					StartLine: lineNum,
					Lines:     make([]Line, 0),
				}
			}

			// Track what types of operations this hunk contains
			if op == diff.Add {
				currentHunkHasAdds = true
			} else if op == diff.Delete {
				currentHunkHasDeletes = true
			}

			// Parse the chunk content into lines
			scanner := bufio.NewScanner(strings.NewReader(content))
			for scanner.Scan() {
				lineNum++
				lineContent := scanner.Text()
				normalized := normalize(lineContent)
				currentHunk.Lines = append(currentHunk.Lines, Line{
					Content:    lineContent,
					LineNumber: lineNum,
					Normalized: normalized,
				})
			}
		}
	}

	// Finalize any remaining hunk
	finalizeHunk()

	return removals, additions, mixed, nil
}

// parseRawDiffIntoHunks extracts hunks from raw unified diff format.
// It finds all hunks for the specific file pair between --- sourceFile and +++ destFile headers.
// For each @@ hunk boundary:
//   - Groups consecutive - lines into removal hunks
//   - Groups consecutive + lines into addition hunks
//   - If a hunk has both - and + lines close together (within same @@ section), marks as mixed
//
// Returns three slices: removal-only hunks, addition-only hunks, and mixed hunks.
func parseRawDiffIntoHunks(diffContent, sourceFile, destFile string) (removals, additions, mixed []*Hunk, err error) {
	scanner := bufio.NewScanner(strings.NewReader(diffContent))

	inTargetFile := false
	inHunk := false
	lineNum := 0
	var currentSourceFile, currentDestFile string

	var currentRemovalLines []Line
	var currentAdditionLines []Line
	var removalStartLine int
	var additionStartLine int

	// Helper to finalize the current sub-hunk (consecutive -/+ lines)
	finalizeSubHunk := func() {
		hasRemovals := len(currentRemovalLines) > 0
		hasAdditions := len(currentAdditionLines) > 0

		if !hasRemovals && !hasAdditions {
			return
		}

		// Decide if this is mixed based on whether we have both types close together
		if hasRemovals && hasAdditions {
			// Mixed: has both removals and additions in the same sub-hunk
			mixed = append(mixed, &Hunk{
				Lines:      append(currentRemovalLines, currentAdditionLines...),
				StartLine:  removalStartLine,
				FilePath:   currentSourceFile,
				IsRemoval:  false,
				IsAddition: false,
				IsMixed:    true,
			})
		} else if hasRemovals {
			// Pure removal
			removals = append(removals, &Hunk{
				Lines:      currentRemovalLines,
				StartLine:  removalStartLine,
				FilePath:   currentSourceFile,
				IsRemoval:  true,
				IsAddition: false,
				IsMixed:    false,
			})
		} else if hasAdditions {
			// Pure addition
			additions = append(additions, &Hunk{
				Lines:      currentAdditionLines,
				StartLine:  additionStartLine,
				FilePath:   currentDestFile,
				IsRemoval:  false,
				IsAddition: true,
				IsMixed:    false,
			})
		}

		// Reset sub-hunk state
		currentRemovalLines = nil
		currentAdditionLines = nil
		removalStartLine = 0
		additionStartLine = 0
	}

	for scanner.Scan() {
		line := scanner.Text()

		// Check for file headers
		if strings.HasPrefix(line, "--- ") {
			// End any previous file's hunks
			if inTargetFile && inHunk {
				finalizeSubHunk()
			}
			inTargetFile = false
			inHunk = false

			// Check if this is our source file
			path := strings.TrimPrefix(line, "--- ")
			if strings.HasPrefix(path, "a/") {
				path = strings.TrimPrefix(path, "a/")
			}
			currentSourceFile = path
			// Also match if this is a new file (--- /dev/null) and we want that file
			if path == sourceFile || path == "/dev/null" {
				inTargetFile = true // May be false if +++ doesn't match
			}
			continue
		}

		if strings.HasPrefix(line, "+++ ") {
			// Verify we're still in the target file pair
			path := strings.TrimPrefix(line, "+++ ")
			if strings.HasPrefix(path, "b/") {
				path = strings.TrimPrefix(path, "b/")
			}
			currentDestFile = path

			// Check if this matches our dest file
			if path == destFile {
				inTargetFile = true
			} else if inTargetFile {
				// We were in target from --- but +++ doesn't match
				inTargetFile = false
			}
			continue
		}

		// Not in our target file pair
		if !inTargetFile {
			continue
		}

		// Check for hunk header (@@ -x,y +a,b @@)
		if strings.HasPrefix(line, "@@") {
			// Finalize any previous sub-hunk before starting a new @@ section
			if inHunk {
				finalizeSubHunk()
			}
			inHunk = true
			lineNum = 0
			continue
		}

		// Not in a hunk yet
		if !inHunk {
			continue
		}

		// Process hunk content
		if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			// Removed line
			lineNum++
			content := strings.TrimPrefix(line, "-")
			normalized := normalize(content)

			newLine := Line{
				Content:    content,
				LineNumber: lineNum,
				Normalized: normalized,
				IsRemoval:  true,
				IsAddition: false,
			}

			// If we were collecting additions, this ends that sub-hunk
			if len(currentAdditionLines) > 0 && len(currentRemovalLines) == 0 {
				// Finalize the addition-only sub-hunk
				finalizeSubHunk()
			}

			if len(currentRemovalLines) == 0 {
				removalStartLine = lineNum
			}
			currentRemovalLines = append(currentRemovalLines, newLine)

		} else if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			// Added line
			lineNum++
			content := strings.TrimPrefix(line, "+")
			normalized := normalize(content)

			newLine := Line{
				Content:    content,
				LineNumber: lineNum,
				Normalized: normalized,
				IsRemoval:  false,
				IsAddition: true,
			}

			// If we have removals, this makes it a mixed hunk
			// If we don't have removals, start a new addition-only hunk
			if len(currentAdditionLines) == 0 {
				additionStartLine = lineNum
			}
			currentAdditionLines = append(currentAdditionLines, newLine)

		} else if strings.HasPrefix(line, " ") {
			// Context line - ends the current sub-hunk
			finalizeSubHunk()
		}
	}

	// Finalize any remaining sub-hunk at end of file
	if inTargetFile && inHunk {
		finalizeSubHunk()
	}

	if err := scanner.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("scanner error: %w", err)
	}

	return removals, additions, mixed, nil
}

// parseAllHunksGlobally parses an entire diff and returns all removal and addition hunks
// regardless of file pairs. Each hunk has its FilePath set.
func parseAllHunksGlobally(diffContent string) (allRemovals, allAdditions []*Hunk, err error) {
	scanner := bufio.NewScanner(strings.NewReader(diffContent))

	var currentSourceFile, currentDestFile string
	inHunk := false
	lineNum := 0

	var currentRemovalLines []Line
	var currentAdditionLines []Line
	var removalStartLine int
	var additionStartLine int

	finalizeSubHunk := func() {
		hasRemovals := len(currentRemovalLines) > 0
		hasAdditions := len(currentAdditionLines) > 0

		if !hasRemovals && !hasAdditions {
			return
		}

		// Determine if this is a mixed (balanced) sub-hunk or predominantly one type
		// A hunk is "mixed" (in-place edit) if both types are significant (>20% each)
		// Otherwise it's a move with minor noise
		if hasRemovals && hasAdditions {
			totalLines := len(currentRemovalLines) + len(currentAdditionLines)
			removalRatio := float64(len(currentRemovalLines)) / float64(totalLines)
			additionRatio := float64(len(currentAdditionLines)) / float64(totalLines)

			// If both sides are >20%, it's a balanced edit (mixed) - skip it
			if removalRatio > 0.2 && additionRatio > 0.2 {
				// Mixed hunk - skip it (it's an in-place edit, not a move)
			} else if removalRatio >= 0.8 {
				// Predominantly removal (>=80%) - treat as pure removal
				allRemovals = append(allRemovals, &Hunk{
					Lines:      currentRemovalLines,
					StartLine:  removalStartLine,
					FilePath:   currentSourceFile,
					IsRemoval:  true,
					IsAddition: false,
					IsMixed:    false,
				})
			} else {
				// Predominantly addition (>=80%) - treat as pure addition
				allAdditions = append(allAdditions, &Hunk{
					Lines:      currentAdditionLines,
					StartLine:  additionStartLine,
					FilePath:   currentDestFile,
					IsRemoval:  false,
					IsAddition: true,
					IsMixed:    false,
				})
			}
		} else if hasRemovals {
			// Pure removal
			allRemovals = append(allRemovals, &Hunk{
				Lines:      currentRemovalLines,
				StartLine:  removalStartLine,
				FilePath:   currentSourceFile,
				IsRemoval:  true,
				IsAddition: false,
				IsMixed:    false,
			})
		} else if hasAdditions {
			// Pure addition
			allAdditions = append(allAdditions, &Hunk{
				Lines:      currentAdditionLines,
				StartLine:  additionStartLine,
				FilePath:   currentDestFile,
				IsRemoval:  false,
				IsAddition: true,
				IsMixed:    false,
			})
		}

		currentRemovalLines = nil
		currentAdditionLines = nil
		removalStartLine = 0
		additionStartLine = 0
	}

	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "--- ") {
			if inHunk {
				finalizeSubHunk()
			}
			inHunk = false

			path := strings.TrimPrefix(line, "--- ")
			if strings.HasPrefix(path, "a/") {
				path = strings.TrimPrefix(path, "a/")
			}
			currentSourceFile = path
			continue
		}

		if strings.HasPrefix(line, "+++ ") {
			path := strings.TrimPrefix(line, "+++ ")
			if strings.HasPrefix(path, "b/") {
				path = strings.TrimPrefix(path, "b/")
			}
			currentDestFile = path
			continue
		}

		if strings.HasPrefix(line, "@@") {
			if inHunk {
				finalizeSubHunk()
			}
			inHunk = true
			lineNum = 0
			continue
		}

		if !inHunk {
			continue
		}

		if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			lineNum++
			content := strings.TrimPrefix(line, "-")
			normalized := normalize(content)

			newLine := Line{
				Content:    content,
				LineNumber: lineNum,
				Normalized: normalized,
				IsRemoval:  true,
				IsAddition: false,
			}

			if len(currentAdditionLines) > 0 && len(currentRemovalLines) == 0 {
				finalizeSubHunk()
			}

			if len(currentRemovalLines) == 0 {
				removalStartLine = lineNum
			}
			currentRemovalLines = append(currentRemovalLines, newLine)

		} else if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			lineNum++
			content := strings.TrimPrefix(line, "+")
			normalized := normalize(content)

			newLine := Line{
				Content:    content,
				LineNumber: lineNum,
				Normalized: normalized,
				IsRemoval:  false,
				IsAddition: true,
			}

			if len(currentAdditionLines) == 0 {
				additionStartLine = lineNum
			}
			currentAdditionLines = append(currentAdditionLines, newLine)

		} else if strings.HasPrefix(line, " ") {
			finalizeSubHunk()
		}
	}

	if inHunk {
		finalizeSubHunk()
	}

	if err := scanner.Err(); err != nil {
		return nil, nil, fmt.Errorf("scanner error: %w", err)
	}

	return allRemovals, allAdditions, nil
}
