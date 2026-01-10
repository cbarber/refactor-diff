package main

import (
	"bufio"
	"fmt"
	"strings"
)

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
