package main

import (
	"bufio"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/diff"
)

// parseFileIntoHunks extracts hunks from a FilePatch and categorizes them.
// A hunk is a contiguous sequence of Add or Delete operations (not Equal).
// Returns three slices: removal-only hunks, addition-only hunks, and mixed hunks.
func parseFileIntoHunks(filePatch diff.FilePatch) (removals, additions, mixed []*Hunk, err error) {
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
			removals = append(removals, currentHunk)
		} else if currentHunkHasAdds && !currentHunkHasDeletes {
			currentHunk.IsRemoval = false
			currentHunk.IsAddition = true
			currentHunk.IsMixed = false
			additions = append(additions, currentHunk)
		} else if currentHunkHasAdds && currentHunkHasDeletes {
			currentHunk.IsRemoval = false
			currentHunk.IsAddition = false
			currentHunk.IsMixed = true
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
