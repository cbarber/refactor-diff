package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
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
		fmt.Fprintf(os.Stderr, "\nShows substantive differences when code is moved between files.\n")
		fmt.Fprintf(os.Stderr, "\nModes:\n")
		fmt.Fprintf(os.Stderr, "  Auto-detect:  %s <commit>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  Explicit:     %s <commit> <source-file> <dest-file>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "\nExamples:\n")
		fmt.Fprintf(os.Stderr, "  %s 701ad61\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s 6f9a875 agents/claude-code/default.nix agents/claude-code/setup-shell.sh\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "\nFlags:\n")
		flag.PrintDefaults()
	}

	flag.BoolVar(&noColor, "no-color", false, "Disable color output")
	flag.Parse()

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

	type fileWithStats struct {
		path         string
		status       string
		addedLines   int
		removedLines int
	}

	var filesWithStats []fileWithStats
	for _, f := range files {
		removedLines, _ := countLineChanges(repo, commit, f.path, "-")
		addedLines, _ := countLineChanges(repo, commit, f.path, "+")

		filesWithStats = append(filesWithStats, fileWithStats{
			path:         f.path,
			status:       f.status,
			addedLines:   addedLines,
			removedLines: removedLines,
		})
	}

	var pairs []FilePair
	usedAdded := make(map[string]bool)

	for _, source := range filesWithStats {
		if source.status != "M" || source.removedLines < 2 {
			continue
		}

		var bestMatch *fileWithStats
		bestScore := 0.0

		for i, dest := range filesWithStats {
			if dest.status != "A" || usedAdded[dest.path] || dest.addedLines < 2 {
				continue
			}

			minLines := source.removedLines
			if dest.addedLines < minLines {
				minLines = dest.addedLines
			}
			maxLines := source.removedLines
			if dest.addedLines > maxLines {
				maxLines = dest.addedLines
			}

			score := float64(minLines) / float64(maxLines)

			if score > bestScore && score > 0.3 {
				bestScore = score
				bestMatch = &filesWithStats[i]
			}
		}

		if bestMatch != nil {
			pairs = append(pairs, FilePair{
				Source: source.path,
				Dest:   bestMatch.path,
			})
			usedAdded[bestMatch.path] = true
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

	// Find differences
	result := compareMoves(removed, added)

	// Print results
	printResults(sourceFile, destFile, result)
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

	usedAdded := make(map[int]bool)

	// For each removed line, try to find a matching added line
	for _, rem := range removed {
		matched := false

		// Try to find exact match after normalization
		for i, add := range added {
			if usedAdded[i] {
				continue
			}

			if rem.Normalized == add.Normalized {
				// Pure move - lines are identical after normalization
				result.PureMove++
				usedAdded[i] = true
				matched = true
				break
			}
		}

		// If no match, this is a substantive change
		if !matched {
			// Try to find best partial match for context
			bestMatch := -1
			bestScore := 0

			for i, add := range added {
				if usedAdded[i] {
					continue
				}

				// Simple similarity: count matching words
				remWords := strings.Fields(rem.Normalized)
				addWords := strings.Fields(add.Normalized)
				score := countCommonWords(remWords, addWords)

				if score > bestScore {
					bestScore = score
					bestMatch = i
				}
			}

			diff := Difference{RemovedLine: rem}
			if bestMatch >= 0 && bestScore > 0 {
				addLine := added[bestMatch]
				diff.AddedLine = &addLine
				usedAdded[bestMatch] = true
			}

			result.Substantive = append(result.Substantive, diff)
		}
	}

	// Handle added lines that weren't matched to any removed line
	for i, add := range added {
		if !usedAdded[i] {
			result.Substantive = append(result.Substantive, Difference{
				RemovedLine: Line{Content: "", LineNumber: 0},
				AddedLine:   &add,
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
