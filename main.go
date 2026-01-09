package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/pmezard/go-difflib/difflib"
)

const (
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorBlue   = "\033[34m"
	colorCyan   = "\033[36m"
	colorBold   = "\033[1m"
)

var noColor bool
var matchStats bool
var diffFile string

func colorize(text, color string) string {
	if noColor {
		return text
	}
	return color + text + colorReset
}

type Line struct {
	Content    string
	LineNumber int
	Normalized string
	IsRemoval  bool // true if this line was removed (-)
	IsAddition bool // true if this line was added (+)
}

type DiffResult struct {
	Removed     []Line
	Added       []Line
	PureMove    int
	Substantive []Difference
}

type Difference struct {
	RemovedLine Line
	AddedLine   *Line
}

type FilePair struct {
	Source string
	Dest   string
}

type Hunk struct {
	Lines      []Line
	StartLine  int // Line number in original file (for context)
	FilePath   string
	IsRemoval  bool
	IsAddition bool
	IsMixed    bool // Has both removals and additions
}

type HunkMatch struct {
	RemovalHunk  *Hunk
	AdditionHunk *Hunk
	MatchScore   float64 // 0.0 to 1.0
	MatchedLines int
}

type HunkRelationship struct {
	Type          string // "move", "split", "merge", "complex", "added", "removed"
	RemovalHunks  []*Hunk
	AdditionHunks []*Hunk
	Matches       []HunkMatch
}

func openRepository() (*git.Repository, error) {
	// Use --git-common-dir to support worktrees
	// In worktrees, this returns the main repo's .git directory where objects live
	cmd := exec.Command("git", "rev-parse", "--git-common-dir")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("not a git repository")
	}

	gitCommonDir := strings.TrimSpace(string(output))
	absGitCommonDir, err := filepath.Abs(gitCommonDir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve git directory: %w", err)
	}

	repo, err := git.PlainOpen(filepath.Dir(absGitCommonDir))
	if err != nil {
		return nil, fmt.Errorf("failed to open repository: %w", err)
	}

	return repo, nil
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s <commit> [source-file dest-file]\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "       %s --diff-file <file>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "\nShows substantive differences when code is moved between files.\n")
		fmt.Fprintf(os.Stderr, "\nModes:\n")
		fmt.Fprintf(os.Stderr, "  Auto-detect:  %s <commit>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  Explicit:     %s <commit> <source-file> <dest-file>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  Diff file:    %s --diff-file <file>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		fmt.Fprintf(os.Stderr, "  %s 701ad61\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s 6f9a875 agents/claude-code/default.nix agents/claude-code/setup-shell.sh\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s --diff-file example.diff\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "\nFlags:\n")
		flag.PrintDefaults()
	}

	flag.BoolVar(&noColor, "no-color", false, "Disable color output")
	flag.StringVar(&diffFile, "diff-file", "", "Parse a git diff file instead of using git repo")
	flag.BoolVar(&matchStats, "match-stats", false, "Show debug statistics about file matching")
	flag.Parse()

	if diffFile != "" {
		analyzeGloballyFromDiff(diffFile)
		return
	}

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(1)
	}

	repo, err := openRepository()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening git repository: %v\n", err)
		os.Exit(1)
	}

	commit := flag.Arg(0)
	analyzeGloballyFromCommit(repo, commit)
}

// detectFilePairs finds source→dest file pairs in a commit
// It looks for patterns like:
//   - Files in the same directory (one removed lines, one added lines)
//   - New files paired with modified files
func resolveCommit(repo *git.Repository, commitRef string) (*object.Commit, error) {
	hash, err := repo.ResolveRevision(plumbing.Revision(commitRef))
	if err != nil {
		return nil, fmt.Errorf("commit '%s' not found: %w", commitRef, err)
	}

	commitObj, err := repo.CommitObject(*hash)
	if err != nil {
		return nil, fmt.Errorf("failed to get commit object: %w", err)
	}

	return commitObj, nil
}

func normalize(s string) string {
	return normalizeWhitespace(s)
}

// fuzzyMatchScore calculates similarity between two strings after normalizing whitespace
// Returns 0.0 to 1.0 where 1.0 is identical
func fuzzyMatchScore(s1, s2 string) float64 {
	// Normalize: collapse whitespace to single spaces, trim
	norm1 := strings.Join(strings.Fields(s1), " ")
	norm2 := strings.Join(strings.Fields(s2), " ")

	if norm1 == norm2 {
		return 1.0
	}

	if len(norm1) == 0 && len(norm2) == 0 {
		return 1.0
	}

	if len(norm1) == 0 || len(norm2) == 0 {
		return 0.0
	}

	// Use simple character-based similarity
	// Count matching characters in order
	matches := 0
	i, j := 0, 0
	for i < len(norm1) && j < len(norm2) {
		if norm1[i] == norm2[j] {
			matches++
			i++
			j++
		} else {
			// Skip ahead in the longer string
			if len(norm1)-i > len(norm2)-j {
				i++
			} else {
				j++
			}
		}
	}

	// Score based on matches vs average length
	avgLen := float64(len(norm1)+len(norm2)) / 2.0
	return float64(matches) / avgLen
}

// fuzzyMatchLines calculates how many lines from lines1 fuzzy match lines in lines2
// Returns (matchCount, totalLines1)

// calculateHunkMatchScore computes match score between two hunks

// buildOverlapMatrix calculates match scores between all removal and addition hunks
// Returns a map: removal hunk -> (addition hunk -> match)

// detectRelationships analyzes the overlap matrix to identify hunk relationships
// (1:1 moves, splits, merges, unmatched)

// extractHunks separates removed and added lines into hunks

// Helper function for absolute value

// LineRange represents a range of lines within a hunk
type LineRange struct {
	Start int
	End   int
}

func printAnchorMatchAnalysis(sourceFile, destFile string, sections []MatchedSection, allRemovals, allAdditions []*Hunk) {
	fmt.Printf("--- %s\n", sourceFile)
	fmt.Printf("+++ %s\n", destFile)
	fmt.Println()

	// Track which line ranges within each hunk were matched
	matchedRemovalRanges := make(map[*Hunk][]LineRange)
	matchedAdditionRanges := make(map[*Hunk][]LineRange)

	// Count perfect vs partial matches
	perfectMatches := 0
	perfectMatchLines := 0
	partialMatches := 0

	for _, section := range sections {
		// Record the matched line ranges
		matchedRemovalRanges[section.RemovalHunk] = append(
			matchedRemovalRanges[section.RemovalHunk],
			LineRange{Start: section.RemovalStart, End: section.RemovalEnd},
		)
		matchedAdditionRanges[section.AdditionHunk] = append(
			matchedAdditionRanges[section.AdditionHunk],
			LineRange{Start: section.AdditionStart, End: section.AdditionEnd},
		)

		if section.MatchScore >= 1.0 {
			perfectMatches++
			perfectMatchLines += (section.RemovalEnd - section.RemovalStart + 1)
		} else {
			partialMatches++
		}
	}

	// Extract unmatched portions of hunks
	unmatchedRemovalPortions := extractUnmatchedPortions(allRemovals, matchedRemovalRanges)
	unmatchedAdditionPortions := extractUnmatchedPortions(allAdditions, matchedAdditionRanges)

	// Print summary
	fmt.Println("Summary:")
	if perfectMatches > 0 {
		fmt.Printf("  Perfect matches: %d sections, %d lines (hidden - no changes)\n", perfectMatches, perfectMatchLines)
	}
	if partialMatches > 0 {
		fmt.Printf("  Partial matches: %d sections (showing differences only)\n", partialMatches)
	}
	if len(unmatchedAdditionPortions) > 0 {
		fmt.Printf("  Added:           %d portions\n", len(unmatchedAdditionPortions))
	}
	if len(unmatchedRemovalPortions) > 0 {
		fmt.Printf("  Removed:         %d portions\n", len(unmatchedRemovalPortions))
	}
	fmt.Println()

	// Show partial matches (with differences)
	if partialMatches > 0 {
		fmt.Println(strings.Repeat("═", 80))
		fmt.Println("Partial matches (showing only differences):")
		fmt.Println()

		for _, section := range sections {
			if section.MatchScore >= 1.0 {
				continue // Skip perfect matches
			}

			fmt.Printf("Match score: %.1f%% (%s:%d → %s:%d)\n",
				section.MatchScore*100,
				section.RemovalHunk.FilePath, section.RemovalHunk.StartLine,
				section.AdditionHunk.FilePath, section.AdditionHunk.StartLine)
			fmt.Println()

			// Extract the matched lines
			removalLines := []string{}
			additionLines := []string{}

			for i := section.RemovalStart; i <= section.RemovalEnd; i++ {
				removalLines = append(removalLines, section.RemovalHunk.Lines[i].Content)
			}
			for i := section.AdditionStart; i <= section.AdditionEnd; i++ {
				additionLines = append(additionLines, section.AdditionHunk.Lines[i].Content)
			}

			// Use difflib to show only differences with context
			matcher := difflib.NewMatcher(removalLines, additionLines)
			contextLines := 2 // Show 2 lines of context around changes

			for _, group := range matcher.GetGroupedOpCodes(contextLines) {
				for _, opcode := range group {
					tag := opcode.Tag
					i1, i2, j1, j2 := opcode.I1, opcode.I2, opcode.J1, opcode.J2

					switch tag {
					case 'r': // replace
						for i := i1; i < i2; i++ {
							fmt.Printf("%s\n", colorize("-"+removalLines[i], colorRed))
						}
						for j := j1; j < j2; j++ {
							fmt.Printf("%s\n", colorize("+"+additionLines[j], colorGreen))
						}
					case 'd': // delete
						for i := i1; i < i2; i++ {
							fmt.Printf("%s\n", colorize("-"+removalLines[i], colorRed))
						}
					case 'i': // insert
						for j := j1; j < j2; j++ {
							fmt.Printf("%s\n", colorize("+"+additionLines[j], colorGreen))
						}
					case 'e': // equal (context)
						for i := i1; i < i2; i++ {
							fmt.Printf(" %s\n", removalLines[i])
						}
					}
				}
				fmt.Println() // Separator between groups
			}
		}
	}

	// Show unmatched removal portions
	if len(unmatchedRemovalPortions) > 0 {
		fmt.Println(strings.Repeat("═", 80))
		fmt.Println("Removed (not found in additions):")
		fmt.Println()

		for _, portion := range unmatchedRemovalPortions {
			fmt.Printf("From %s:%d\n", portion.Hunk.FilePath, portion.Hunk.StartLine+portion.Start)
			for i := portion.Start; i <= portion.End; i++ {
				fmt.Printf("%s\n", colorize("-"+portion.Hunk.Lines[i].Content, colorRed))
			}
			fmt.Println()
		}
	}

	// Show unmatched addition portions
	if len(unmatchedAdditionPortions) > 0 {
		fmt.Println(strings.Repeat("═", 80))
		fmt.Println("Added (not found in removals):")
		fmt.Println()

		for _, portion := range unmatchedAdditionPortions {
			fmt.Printf("To %s:%d\n", portion.Hunk.FilePath, portion.Hunk.StartLine+portion.Start)
			for i := portion.Start; i <= portion.End; i++ {
				fmt.Printf("%s\n", colorize("+"+portion.Hunk.Lines[i].Content, colorGreen))
			}
			fmt.Println()
		}
	}
}

// UnmatchedPortion represents an unmatched section of a hunk
type UnmatchedPortion struct {
	Hunk  *Hunk
	Start int
	End   int
}

// extractUnmatchedPortions finds line ranges in hunks that weren't matched
func extractUnmatchedPortions(hunks []*Hunk, matchedRanges map[*Hunk][]LineRange) []UnmatchedPortion {
	var unmatched []UnmatchedPortion

	const maxGapSize = 3 // Merge matched ranges if gap is <= 3 lines

	for _, hunk := range hunks {
		ranges := matchedRanges[hunk]
		if len(ranges) == 0 {
			// Entire hunk is unmatched
			unmatched = append(unmatched, UnmatchedPortion{
				Hunk:  hunk,
				Start: 0,
				End:   len(hunk.Lines) - 1,
			})
			continue
		}

		// Sort ranges by start position
		sort.Slice(ranges, func(i, j int) bool {
			return ranges[i].Start < ranges[j].Start
		})

		// Merge ranges that are separated by small gaps
		mergedRanges := []LineRange{ranges[0]}
		for i := 1; i < len(ranges); i++ {
			lastMerged := &mergedRanges[len(mergedRanges)-1]
			current := ranges[i]

			gapSize := current.Start - lastMerged.End - 1
			if gapSize <= maxGapSize {
				// Merge: extend the last merged range to include current
				lastMerged.End = current.End
			} else {
				// Don't merge: add as new range
				mergedRanges = append(mergedRanges, current)
			}
		}

		// Find gaps between merged ranges
		currentPos := 0
		for _, r := range mergedRanges {
			if currentPos < r.Start {
				// Gap before this range
				unmatched = append(unmatched, UnmatchedPortion{
					Hunk:  hunk,
					Start: currentPos,
					End:   r.Start - 1,
				})
			}
			currentPos = r.End + 1
		}

		// Check for unmatched portion after last range
		if currentPos < len(hunk.Lines) {
			unmatched = append(unmatched, UnmatchedPortion{
				Hunk:  hunk,
				Start: currentPos,
				End:   len(hunk.Lines) - 1,
			})
		}
	}

	return unmatched
}

func analyzeGloballyFromDiff(diffPath string) {
	content, err := os.ReadFile(diffPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading diff file: %v\n", err)
		os.Exit(1)
	}

	// Parse all hunks globally (not limited to file pairs)
	allRemovals, allAdditions, err := parseAllHunksGlobally(string(content))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing diff: %v\n", err)
		os.Exit(1)
	}

	// Run global anchor matching
	allSections := matchHunksWithAnchors(allRemovals, allAdditions)

	// Filter out low-quality matches
	const minMatchThreshold = 0.85
	matchedSections := []MatchedSection{}
	for _, section := range allSections {
		if section.MatchScore >= minMatchThreshold {
			matchedSections = append(matchedSections, section)
		}
	}

	// Don't group by file pairs - just show global results
	// This prevents duplicate output when a file has changes to multiple destinations
	printAnchorMatchAnalysis("", "", matchedSections, allRemovals, allAdditions)
}

func analyzeGloballyFromCommit(repo *git.Repository, commitRef string) {
	commitObj, err := resolveCommit(repo, commitRef)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error resolving commit: %v\n", err)
		os.Exit(1)
	}

	parent, err := commitObj.Parent(0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting parent commit: %v\n", err)
		os.Exit(1)
	}

	parentTree, err := parent.Tree()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting parent tree: %v\n", err)
		os.Exit(1)
	}

	commitTree, err := commitObj.Tree()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting commit tree: %v\n", err)
		os.Exit(1)
	}

	patch, err := parentTree.Patch(commitTree)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error generating patch: %v\n", err)
		os.Exit(1)
	}

	// Use the patch string as a diff and analyze globally
	diffContent := patch.String()

	// Parse all hunks globally
	allRemovals, allAdditions, err := parseAllHunksGlobally(diffContent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing diff: %v\n", err)
		os.Exit(1)
	}

	// Run global anchor matching
	allSections := matchHunksWithAnchors(allRemovals, allAdditions)

	// Filter out low-quality matches
	const minMatchThreshold = 0.85
	matchedSections := []MatchedSection{}
	for _, section := range allSections {
		if section.MatchScore >= minMatchThreshold {
			matchedSections = append(matchedSections, section)
		}
	}

	// Don't group by file pairs - just show global results
	// This prevents duplicate output when a file has changes to multiple destinations
	printAnchorMatchAnalysis("", "", matchedSections, allRemovals, allAdditions)
}
