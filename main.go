package main

import (
	"bufio"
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
var diffFile string
var matchStats bool
var grouped bool

func colorize(text, color string) string {
	if noColor {
		return text
	}
	return color + text + colorReset
}

func friendlyGitError(gitOutput string, commit string) string {
	output := strings.TrimSpace(gitOutput)

	// Check for common error patterns
	if strings.Contains(output, "unknown revision") || strings.Contains(output, "ambiguous argument") {
		return fmt.Sprintf(
			"Commit '%s' not found in this repository.\n\n"+
				"Suggestions:\n"+
				"  • Check if you're in the correct git repository\n"+
				"  • Verify the commit hash: git log --oneline\n"+
				"  • Try the full commit hash instead of abbreviated\n"+
				"  • Make sure you've fetched the latest changes: git fetch",
			commit)
	}

	if strings.Contains(output, "not a git repository") {
		return "Not a git repository.\n\n" +
			"This tool must be run inside a git repository.\n" +
			"Try: git init (to create a new repo) or cd to an existing repo."
	}

	if strings.Contains(output, "does not have any commits") {
		return "Repository has no commits yet.\n\n" +
			"Create your first commit with:\n" +
			"  git add .\n" +
			"  git commit -m \"Initial commit\""
	}

	// Default: show the git error but make it clear it's from git
	return fmt.Sprintf("Git error:\n%s", output)
}

type Line struct {
	Content    string
	LineNumber int
	Normalized string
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
	flag.BoolVar(&grouped, "grouped", false, "Show grouped output by hunk relationship type")
	flag.Parse()

	if diffFile != "" {
		pairs, err := detectFilePairsFromDiff(diffFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error parsing diff file: %v\n", err)
			os.Exit(1)
		}

		if len(pairs) == 0 {
			fmt.Fprintf(os.Stderr, "No file pairs detected in diff file\n")
			os.Exit(1)
		}

		for i, pair := range pairs {
			if i > 0 {
				fmt.Println("\n" + strings.Repeat("=", 80) + "\n")
			}
			analyzeFilePairFromDiff(diffFile, pair.Source, pair.Dest)
		}
		return
	}

	if flag.NArg() != 1 && flag.NArg() != 3 {
		flag.Usage()
		os.Exit(1)
	}

	repo, err := openRepository()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening git repository: %v\n", err)
		os.Exit(1)
	}

	commit := flag.Arg(0)

	if flag.NArg() == 1 {
		pairs, err := detectFilePairs(repo, commit)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error detecting file pairs: %v\n", err)
			os.Exit(1)
		}

		if len(pairs) == 0 {
			fmt.Fprintf(os.Stderr, "No file pairs detected in commit %s\n", commit)
			fmt.Fprintf(os.Stderr, "Use explicit mode: %s <commit> <source-file> <dest-file>\n", os.Args[0])
			os.Exit(1)
		}

		for i, pair := range pairs {
			if i > 0 {
				fmt.Println("\n" + strings.Repeat("=", 80) + "\n")
			}
			analyzeFilePair(repo, commit, pair.Source, pair.Dest)
		}
		return
	}

	sourceFile := flag.Arg(1)
	destFile := flag.Arg(2)
	analyzeFilePair(repo, commit, sourceFile, destFile)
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

func detectFilePairsFromDiff(diffPath string) ([]FilePair, error) {
	content, err := os.ReadFile(diffPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read diff file: %w", err)
	}

	type fileWithDiff struct {
		path         string
		status       string
		removedLines []Line
		addedLines   []Line
	}

	filesWithDiffs := make(map[string]*fileWithDiff)

	var currentFile string
	var currentStatus string
	lineNum := 0
	inHunk := false

	scanner := bufio.NewScanner(strings.NewReader(string(content)))
	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "diff --git") {
			inHunk = false
			currentFile = ""
			currentStatus = ""
			continue
		}

		if strings.HasPrefix(line, "--- ") {
			path := strings.TrimPrefix(line, "--- ")
			if strings.HasPrefix(path, "a/") {
				path = strings.TrimPrefix(path, "a/")
			}
			if path == "/dev/null" {
				currentStatus = "A"
			} else {
				currentFile = path
				currentStatus = "M"
				if filesWithDiffs[currentFile] == nil {
					filesWithDiffs[currentFile] = &fileWithDiff{
						path:   currentFile,
						status: currentStatus,
					}
				}
			}
			continue
		}

		if strings.HasPrefix(line, "+++ ") {
			path := strings.TrimPrefix(line, "+++ ")
			if strings.HasPrefix(path, "b/") {
				path = strings.TrimPrefix(path, "b/")
			}
			if path != "/dev/null" {
				if currentStatus == "A" {
					currentFile = path
					filesWithDiffs[currentFile] = &fileWithDiff{
						path:   currentFile,
						status: "A",
					}
				} else if filesWithDiffs[currentFile] != nil {
					filesWithDiffs[currentFile].status = currentStatus
				}
			}
			continue
		}

		if strings.HasPrefix(line, "@@") {
			inHunk = true
			lineNum = 0
			continue
		}

		if !inHunk || currentFile == "" {
			continue
		}

		if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			lineNum++
			content := strings.TrimPrefix(line, "-")
			normalized := normalize(content)
			filesWithDiffs[currentFile].removedLines = append(
				filesWithDiffs[currentFile].removedLines,
				Line{Content: content, LineNumber: lineNum, Normalized: normalized},
			)
		} else if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			lineNum++
			content := strings.TrimPrefix(line, "+")
			normalized := normalize(content)
			filesWithDiffs[currentFile].addedLines = append(
				filesWithDiffs[currentFile].addedLines,
				Line{Content: content, LineNumber: lineNum, Normalized: normalized},
			)
		}
	}

	lineToAddedFiles := make(map[string][]string)
	for _, f := range filesWithDiffs {
		if f.status != "A" {
			continue
		}
		uniqueLines := make(map[string]bool)
		for _, line := range f.addedLines {
			if line.Normalized != "" && len(line.Normalized) > 2 {
				uniqueLines[line.Normalized] = true
			}
		}
		for lineNorm := range uniqueLines {
			lineToAddedFiles[lineNorm] = append(lineToAddedFiles[lineNorm], f.path)
		}
	}

	var modifiedFiles []*fileWithDiff
	for filepath, f := range filesWithDiffs {
		if f.status == "M" && len(f.removedLines) >= 2 {
			modifiedFiles = append(modifiedFiles, filesWithDiffs[filepath])
		}
	}

	sort.Slice(modifiedFiles, func(i, j int) bool {
		return len(modifiedFiles[i].removedLines) > len(modifiedFiles[j].removedLines)
	})

	var pairs []FilePair
	usedAdded := make(map[string]bool)

	for _, source := range modifiedFiles {
		uniqueRemovedLines := make(map[string]bool)
		for _, line := range source.removedLines {
			if line.Normalized != "" && len(line.Normalized) > 2 {
				uniqueRemovedLines[line.Normalized] = true
			}
		}

		matchCounts := make(map[string]int)
		for lineNorm := range uniqueRemovedLines {
			addedFiles := lineToAddedFiles[lineNorm]
			for _, destPath := range addedFiles {
				if !usedAdded[destPath] {
					matchCounts[destPath]++
				}
			}
		}

		var bestMatch string
		bestCount := 0
		for destPath, count := range matchCounts {
			if count > bestCount {
				bestCount = count
				bestMatch = destPath
			}
		}

		if matchStats && len(matchCounts) > 0 {
			fmt.Fprintf(os.Stderr, "\n%s (%d removed lines, %d unique):\n", source.path, len(source.removedLines), len(uniqueRemovedLines))
			for destPath, count := range matchCounts {
				fmt.Fprintf(os.Stderr, "  %3d matches -> %s\n", count, destPath)
			}
		}

		minMatchThreshold := len(uniqueRemovedLines) / 3
		if minMatchThreshold < 1 {
			minMatchThreshold = 1
		}

		if bestCount >= minMatchThreshold && bestCount >= 1 {
			if matchStats {
				fmt.Fprintf(os.Stderr, "  SELECTED: %s (threshold: %d)\n", bestMatch, minMatchThreshold)
			}
			pairs = append(pairs, FilePair{
				Source: source.path,
				Dest:   bestMatch,
			})
			usedAdded[bestMatch] = true
		} else if matchStats {
			fmt.Fprintf(os.Stderr, "  NO MATCH (best: %d, threshold: %d)\n", bestCount, minMatchThreshold)
		}
	}

	return pairs, nil
}

func analyzeFilePairFromDiff(diffPath string, sourceFile, destFile string) {
	content, err := os.ReadFile(diffPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading diff file: %v\n", err)
		os.Exit(1)
	}

	removed := extractLinesFromDiff(string(content), sourceFile, "-")
	added := extractLinesFromDiff(string(content), destFile, "+")

	for i := range removed {
		removed[i].Normalized = normalize(removed[i].Content)
	}
	for i := range added {
		added[i].Normalized = normalize(added[i].Content)
	}

	if grouped {
		// Use grouped output format
		removalHunks, additionHunks, mixedHunks := extractHunks(removed, added)
		matrix := buildOverlapMatrix(removalHunks, additionHunks, 0.7)
		relationships := detectRelationships(matrix, 0.9)
		printHunkAnalysis(sourceFile, destFile, relationships, mixedHunks)
	} else {
		// Use original line-based output
		result := compareMoves(removed, added)
		printResults(sourceFile, destFile, result)
	}
}

func extractLinesFromDiff(content, targetFile, prefix string) []Line {
	var lines []Line
	var currentFile string
	lineNum := 0
	inHunk := false
	inTarget := false

	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "--- ") {
			path := strings.TrimPrefix(line, "--- a/")
			if path == targetFile {
				currentFile = path
				inTarget = true
			} else {
				inTarget = false
			}
			inHunk = false
			continue
		}

		if strings.HasPrefix(line, "+++ ") {
			path := strings.TrimPrefix(line, "+++ b/")
			if path == targetFile {
				currentFile = path
				inTarget = true
			} else if inTarget {
				inTarget = (currentFile == targetFile)
			}
			continue
		}

		if strings.HasPrefix(line, "@@") {
			if inTarget {
				inHunk = true
				lineNum = 0
			}
			continue
		}

		if !inHunk || !inTarget {
			continue
		}

		if strings.HasPrefix(line, prefix) && !strings.HasPrefix(line, "---") && !strings.HasPrefix(line, "+++") {
			lineNum++
			content := strings.TrimPrefix(line, prefix)
			lines = append(lines, Line{
				Content:    content,
				LineNumber: lineNum,
			})
		}
	}

	return lines
}

func detectFilePairs(repo *git.Repository, commit string) ([]FilePair, error) {
	commitObj, err := resolveCommit(repo, commit)
	if err != nil {
		return nil, err
	}

	parent, err := commitObj.Parent(0)
	if err != nil {
		return nil, fmt.Errorf("failed to get parent commit: %w", err)
	}

	parentTree, err := parent.Tree()
	if err != nil {
		return nil, fmt.Errorf("failed to get parent tree: %w", err)
	}

	commitTree, err := commitObj.Tree()
	if err != nil {
		return nil, fmt.Errorf("failed to get commit tree: %w", err)
	}

	changes, err := parentTree.Diff(commitTree)
	if err != nil {
		return nil, fmt.Errorf("failed to get diff: %w", err)
	}

	type fileInfo struct {
		path   string
		status string
	}

	var files []fileInfo
	for _, change := range changes {
		var status string
		var path string

		if change.From.Name == "" {
			status = "A"
			path = change.To.Name
		} else if change.To.Name == "" {
			status = "D"
			path = change.From.Name
		} else {
			status = "M"
			path = change.To.Name
		}

		files = append(files, fileInfo{
			path:   path,
			status: status,
		})
	}

	type fileWithDiff struct {
		path         string
		status       string
		removedLines []Line
		addedLines   []Line
	}

	var filesWithDiffs []fileWithDiff
	for _, f := range files {
		removedLines, _ := extractDiffLines(repo, commit, f.path, "-")
		addedLines, _ := extractDiffLines(repo, commit, f.path, "+")

		for i := range removedLines {
			removedLines[i].Normalized = normalize(removedLines[i].Content)
		}
		for i := range addedLines {
			addedLines[i].Normalized = normalize(addedLines[i].Content)
		}

		filesWithDiffs = append(filesWithDiffs, fileWithDiff{
			path:         f.path,
			status:       f.status,
			removedLines: removedLines,
			addedLines:   addedLines,
		})
	}

	lineToAddedFiles := make(map[string][]string)
	for _, f := range filesWithDiffs {
		if f.status != "A" {
			continue
		}
		uniqueLines := make(map[string]bool)
		for _, line := range f.addedLines {
			if line.Normalized != "" && len(line.Normalized) > 2 {
				uniqueLines[line.Normalized] = true
			}
		}
		for lineNorm := range uniqueLines {
			lineToAddedFiles[lineNorm] = append(lineToAddedFiles[lineNorm], f.path)
		}
	}

	var modifiedFiles []fileWithDiff
	for _, f := range filesWithDiffs {
		if f.status == "M" && len(f.removedLines) >= 2 {
			modifiedFiles = append(modifiedFiles, f)
		}
	}

	sort.Slice(modifiedFiles, func(i, j int) bool {
		return len(modifiedFiles[i].removedLines) > len(modifiedFiles[j].removedLines)
	})

	var pairs []FilePair
	usedAdded := make(map[string]bool)

	for _, source := range modifiedFiles {
		uniqueRemovedLines := make(map[string]bool)
		for _, line := range source.removedLines {
			if line.Normalized != "" && len(line.Normalized) > 2 {
				uniqueRemovedLines[line.Normalized] = true
			}
		}

		matchCounts := make(map[string]int)
		for lineNorm := range uniqueRemovedLines {
			addedFiles := lineToAddedFiles[lineNorm]
			for _, destPath := range addedFiles {
				if !usedAdded[destPath] {
					matchCounts[destPath]++
				}
			}
		}

		var bestMatch string
		bestCount := 0
		for destPath, count := range matchCounts {
			if count > bestCount {
				bestCount = count
				bestMatch = destPath
			}
		}

		if matchStats && len(matchCounts) > 0 {
			fmt.Fprintf(os.Stderr, "\n%s (%d removed lines, %d unique):\n", source.path, len(source.removedLines), len(uniqueRemovedLines))
			for destPath, count := range matchCounts {
				fmt.Fprintf(os.Stderr, "  %3d matches -> %s\n", count, destPath)
			}
		}

		minMatchThreshold := len(uniqueRemovedLines) / 3
		if minMatchThreshold < 1 {
			minMatchThreshold = 1
		}

		if bestCount >= minMatchThreshold && bestCount >= 1 {
			if matchStats {
				fmt.Fprintf(os.Stderr, "  SELECTED: %s (threshold: %d)\n", bestMatch, minMatchThreshold)
			}
			pairs = append(pairs, FilePair{
				Source: source.path,
				Dest:   bestMatch,
			})
			usedAdded[bestMatch] = true
		} else if matchStats {
			fmt.Fprintf(os.Stderr, "  NO MATCH (best: %d, threshold: %d)\n", bestCount, minMatchThreshold)
		}
	}

	return pairs, nil
}

func getDir(path string) string {
	lastSlash := strings.LastIndex(path, "/")
	if lastSlash == -1 {
		return "."
	}
	return path[:lastSlash]
}

func hasLineChanges(repo *git.Repository, commit, file, prefix string) (bool, error) {
	lines, err := extractDiffLines(repo, commit, file, prefix)
	if err != nil {
		return false, err
	}
	return len(lines) > 0, nil
}

func countLineChanges(repo *git.Repository, commit, file, prefix string) (int, error) {
	lines, err := extractDiffLines(repo, commit, file, prefix)
	if err != nil {
		return 0, nil
	}
	return len(lines), nil
}

func analyzeFilePair(repo *git.Repository, commit, sourceFile, destFile string) {
	removed, err := getRemovedLines(repo, commit, sourceFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting removed lines: %v\n", err)
		os.Exit(1)
	}

	added, err := getAddedLines(repo, commit, destFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting added lines: %v\n", err)
		os.Exit(1)
	}

	// Normalize all lines
	for i := range removed {
		removed[i].Normalized = normalize(removed[i].Content)
	}
	for i := range added {
		added[i].Normalized = normalize(added[i].Content)
	}

	if grouped {
		// Use grouped output format
		removalHunks, additionHunks, mixedHunks := extractHunks(removed, added)
		matrix := buildOverlapMatrix(removalHunks, additionHunks, 0.7)
		relationships := detectRelationships(matrix, 0.9)
		printHunkAnalysis(sourceFile, destFile, relationships, mixedHunks)
	} else {
		// Use original line-based output
		result := compareMoves(removed, added)
		printResults(sourceFile, destFile, result)
	}
}

func getRemovedLines(repo *git.Repository, commit, file string) ([]Line, error) {
	return extractDiffLines(repo, commit, file, "-")
}

func getAddedLines(repo *git.Repository, commit, file string) ([]Line, error) {
	return extractDiffLines(repo, commit, file, "+")
}

func extractDiffLines(repo *git.Repository, commit, file, prefix string) ([]Line, error) {
	commitObj, err := resolveCommit(repo, commit)
	if err != nil {
		return nil, fmt.Errorf("commit '%s' not found: %w", commit, err)
	}

	parent, err := commitObj.Parent(0)
	if err != nil {
		return nil, fmt.Errorf("failed to get parent commit: %w", err)
	}

	parentTree, err := parent.Tree()
	if err != nil {
		return nil, fmt.Errorf("failed to get parent tree: %w", err)
	}

	commitTree, err := commitObj.Tree()
	if err != nil {
		return nil, fmt.Errorf("failed to get commit tree: %w", err)
	}

	changes, err := parentTree.Diff(commitTree)
	if err != nil {
		return nil, fmt.Errorf("failed to get diff: %w", err)
	}

	var targetChange *object.Change
	for _, change := range changes {
		name := change.To.Name
		if name == "" {
			name = change.From.Name
		}
		if name == file {
			targetChange = change
			break
		}
	}

	if targetChange == nil {
		return nil, fmt.Errorf("file '%s' was not modified in commit %s", file, commit)
	}

	patch, err := targetChange.Patch()
	if err != nil {
		return nil, fmt.Errorf("failed to get patch: %w", err)
	}

	var lines []Line
	scanner := bufio.NewScanner(strings.NewReader(patch.String()))
	lineNum := 0
	inDiff := false

	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "@@") {
			inDiff = true
			continue
		}

		if !inDiff {
			continue
		}

		if strings.HasPrefix(line, prefix) && !strings.HasPrefix(line, "---") && !strings.HasPrefix(line, "+++") {
			lineNum++
			content := strings.TrimPrefix(line, prefix)
			lines = append(lines, Line{
				Content:    content,
				LineNumber: lineNum,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanner error: %w", err)
	}

	return lines, nil
}

func normalize(s string) string {
	return strings.TrimSpace(s)
}

func compareMoves(removed, added []Line) DiffResult {
	result := DiffResult{
		Removed: removed,
		Added:   added,
	}

	// Convert lines to normalized strings for sequence matching
	removedStrs := make([]string, len(removed))
	for i, line := range removed {
		removedStrs[i] = line.Normalized
	}

	addedStrs := make([]string, len(added))
	for i, line := range added {
		addedStrs[i] = line.Normalized
	}

	// Use SequenceMatcher to get proper alignment
	matcher := difflib.NewMatcher(removedStrs, addedStrs)
	opcodes := matcher.GetOpCodes()

	// First pass: collect all removed/added lines that SequenceMatcher didn't pair
	var unmatchedRemoved []int
	var unmatchedAdded []int

	for _, op := range opcodes {
		switch op.Tag {
		case 'e': // equal - pure move
			count := op.I2 - op.I1
			result.PureMove += count

		case 'r': // replace block - check for exact matches first
			usedAdded := make(map[int]bool)
			usedRemoved := make(map[int]bool)

			// Find exact matches within replace block (reordered code)
			for i := op.I1; i < op.I2; i++ {
				for j := op.J1; j < op.J2; j++ {
					if usedAdded[j] {
						continue
					}
					if removed[i].Normalized == added[j].Normalized {
						result.PureMove++
						usedAdded[j] = true
						usedRemoved[i] = true
						break
					}
				}
			}

			// Collect unmatched lines from this block
			for i := op.I1; i < op.I2; i++ {
				if !usedRemoved[i] {
					unmatchedRemoved = append(unmatchedRemoved, i)
				}
			}
			for j := op.J1; j < op.J2; j++ {
				if !usedAdded[j] {
					unmatchedAdded = append(unmatchedAdded, j)
				}
			}

		case 'd': // delete - collect for matching
			for i := op.I1; i < op.I2; i++ {
				unmatchedRemoved = append(unmatchedRemoved, i)
			}

		case 'i': // insert - collect for matching
			for j := op.J1; j < op.J2; j++ {
				unmatchedAdded = append(unmatchedAdded, j)
			}
		}
	}

	// Second pass: check unmatched deletes/inserts for exact matches (reordered code)
	usedAdded := make(map[int]bool)
	usedRemoved := make(map[int]bool)

	for _, i := range unmatchedRemoved {
		for _, j := range unmatchedAdded {
			if usedAdded[j] {
				continue
			}
			if removed[i].Normalized == added[j].Normalized {
				result.PureMove++
				usedAdded[j] = true
				usedRemoved[i] = true
				break
			}
		}
	}

	// Third pass: pair remaining unmatched lines using word similarity
	for _, i := range unmatchedRemoved {
		if usedRemoved[i] {
			continue
		}

		bestMatch := -1
		bestScore := 0

		remWords := strings.Fields(removed[i].Normalized)
		for _, j := range unmatchedAdded {
			if usedAdded[j] {
				continue
			}

			addWords := strings.Fields(added[j].Normalized)
			score := countCommonWords(remWords, addWords)

			if score > bestScore {
				bestScore = score
				bestMatch = j
			}
		}

		diff := Difference{RemovedLine: removed[i]}
		if bestMatch >= 0 && bestScore > 0 {
			addedLine := added[bestMatch]
			diff.AddedLine = &addedLine
			usedAdded[bestMatch] = true
		}

		result.Substantive = append(result.Substantive, diff)
	}

	// Handle unmatched added lines
	for _, j := range unmatchedAdded {
		if !usedAdded[j] {
			result.Substantive = append(result.Substantive, Difference{
				RemovedLine: Line{Content: "", LineNumber: 0},
				AddedLine:   &added[j],
			})
		}
	}

	return result
}

func countCommonWords(a, b []string) int {
	wordSet := make(map[string]bool)
	for _, word := range a {
		wordSet[word] = true
	}

	count := 0
	for _, word := range b {
		if wordSet[word] {
			count++
		}
	}
	return count
}

func printResults(sourceFile, destFile string, result DiffResult) {
	// Header like unified diff
	fmt.Printf("--- %s\n", sourceFile)
	fmt.Printf("+++ %s\n", destFile)

	if len(result.Substantive) == 0 {
		fmt.Println("\nNo substantive changes found - perfect extraction!")
	} else {
		fmt.Printf("\nSubstantive changes (%d):\n", len(result.Substantive))

		for _, diff := range result.Substantive {
			fmt.Println() // Blank line before each change
			if diff.RemovedLine.Content != "" && diff.AddedLine != nil {
				// Changed line - show both
				fmt.Printf("%s\n", colorize("-"+diff.RemovedLine.Content, colorRed))
				fmt.Printf("%s\n", colorize("+"+diff.AddedLine.Content, colorGreen))
			} else if diff.RemovedLine.Content != "" {
				// Removed only (not in destination)
				fmt.Printf("%s\n", colorize("-"+diff.RemovedLine.Content, colorRed))
			} else if diff.AddedLine != nil {
				// Added only (not in source)
				fmt.Printf("%s\n", colorize("+"+diff.AddedLine.Content, colorGreen))
			}
		}
	}

	total := result.PureMove + len(result.Substantive)
	purity := 0
	if total > 0 {
		purity = (result.PureMove * 100) / total
	}

	// Summary - plain text, only diff lines colored
	fmt.Printf("\nPure moves: %d lines\n", result.PureMove)
	fmt.Printf("Substantive changes: %d lines\n", len(result.Substantive))
	fmt.Printf("Extraction is %d%% pure\n", purity)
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
func fuzzyMatchLines(lines1, lines2 []Line, threshold float64) (int, int) {
	if len(lines1) == 0 {
		return 0, 0
	}

	matches := 0
	used := make(map[int]bool)

	for _, line1 := range lines1 {
		bestScore := 0.0
		bestIdx := -1

		for j, line2 := range lines2 {
			if used[j] {
				continue
			}

			score := fuzzyMatchScore(line1.Normalized, line2.Normalized)
			if score > bestScore {
				bestScore = score
				bestIdx = j
			}
		}

		if bestScore >= threshold {
			matches++
			if bestIdx >= 0 {
				used[bestIdx] = true
			}
		}
	}

	return matches, len(lines1)
}

// calculateHunkMatchScore computes match score between two hunks
func calculateHunkMatchScore(removal, addition *Hunk, threshold float64) HunkMatch {
	matchedLines, totalLines := fuzzyMatchLines(removal.Lines, addition.Lines, threshold)

	score := 0.0
	if totalLines > 0 {
		score = float64(matchedLines) / float64(totalLines)
	}

	return HunkMatch{
		RemovalHunk:  removal,
		AdditionHunk: addition,
		MatchScore:   score,
		MatchedLines: matchedLines,
	}
}

// buildOverlapMatrix calculates match scores between all removal and addition hunks
// Returns a map: removal hunk -> (addition hunk -> match)
func buildOverlapMatrix(removals, additions []*Hunk, lineThreshold float64) map[*Hunk]map[*Hunk]HunkMatch {
	matrix := make(map[*Hunk]map[*Hunk]HunkMatch)

	for _, removal := range removals {
		matrix[removal] = make(map[*Hunk]HunkMatch)
		for _, addition := range additions {
			match := calculateHunkMatchScore(removal, addition, lineThreshold)
			matrix[removal][addition] = match
		}
	}

	return matrix
}

// detectRelationships analyzes the overlap matrix to identify hunk relationships
// (1:1 moves, splits, merges, unmatched)
func detectRelationships(matrix map[*Hunk]map[*Hunk]HunkMatch, hunkThreshold float64) []HunkRelationship {
	var relationships []HunkRelationship

	// Track which additions have been used
	usedAdditions := make(map[*Hunk]bool)

	// Track removals that match multiple additions (potential splits)
	for removal, additionMatches := range matrix {
		var matchedAdditions []*Hunk
		var matches []HunkMatch

		for addition, match := range additionMatches {
			if match.MatchScore >= hunkThreshold {
				matchedAdditions = append(matchedAdditions, addition)
				matches = append(matches, match)
			}
		}

		if len(matchedAdditions) == 0 {
			// Unmatched removal
			relationships = append(relationships, HunkRelationship{
				Type:          "removed",
				RemovalHunks:  []*Hunk{removal},
				AdditionHunks: []*Hunk{},
				Matches:       []HunkMatch{},
			})
		} else if len(matchedAdditions) == 1 {
			// Potential 1:1 move (verify it's not also a merge)
			// Mark addition as used temporarily
			usedAdditions[matchedAdditions[0]] = true

			relationships = append(relationships, HunkRelationship{
				Type:          "move",
				RemovalHunks:  []*Hunk{removal},
				AdditionHunks: matchedAdditions,
				Matches:       matches,
			})
		} else {
			// Split: one removal matches multiple additions
			for _, addition := range matchedAdditions {
				usedAdditions[addition] = true
			}

			relationships = append(relationships, HunkRelationship{
				Type:          "split",
				RemovalHunks:  []*Hunk{removal},
				AdditionHunks: matchedAdditions,
				Matches:       matches,
			})
		}
	}

	// Second pass: detect merges (multiple removals → one addition)
	// Look for additions that appear in multiple relationships
	additionToRemovals := make(map[*Hunk][]*Hunk)
	additionToMatches := make(map[*Hunk][]HunkMatch)

	for removal, additionMatches := range matrix {
		for addition, match := range additionMatches {
			if match.MatchScore >= hunkThreshold {
				additionToRemovals[addition] = append(additionToRemovals[addition], removal)
				additionToMatches[addition] = append(additionToMatches[addition], match)
			}
		}
	}

	// Update relationships: convert "move" to "merge" if multiple removals match same addition
	updatedRelationships := make([]HunkRelationship, 0, len(relationships))
	processedAdditions := make(map[*Hunk]bool)

	for _, rel := range relationships {
		if rel.Type == "move" && len(rel.AdditionHunks) == 1 {
			addition := rel.AdditionHunks[0]
			if processedAdditions[addition] {
				// Already handled as part of a merge
				continue
			}

			// Check if this addition has multiple removals
			removals := additionToRemovals[addition]
			if len(removals) > 1 {
				// This is a merge
				updatedRelationships = append(updatedRelationships, HunkRelationship{
					Type:          "merge",
					RemovalHunks:  removals,
					AdditionHunks: []*Hunk{addition},
					Matches:       additionToMatches[addition],
				})
				processedAdditions[addition] = true
			} else {
				// Keep as 1:1 move
				updatedRelationships = append(updatedRelationships, rel)
				processedAdditions[addition] = true
			}
		} else if rel.Type == "split" {
			// Mark all additions in this split as processed
			for _, addition := range rel.AdditionHunks {
				processedAdditions[addition] = true
			}
			updatedRelationships = append(updatedRelationships, rel)
		} else {
			updatedRelationships = append(updatedRelationships, rel)
		}
	}

	// Find unmatched additions
	for addition := range additionToRemovals {
		if !processedAdditions[addition] && len(additionToRemovals[addition]) == 0 {
			updatedRelationships = append(updatedRelationships, HunkRelationship{
				Type:          "added",
				RemovalHunks:  []*Hunk{},
				AdditionHunks: []*Hunk{addition},
				Matches:       []HunkMatch{},
			})
		}
	}

	// Also check for additions that were never scored above threshold
	for _, additionMatches := range matrix {
		for addition := range additionMatches {
			if !processedAdditions[addition] && !usedAdditions[addition] {
				hasMatch := false
				for _, match := range additionMatches {
					if match.AdditionHunk == addition && match.MatchScore >= hunkThreshold {
						hasMatch = true
						break
					}
				}
				if !hasMatch {
					updatedRelationships = append(updatedRelationships, HunkRelationship{
						Type:          "added",
						RemovalHunks:  []*Hunk{},
						AdditionHunks: []*Hunk{addition},
						Matches:       []HunkMatch{},
					})
					processedAdditions[addition] = true
				}
			}
		}
	}

	return updatedRelationships
}

// extractHunks separates removed and added lines into hunks
func extractHunks(removed, added []Line) ([]*Hunk, []*Hunk, []*Hunk) {
	var removalHunks []*Hunk
	var additionHunks []*Hunk
	var mixedHunks []*Hunk

	// For now, treat all removed lines as one hunk and all added lines as one hunk
	// This is a simplified version - could be enhanced to detect actual hunk boundaries
	if len(removed) > 0 {
		removalHunks = append(removalHunks, &Hunk{
			Lines:      removed,
			StartLine:  removed[0].LineNumber,
			IsRemoval:  true,
			IsAddition: false,
			IsMixed:    false,
		})
	}

	if len(added) > 0 {
		additionHunks = append(additionHunks, &Hunk{
			Lines:      added,
			StartLine:  added[0].LineNumber,
			IsRemoval:  false,
			IsAddition: true,
			IsMixed:    false,
		})
	}

	return removalHunks, additionHunks, mixedHunks
}

// characterDiff returns strings highlighting character-level differences
func characterDiff(s1, s2 string) (string, string) {
	// Use difflib for character-level diff
	chars1 := strings.Split(s1, "")
	chars2 := strings.Split(s2, "")

	matcher := difflib.NewMatcher(chars1, chars2)
	opcodes := matcher.GetOpCodes()

	var result1, result2 strings.Builder

	for _, op := range opcodes {
		switch op.Tag {
		case 'e': // equal
			result1.WriteString(s1[op.I1:op.I2])
			result2.WriteString(s2[op.J1:op.J2])
		case 'r': // replace
			result1.WriteString(colorize(s1[op.I1:op.I2], colorRed))
			result2.WriteString(colorize(s2[op.J1:op.J2], colorGreen))
		case 'd': // delete
			result1.WriteString(colorize(s1[op.I1:op.I2], colorRed))
		case 'i': // insert
			result2.WriteString(colorize(s2[op.J1:op.J2], colorGreen))
		}
	}

	return result1.String(), result2.String()
}

// printHunkAnalysis prints grouped output by hunk relationship type
func printHunkAnalysis(sourceFile, destFile string, relationships []HunkRelationship, mixed []*Hunk) {
	fmt.Printf("--- %s\n", sourceFile)
	fmt.Printf("+++ %s\n", destFile)
	fmt.Println()

	// Calculate summary statistics
	var pureMovesCount, pureLinesCount int
	var splitsCount, mergesCount, addedCount, removedCount int

	for _, rel := range relationships {
		switch rel.Type {
		case "move":
			pureMovesCount++
			for _, hunk := range rel.RemovalHunks {
				pureLinesCount += len(hunk.Lines)
			}
		case "split":
			splitsCount++
		case "merge":
			mergesCount++
		case "added":
			addedCount++
		case "removed":
			removedCount++
		}
	}

	// Print summary
	fmt.Println("Summary:")
	fmt.Printf("  Pure moves:     %d hunks, %d lines\n", pureMovesCount, pureLinesCount)
	if splitsCount > 0 {
		fmt.Printf("  Splits:         %d\n", splitsCount)
	}
	if mergesCount > 0 {
		fmt.Printf("  Merges:         %d\n", mergesCount)
	}
	if addedCount > 0 {
		fmt.Printf("  Added:          %d hunks\n", addedCount)
	}
	if removedCount > 0 {
		fmt.Printf("  Removed:        %d hunks\n", removedCount)
	}
	fmt.Println()

	// Print simple moves (1:1 matches above 90%)
	hasMoves := false
	for _, rel := range relationships {
		if rel.Type == "move" {
			if !hasMoves {
				fmt.Println(strings.Repeat("═", 80))
				fmt.Println("Simple moves (1:1 matches above 90%):")
				fmt.Println()
				hasMoves = true
			}

			match := rel.Matches[0]
			fmt.Printf("Hunk: (%.0f%% match)\n", match.MatchScore*100)

			// Show line-by-line differences using proper sequence matching
			remLines := match.RemovalHunk.Lines
			addLines := match.AdditionHunk.Lines

			// Use difflib to properly align the lines
			remStrs := make([]string, len(remLines))
			for i, line := range remLines {
				remStrs[i] = line.Normalized
			}
			addStrs := make([]string, len(addLines))
			for i, line := range addLines {
				addStrs[i] = line.Normalized
			}

			matcher := difflib.NewMatcher(remStrs, addStrs)
			opcodes := matcher.GetOpCodes()

			hasOutput := false
			for _, op := range opcodes {
				switch op.Tag {
				case 'e': // equal - skip identical lines
					continue
				case 'r': // replace - show character-level diff
					for i := 0; i < (op.I2 - op.I1); i++ {
						remIdx := op.I1 + i
						addIdx := op.J1 + i
						if addIdx < op.J2 {
							remContent := remLines[remIdx].Content
							addContent := addLines[addIdx].Content
							// Only show character diff if lines are somewhat similar
							score := fuzzyMatchScore(remLines[remIdx].Normalized, addLines[addIdx].Normalized)
							if score > 0.5 {
								diff1, diff2 := characterDiff(remContent, addContent)
								fmt.Printf("  %s\n", colorize("-", colorRed)+diff1)
								fmt.Printf("  %s\n", colorize("+", colorGreen)+diff2)
							} else {
								fmt.Printf("  %s\n", colorize("-"+remContent, colorRed))
								fmt.Printf("  %s\n", colorize("+"+addContent, colorGreen))
							}
							hasOutput = true
						} else {
							fmt.Printf("  %s\n", colorize("-"+remLines[remIdx].Content, colorRed))
							hasOutput = true
						}
					}
					// Handle any extra added lines in this replace block
					for i := (op.I2 - op.I1); i < (op.J2 - op.J1); i++ {
						addIdx := op.J1 + i
						fmt.Printf("  %s\n", colorize("+"+addLines[addIdx].Content, colorGreen))
						hasOutput = true
					}
				case 'd': // delete
					for i := op.I1; i < op.I2; i++ {
						fmt.Printf("  %s\n", colorize("-"+remLines[i].Content, colorRed))
						hasOutput = true
					}
				case 'i': // insert
					for i := op.J1; i < op.J2; i++ {
						fmt.Printf("  %s\n", colorize("+"+addLines[i].Content, colorGreen))
						hasOutput = true
					}
				}
			}

			if !hasOutput {
				fmt.Println("  (no differences)")
			}
			fmt.Println()
		}
	}

	// Print splits (1 → many)
	hasSplits := false
	for _, rel := range relationships {
		if rel.Type == "split" {
			if !hasSplits {
				fmt.Println(strings.Repeat("═", 80))
				fmt.Println("Splits (1 → many):")
				fmt.Println()
				hasSplits = true
			}

			removal := rel.RemovalHunks[0]
			fmt.Printf("Hunk from %s:%d-%d split into:\n",
				sourceFile,
				removal.StartLine,
				removal.StartLine+len(removal.Lines)-1)

			for i, match := range rel.Matches {
				addition := rel.AdditionHunks[i]
				percentage := float64(len(addition.Lines)) / float64(len(removal.Lines)) * 100
				fmt.Printf("  → %s:%d-%d (%.0f%% of original, %.0f%% match)\n",
					destFile,
					addition.StartLine,
					addition.StartLine+len(addition.Lines)-1,
					percentage,
					match.MatchScore*100)

				// Show differences
				fmt.Println("    Lines with differences:")
				remLines := removal.Lines
				addLines := addition.Lines

				for j := 0; j < len(addLines) && j < len(remLines); j++ {
					if remLines[j].Normalized != addLines[j].Normalized {
						diff1, diff2 := characterDiff(remLines[j].Content, addLines[j].Content)
						fmt.Printf("      %s\n", colorize("-", colorRed)+diff1)
						fmt.Printf("      %s\n", colorize("+", colorGreen)+diff2)
					}
				}
			}
			fmt.Println()
		}
	}

	// Print merges (many → 1)
	hasMerges := false
	for _, rel := range relationships {
		if rel.Type == "merge" {
			if !hasMerges {
				fmt.Println(strings.Repeat("═", 80))
				fmt.Println("Merges (many → 1):")
				fmt.Println()
				hasMerges = true
			}

			addition := rel.AdditionHunks[0]
			fmt.Printf("Hunks merged into %s:%d-%d:\n",
				destFile,
				addition.StartLine,
				addition.StartLine+len(addition.Lines)-1)

			for i, match := range rel.Matches {
				removal := rel.RemovalHunks[i]
				fmt.Printf("  ← %s:%d-%d (%.0f%% match)\n",
					sourceFile,
					removal.StartLine,
					removal.StartLine+len(removal.Lines)-1,
					match.MatchScore*100)
			}
			fmt.Println()
		}
	}

	// Print added hunks
	hasAdded := false
	for _, rel := range relationships {
		if rel.Type == "added" {
			if !hasAdded {
				fmt.Println(strings.Repeat("═", 80))
				fmt.Println("Added (new code):")
				fmt.Println()
				hasAdded = true
			}

			addition := rel.AdditionHunks[0]
			fmt.Printf("New hunk at %s:%d-%d (%d lines):\n",
				destFile,
				addition.StartLine,
				addition.StartLine+len(addition.Lines)-1,
				len(addition.Lines))

			for _, line := range addition.Lines {
				fmt.Printf("  %s\n", colorize("+"+line.Content, colorGreen))
			}
			fmt.Println()
		}
	}

	// Print removed hunks
	hasRemoved := false
	for _, rel := range relationships {
		if rel.Type == "removed" {
			if !hasRemoved {
				fmt.Println(strings.Repeat("═", 80))
				fmt.Println("Removed (deleted code):")
				fmt.Println()
				hasRemoved = true
			}

			removal := rel.RemovalHunks[0]
			fmt.Printf("Removed hunk at %s:%d-%d (%d lines):\n",
				sourceFile,
				removal.StartLine,
				removal.StartLine+len(removal.Lines)-1,
				len(removal.Lines))

			for _, line := range removal.Lines {
				fmt.Printf("  %s\n", colorize("-"+line.Content, colorRed))
			}
			fmt.Println()
		}
	}
}
