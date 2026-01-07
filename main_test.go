package main

import (
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "removes leading whitespace",
			input:    "    hello world",
			expected: "hello world",
		},
		{
			name:     "removes trailing whitespace",
			input:    "hello world    ",
			expected: "hello world",
		},
		{
			name:     "removes both leading and trailing",
			input:    "   hello world   ",
			expected: "hello world",
		},
		{
			name:     "preserves internal whitespace",
			input:    "hello    world",
			expected: "hello    world",
		},
		{
			name:     "handles tabs",
			input:    "\t\thello world\t\t",
			expected: "hello world",
		},
		{
			name:     "handles empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "handles whitespace-only string",
			input:    "    ",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := normalize(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestCountCommonWords(t *testing.T) {
	tests := []struct {
		name     string
		a        []string
		b        []string
		expected int
	}{
		{
			name:     "no common words",
			a:        []string{"foo", "bar"},
			b:        []string{"baz", "qux"},
			expected: 0,
		},
		{
			name:     "all common words",
			a:        []string{"foo", "bar"},
			b:        []string{"foo", "bar"},
			expected: 2,
		},
		{
			name:     "some common words",
			a:        []string{"foo", "bar", "baz"},
			b:        []string{"foo", "qux", "baz"},
			expected: 2,
		},
		{
			name:     "empty slices",
			a:        []string{},
			b:        []string{},
			expected: 0,
		},
		{
			name:     "one empty slice",
			a:        []string{"foo"},
			b:        []string{},
			expected: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := countCommonWords(tt.a, tt.b)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestCompareMoves(t *testing.T) {
	tests := []struct {
		name                string
		removed             []Line
		added               []Line
		expectedPureMove    int
		expectedSubstantive int
	}{
		{
			name: "perfect match - pure extraction",
			removed: []Line{
				{Content: "line 1", LineNumber: 1, Normalized: "line 1"},
				{Content: "line 2", LineNumber: 2, Normalized: "line 2"},
				{Content: "line 3", LineNumber: 3, Normalized: "line 3"},
			},
			added: []Line{
				{Content: "line 1", LineNumber: 1, Normalized: "line 1"},
				{Content: "line 2", LineNumber: 2, Normalized: "line 2"},
				{Content: "line 3", LineNumber: 3, Normalized: "line 3"},
			},
			expectedPureMove:    3,
			expectedSubstantive: 0,
		},
		{
			name: "whitespace differences - still pure after normalization",
			removed: []Line{
				{Content: "  line 1", LineNumber: 1, Normalized: "line 1"},
				{Content: "line 2  ", LineNumber: 2, Normalized: "line 2"},
			},
			added: []Line{
				{Content: "line 1", LineNumber: 1, Normalized: "line 1"},
				{Content: "  line 2", LineNumber: 2, Normalized: "line 2"},
			},
			expectedPureMove:    2,
			expectedSubstantive: 0,
		},
		{
			name: "substantive changes",
			removed: []Line{
				{Content: "old line", LineNumber: 1, Normalized: "old line"},
			},
			added: []Line{
				{Content: "new line", LineNumber: 1, Normalized: "new line"},
			},
			expectedPureMove:    0,
			expectedSubstantive: 1, // Paired as one substantive change (removed→added)
		},
		{
			name: "mixed - some pure, some changed",
			removed: []Line{
				{Content: "line 1", LineNumber: 1, Normalized: "line 1"},
				{Content: "old line", LineNumber: 2, Normalized: "old line"},
				{Content: "line 3", LineNumber: 3, Normalized: "line 3"},
			},
			added: []Line{
				{Content: "line 1", LineNumber: 1, Normalized: "line 1"},
				{Content: "new line", LineNumber: 2, Normalized: "new line"},
				{Content: "line 3", LineNumber: 3, Normalized: "line 3"},
			},
			expectedPureMove:    2,
			expectedSubstantive: 1, // old line and new line paired together
		},
		{
			name: "Nix to Bash transformation - like the spec example",
			removed: []Line{
				{Content: "if [[ -n \"''${VAR}\" ]]; then", LineNumber: 1, Normalized: "if [[ -n \"''${VAR}\" ]]; then"},
				{Content: "  echo \"test\"", LineNumber: 2, Normalized: "echo \"test\""},
			},
			added: []Line{
				{Content: "if [[ -n \"${VAR}\" ]]; then", LineNumber: 1, Normalized: "if [[ -n \"${VAR}\" ]]; then"},
				{Content: "echo \"test\"", LineNumber: 2, Normalized: "echo \"test\""},
			},
			expectedPureMove:    1, // echo line matches
			expectedSubstantive: 1, // if statement paired as one change (''${VAR} vs ${VAR})
		},
		{
			name:                "empty diffs",
			removed:             []Line{},
			added:               []Line{},
			expectedPureMove:    0,
			expectedSubstantive: 0,
		},
		{
			name:    "only additions",
			removed: []Line{},
			added: []Line{
				{Content: "new line 1", LineNumber: 1, Normalized: "new line 1"},
				{Content: "new line 2", LineNumber: 2, Normalized: "new line 2"},
			},
			expectedPureMove:    0,
			expectedSubstantive: 2,
		},
		{
			name: "only removals",
			removed: []Line{
				{Content: "old line 1", LineNumber: 1, Normalized: "old line 1"},
				{Content: "old line 2", LineNumber: 2, Normalized: "old line 2"},
			},
			added:               []Line{},
			expectedPureMove:    0,
			expectedSubstantive: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := compareMoves(tt.removed, tt.added)
			assert.Equal(t, tt.expectedPureMove, result.PureMove, "Pure move count mismatch")
			assert.Equal(t, tt.expectedSubstantive, len(result.Substantive), "Substantive changes count mismatch")
		})
	}
}

func TestCompareMoves_NixToBashExample(t *testing.T) {
	removed := []Line{
		{Content: "    shellHook = ''", LineNumber: 1},
		{Content: "      if [[ ! -d \".beads\" && \"''${BD_SKIP_SETUP:-}\" != \"true\" ]]; then", LineNumber: 2},
		{Content: "        branch_arg=\"--branch ''${BD_BRANCH}\"", LineNumber: 3},
		{Content: "        ${./setup-mcp.sh}", LineNumber: 4},
		{Content: "      fi", LineNumber: 5},
	}

	added := []Line{
		{Content: "#!/usr/bin/env bash", LineNumber: 1},
		{Content: "set -euo pipefail", LineNumber: 2},
		{Content: "", LineNumber: 3},
		{Content: "if [[ ! -d \".beads\" && \"${BD_SKIP_SETUP:-}\" != \"true\" ]]; then", LineNumber: 4},
		{Content: "  branch_arg=\"--branch ${BD_BRANCH}\"", LineNumber: 5},
		{Content: "  ${SETUP_MCP_SCRIPT}", LineNumber: 6},
		{Content: "fi", LineNumber: 7},
	}

	for i := range removed {
		removed[i].Normalized = normalize(removed[i].Content)
	}
	for i := range added {
		added[i].Normalized = normalize(added[i].Content)
	}

	result := compareMoves(removed, added)

	assert.Greater(t, result.PureMove, 0, "Should have at least one pure move")

	// Should find substantive changes for:
	// - shellHook = '' removed
	// - #!/usr/bin/env bash added
	// - set -euo pipefail added
	// - ''${VAR} → ${VAR} transformations
	// - ${./setup-mcp.sh} → ${SETUP_MCP_SCRIPT} change
	assert.Greater(t, len(result.Substantive), 0, "Should have substantive changes")

	// Verify that transformations are detected
	hasNixToBashTransform := false
	for _, diff := range result.Substantive {
		if diff.RemovedLine.Content != "" && diff.AddedLine != nil {
			// Check if this is a Nix → Bash variable transformation
			if containsString(diff.RemovedLine.Content, "''${") &&
				containsString(diff.AddedLine.Content, "${") &&
				!containsString(diff.AddedLine.Content, "''${") {
				hasNixToBashTransform = true
				break
			}
		}
	}

	assert.True(t, hasNixToBashTransform, "Should detect Nix to Bash variable transformations")
}

func TestPrintResults(t *testing.T) {
	// This is more of an integration test to ensure printResults doesn't panic
	result := DiffResult{
		Removed: []Line{
			{Content: "old line", LineNumber: 1, Normalized: "old line"},
		},
		Added: []Line{
			{Content: "new line", LineNumber: 1, Normalized: "new line"},
		},
		PureMove: 5,
		Substantive: []Difference{
			{
				RemovedLine: Line{Content: "old line", LineNumber: 1},
				AddedLine:   &Line{Content: "new line", LineNumber: 1},
			},
		},
	}

	assert.NotPanics(t, func() {
		printResults("source.txt", "dest.txt", result)
	})
}

func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && indexString(s, substr) >= 0)
}

func indexString(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

func TestDetectFilePairs(t *testing.T) {
	repo, err := git.PlainOpen(".")
	if err != nil {
		t.Skipf("Skipping test: %v", err)
		return
	}

	pairs, err := detectFilePairs(repo, "e7c7b8a")
	if err != nil {
		t.Skipf("Skipping test: %v", err)
		return
	}

	assert.NotEmpty(t, pairs, "Should detect at least one file pair")

	// Check if our test files are in the detected pairs
	found := false
	for _, pair := range pairs {
		if pair.Source == "test_source.txt" && pair.Dest == "test_dest.txt" {
			found = true
			break
		}
	}

	assert.True(t, found, "Should detect test_source.txt → test_dest.txt pair")
}

func createTestRepo(t *testing.T) *git.Repository {
	t.Helper()

	storer := memory.NewStorage()
	fs := memfs.New()

	repo, err := git.Init(storer, fs)
	require.NoError(t, err)

	return repo
}

func commitFile(t *testing.T, repo *git.Repository, path, content string) plumbing.Hash {
	t.Helper()

	w, err := repo.Worktree()
	require.NoError(t, err)

	file, err := w.Filesystem.Create(path)
	require.NoError(t, err)

	_, err = file.Write([]byte(content))
	require.NoError(t, err)
	require.NoError(t, file.Close())

	_, err = w.Add(path)
	require.NoError(t, err)

	hash, err := w.Commit("test commit", &git.CommitOptions{
		Author: &object.Signature{
			Name:  "Test",
			Email: "test@example.com",
			When:  time.Now(),
		},
	})
	require.NoError(t, err)

	return hash
}

func TestDetectFilePairs_InMemory(t *testing.T) {
	tests := []struct {
		name          string
		setup         func(*testing.T, *git.Repository) string
		expectedPairs []FilePair
	}{
		{
			name: "basic extraction - modified and added in same dir",
			setup: func(t *testing.T, repo *git.Repository) string {
				commitFile(t, repo, "src/main.go", "package main\n\nfunc old() {}\n")

				w, err := repo.Worktree()
				require.NoError(t, err)

				file, err := w.Filesystem.Create("src/main.go")
				require.NoError(t, err)
				_, err = file.Write([]byte("package main\n"))
				require.NoError(t, err)
				require.NoError(t, file.Close())

				newFile, err := w.Filesystem.Create("src/utils.go")
				require.NoError(t, err)
				_, err = newFile.Write([]byte("package main\n\nfunc old() {}\n"))
				require.NoError(t, err)
				require.NoError(t, newFile.Close())

				_, err = w.Add("src/main.go")
				require.NoError(t, err)
				_, err = w.Add("src/utils.go")
				require.NoError(t, err)

				hash, err := w.Commit("extract function", &git.CommitOptions{
					Author: &object.Signature{
						Name:  "Test",
						Email: "test@example.com",
						When:  time.Now(),
					},
				})
				require.NoError(t, err)

				return hash.String()
			},
			expectedPairs: []FilePair{
				{Source: "src/main.go", Dest: "src/utils.go"},
			},
		},
		{
			name: "no pairs - only modifications",
			setup: func(t *testing.T, repo *git.Repository) string {
				commitFile(t, repo, "src/main.go", "v1")

				w, err := repo.Worktree()
				require.NoError(t, err)

				file, err := w.Filesystem.Create("src/main.go")
				require.NoError(t, err)
				_, err = file.Write([]byte("v2"))
				require.NoError(t, err)
				require.NoError(t, file.Close())

				_, err = w.Add("src/main.go")
				require.NoError(t, err)

				hash, err := w.Commit("modify", &git.CommitOptions{
					Author: &object.Signature{
						Name:  "Test",
						Email: "test@example.com",
						When:  time.Now(),
					},
				})
				require.NoError(t, err)

				return hash.String()
			},
			expectedPairs: []FilePair{},
		},
		{
			name: "different directories - cross-directory pairing",
			setup: func(t *testing.T, repo *git.Repository) string {
				commitFile(t, repo, "src/main.go", "package main\n\nfunc old() {}\n")

				w, err := repo.Worktree()
				require.NoError(t, err)

				file, err := w.Filesystem.Create("src/main.go")
				require.NoError(t, err)
				_, err = file.Write([]byte("package main\n"))
				require.NoError(t, err)
				require.NoError(t, file.Close())

				newFile, err := w.Filesystem.Create("lib/utils.go")
				require.NoError(t, err)
				_, err = newFile.Write([]byte("package lib\n\nfunc old() {}\n"))
				require.NoError(t, err)
				require.NoError(t, newFile.Close())

				_, err = w.Add("src/main.go")
				require.NoError(t, err)
				_, err = w.Add("lib/utils.go")
				require.NoError(t, err)

				hash, err := w.Commit("extract to different dir", &git.CommitOptions{
					Author: &object.Signature{
						Name:  "Test",
						Email: "test@example.com",
						When:  time.Now(),
					},
				})
				require.NoError(t, err)

				return hash.String()
			},
			expectedPairs: []FilePair{
				{Source: "src/main.go", Dest: "lib/utils.go"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := createTestRepo(t)
			commitHash := tt.setup(t, repo)

			pairs, err := detectFilePairs(repo, commitHash)
			require.NoError(t, err)

			assert.Equal(t, len(tt.expectedPairs), len(pairs), "Should detect correct number of pairs")

			for i, expectedPair := range tt.expectedPairs {
				if i < len(pairs) {
					assert.Equal(t, expectedPair.Source, pairs[i].Source)
					assert.Equal(t, expectedPair.Dest, pairs[i].Dest)
				}
			}
		})
	}
}

func TestCompareMoves_GreedyMisalignment(t *testing.T) {
	// This demonstrates where greedy word-matching fails
	// Lines with overlapping words get incorrectly paired
	removed := []Line{
		{Content: "jobInsertResult, err := h.RiverClient.Insert(ctx, RefreshBalancesArgs{", LineNumber: 1, Normalized: "jobInsertResult, err := h.RiverClient.Insert(ctx, RefreshBalancesArgs{"},
		{Content: "if job.Kind != (RefreshBalancesArgs{}).Kind() {", LineNumber: 2, Normalized: "if job.Kind != (RefreshBalancesArgs{}).Kind() {"},
		{Content: "var args RefreshBalancesArgs", LineNumber: 3, Normalized: "var args RefreshBalancesArgs"},
		{Content: "type RefreshBalancesArgs struct {", LineNumber: 4, Normalized: "type RefreshBalancesArgs struct {"},
		{Content: "	UserID string `json:\"userId\"`", LineNumber: 5, Normalized: "UserID string `json:\"userId\"`"},
	}

	added := []Line{
		{Content: "if err := river.RecordOutput(ctx, outputMap); err != nil {", LineNumber: 1, Normalized: "if err := river.RecordOutput(ctx, outputMap); err != nil {"},
		{Content: "	if err != nil {", LineNumber: 2, Normalized: "if err != nil {"},
		{Content: "type RefreshBalancesArgs struct {", LineNumber: 3, Normalized: "type RefreshBalancesArgs struct {"},
		{Content: "	ID string `json:\"id\"`", LineNumber: 4, Normalized: "ID string `json:\"id\"`"},
		{Content: "	UserID string `json:\"userId\"`", LineNumber: 5, Normalized: "UserID string `json:\"userId\"`"},
	}

	result := compareMoves(removed, added)

	t.Logf("Current greedy result: PureMove: %d, Substantive: %d", result.PureMove, len(result.Substantive))
	for i, sub := range result.Substantive {
		removedLine := sub.RemovedLine.Content
		addedLine := ""
		if sub.AddedLine != nil {
			addedLine = sub.AddedLine.Content
		}
		t.Logf("  Substantive[%d]:\n    -%s\n    +%s", i, removedLine, addedLine)
	}

	// With greedy word matching, the first removed line might incorrectly
	// pair with an added line that shares words like "err", "ctx", etc.
	// Expected correct alignment:
	// - Line 4 (removed) should match Line 3 (added): type RefreshBalancesArgs struct { → PURE
	// - Line 5 (removed) should match Line 5 (added): UserID field → PURE
	// The other removed lines have no good matches

	// Check that type declaration line is recognized as pure move
	assert.Equal(t, 2, result.PureMove, "Should have 2 pure moves (type declaration and UserID field)")

	// With SequenceMatcher, we should get better alignment:
	// 3 deleted lines (no match in added): jobInsertResult, if job.Kind, var args
	// 1 insertion (ID field)
	// Total: 4 substantive changes
	assert.Equal(t, 4, len(result.Substantive), "Should have 4 substantive changes with proper alignment")

	t.Logf("SequenceMatcher provides better alignment than greedy word matching")
}

func TestDetectFilePairs_DeduplicateLines(t *testing.T) {
	repo := createTestRepo(t)

	commitFile(t, repo, "src/handler.go", `package main

func process() {
	if err != nil {
		return err
	}
	if err != nil {
		return err
	}
	if err != nil {
		return err
	}
	doSpecificWork()
	if err != nil {
		return err
	}
}
`)

	w, err := repo.Worktree()
	require.NoError(t, err)

	file, err := w.Filesystem.Create("src/handler.go")
	require.NoError(t, err)
	_, err = file.Write([]byte(`package main

func process() {
	if err != nil {
		return err
	}
}
`))
	require.NoError(t, err)
	require.NoError(t, file.Close())

	workerA, err := w.Filesystem.Create("src/worker_a.go")
	require.NoError(t, err)
	_, err = workerA.Write([]byte(`package main

func workA() {
	doSpecificWork()
	if err != nil {
		return err
	}
}
`))
	require.NoError(t, err)
	require.NoError(t, workerA.Close())

	workerB, err := w.Filesystem.Create("src/worker_b.go")
	require.NoError(t, err)
	_, err = workerB.Write([]byte(`package main

func workB() {
	if err != nil {
		return err
	}
	if err != nil {
		return err
	}
	if err != nil {
		return err
	}
}
`))
	require.NoError(t, err)
	require.NoError(t, workerB.Close())

	_, err = w.Add("src/handler.go")
	require.NoError(t, err)
	_, err = w.Add("src/worker_a.go")
	require.NoError(t, err)
	_, err = w.Add("src/worker_b.go")
	require.NoError(t, err)

	hash, err := w.Commit("refactor: extract workers", &git.CommitOptions{
		Author: &object.Signature{
			Name:  "Test",
			Email: "test@example.com",
			When:  time.Now(),
		},
	})
	require.NoError(t, err)

	pairs, err := detectFilePairs(repo, hash.String())
	require.NoError(t, err)

	require.Equal(t, 1, len(pairs), "Should detect exactly one pair")
	assert.Equal(t, "src/handler.go", pairs[0].Source, "Should match handler")
	assert.Equal(t, "src/worker_a.go", pairs[0].Dest, "Should match worker_a with unique line, not worker_b with many duplicates")
}

func TestFriendlyGitError(t *testing.T) {
	tests := []struct {
		name       string
		gitOutput  string
		commit     string
		wantSubstr string
	}{
		{
			name:       "unknown revision",
			gitOutput:  "fatal: ambiguous argument 'abc123': unknown revision or path not in the working tree.",
			commit:     "abc123",
			wantSubstr: "Commit 'abc123' not found",
		},
		{
			name:       "not a git repository",
			gitOutput:  "fatal: not a git repository (or any of the parent directories): .git",
			commit:     "HEAD",
			wantSubstr: "Not a git repository",
		},
		{
			name:       "no commits yet",
			gitOutput:  "fatal: your current branch 'main' does not have any commits yet",
			commit:     "HEAD",
			wantSubstr: "Repository has no commits yet",
		},
		{
			name:       "generic git error",
			gitOutput:  "fatal: some other error",
			commit:     "HEAD",
			wantSubstr: "Git error:",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := friendlyGitError(tt.gitOutput, tt.commit)
			assert.Contains(t, result, tt.wantSubstr)
		})
	}
}

func TestColorize(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		color    string
		noColor  bool
		expected string
	}{
		{
			name:     "with color enabled",
			text:     "hello",
			color:    colorRed,
			noColor:  false,
			expected: "\033[31mhello\033[0m",
		},
		{
			name:     "with color disabled",
			text:     "hello",
			color:    colorRed,
			noColor:  true,
			expected: "hello",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Save and restore the global noColor flag
			oldNoColor := noColor
			defer func() { noColor = oldNoColor }()

			noColor = tt.noColor
			result := colorize(tt.text, tt.color)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestGetDir(t *testing.T) {
	tests := []struct {
		path     string
		expected string
	}{
		{"path/to/file.txt", "path/to"},
		{"file.txt", "."},
		{"a/b/c/d.txt", "a/b/c"},
		{"", "."},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			result := getDir(tt.path)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// Test with data from the spec's example commit 6f9a875
func TestSpec_NixToBashExtraction(t *testing.T) {
	// This test uses actual lines from the spec's example commit
	// Lines removed from agents/claude-code/default.nix
	removed := []Line{
		{Content: "    shellHook = ''", LineNumber: 1},
		{Content: "      export CLAUDE_TEMPLATE=\"${./claude.template.md}\"", LineNumber: 2},
		{Content: "      export SETTINGS_TEMPLATE=\"${./settings.template.json}\"", LineNumber: 3},
		{Content: "", LineNumber: 4},
		{Content: "      # Source .env files if they exist (for API key auth)", LineNumber: 5},
		{Content: "      [ -f .env ] && source .env", LineNumber: 6},
		{Content: "      if [[ ! -d \".beads\" && \"''${BD_SKIP_SETUP:-}\" != \"true\" ]]; then", LineNumber: 7},
		{Content: "        echo \"Initializing beads for task tracking...\"", LineNumber: 8},
		{Content: "        if [[ -n \"''${BD_BRANCH:-}\" ]]; then", LineNumber: 9},
		{Content: "          branch_arg=\"--branch ''${BD_BRANCH}\"", LineNumber: 10},
		{Content: "          echo \"  Using branch: ''${BD_BRANCH}\"", LineNumber: 11},
		{Content: "        fi", LineNumber: 12},
		{Content: "      fi", LineNumber: 13},
		{Content: "      ${./setup-mcp.sh}", LineNumber: 14},
		{Content: "    '';", LineNumber: 15},
	}

	// Lines added to agents/claude-code/setup-shell.sh
	added := []Line{
		{Content: "#!/usr/bin/env bash", LineNumber: 1},
		{Content: "set -euo pipefail", LineNumber: 2},
		{Content: "", LineNumber: 3},
		{Content: "export CLAUDE_TEMPLATE=\"${CLAUDE_TEMPLATE}\"", LineNumber: 4},
		{Content: "export SETTINGS_TEMPLATE=\"${SETTINGS_TEMPLATE}\"", LineNumber: 5},
		{Content: "", LineNumber: 6},
		{Content: "# Source .env files if they exist (for API key auth)", LineNumber: 7},
		{Content: "[ -f .env ] && source .env", LineNumber: 8},
		{Content: "if [[ ! -d \".beads\" && \"${BD_SKIP_SETUP:-}\" != \"true\" ]]; then", LineNumber: 9},
		{Content: "  echo \"Initializing beads for task tracking...\"", LineNumber: 10},
		{Content: "  if [[ -n \"${BD_BRANCH:-}\" ]]; then", LineNumber: 11},
		{Content: "    branch_arg=\"--branch ${BD_BRANCH}\"", LineNumber: 12},
		{Content: "    echo \"  Using branch: ${BD_BRANCH}\"", LineNumber: 13},
		{Content: "  fi", LineNumber: 14},
		{Content: "fi", LineNumber: 15},
		{Content: "${SETUP_MCP_SCRIPT}", LineNumber: 16},
	}

	for i := range removed {
		removed[i].Normalized = normalize(removed[i].Content)
	}
	for i := range added {
		added[i].Normalized = normalize(added[i].Content)
	}

	result := compareMoves(removed, added)

	// Should find significant pure moves (the logic that stayed the same)
	assert.Greater(t, result.PureMove, 5, "Should have several pure moves")

	// Should find substantive changes (Nix→Bash transformations)
	assert.Greater(t, len(result.Substantive), 0, "Should have substantive changes")

	// Calculate purity
	// Note: This extraction has many Nix→Bash transformations, so purity is lower
	total := result.PureMove + len(result.Substantive)
	if total > 0 {
		purity := (result.PureMove * 100) / total
		t.Logf("Spec example results: %d pure moves, %d substantive changes, %d%% pure",
			result.PureMove, len(result.Substantive), purity)
		// This specific extraction has lots of Nix→Bash syntax changes
		assert.Greater(t, purity, 20, "Should detect some pure moves")
	}

	// Verify we detect Nix→Bash variable transformations
	foundNixTransform := false
	for _, diff := range result.Substantive {
		if diff.RemovedLine.Content != "" && diff.AddedLine != nil {
			// Check for ''${VAR} → ${VAR} transformation
			if strings.Contains(diff.RemovedLine.Content, "''${") &&
				strings.Contains(diff.AddedLine.Content, "${") &&
				!strings.Contains(diff.AddedLine.Content, "''${") {
				foundNixTransform = true
				t.Logf("Found Nix→Bash transform:\n  - %s\n  + %s",
					diff.RemovedLine.Content, diff.AddedLine.Content)
			}
		}
	}

	assert.True(t, foundNixTransform, "Should detect Nix ''${} → Bash ${} transformations")
}

func TestFuzzyMatchScore(t *testing.T) {
	tests := []struct {
		name      string
		s1        string
		s2        string
		expected  float64
		threshold float64 // minimum expected
	}{
		{
			name:      "identical strings",
			s1:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			s2:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			expected:  1.0,
			threshold: 1.0,
		},
		{
			name:      "whitespace differences only",
			s1:        "client  :=  riverpro.ClientFromContext[pgx.Tx](ctx)",
			s2:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			expected:  1.0,
			threshold: 1.0,
		},
		{
			name:      "sql.Tx bug - high similarity with small difference",
			s1:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			s2:        "client := riverpro.ClientFromContext[*sql.Tx](ctx)",
			expected:  0.9,
			threshold: 0.85,
		},
		{
			name:      "type rename - high similarity",
			s1:        "export type HandlerCardAcceptor = {",
			s2:        "export type LedgerCardAcceptor = {",
			expected:  0.9,
			threshold: 0.85,
		},
		{
			name:      "completely different",
			s1:        "client := riverpro.ClientFromContext[pgx.Tx](ctx)",
			s2:        "if err != nil { return err }",
			expected:  0.2,
			threshold: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			score := fuzzyMatchScore(tt.s1, tt.s2)
			t.Logf("Score: %.2f", score)
			assert.GreaterOrEqual(t, score, tt.threshold, "Score should be at least threshold")
			if tt.expected == 1.0 {
				assert.Equal(t, 1.0, score, "Should be perfect match")
			}
		})
	}
}

func TestFuzzyMatchLines_SqlTxBug(t *testing.T) {
	// Real example from DreamFi commit - the sql.Tx bug
	// Code moved from creditScoreHandler.go to creditScoreWorkers.go
	// with pgx.Tx incorrectly changed to *sql.Tx

	removed := []Line{
		{Content: "func (w *CreditScoreEnqueueBatchWorker) Work(ctx context.Context, job *river.Job[CreditScoreEnqueueBatchJobArgs]) error {", Normalized: "func (w *CreditScoreEnqueueBatchWorker) Work(ctx context.Context, job *river.Job[CreditScoreEnqueueBatchJobArgs]) error {"},
		{Content: "\tclient := riverpro.ClientFromContext[pgx.Tx](ctx)", Normalized: "client := riverpro.ClientFromContext[pgx.Tx](ctx)"},
		{Content: "\treturn errtrace.Wrap(QueryOldRecordsAndEnqueue(client, ctx))", Normalized: "return errtrace.Wrap(QueryOldRecordsAndEnqueue(client, ctx))"},
		{Content: "}", Normalized: "}"},
		{Content: "", Normalized: ""},
		{Content: "func QueryOldRecordsAndEnqueue(riverClient *riverpro.Client[pgx.Tx], ctx context.Context) error {", Normalized: "func QueryOldRecordsAndEnqueue(riverClient *riverpro.Client[pgx.Tx], ctx context.Context) error {"},
		{Content: "\tlogger := logging.Logger", Normalized: "logger := logging.Logger"},
	}

	added := []Line{
		{Content: "func (w *CreditScoreEnqueueBatchWorker) Work(ctx context.Context, job *river.Job[CreditScoreEnqueueBatchJobArgs]) error {", Normalized: "func (w *CreditScoreEnqueueBatchWorker) Work(ctx context.Context, job *river.Job[CreditScoreEnqueueBatchJobArgs]) error {"},
		{Content: "\tclient := riverpro.ClientFromContext[*sql.Tx](ctx)", Normalized: "client := riverpro.ClientFromContext[*sql.Tx](ctx)"},
		{Content: "\treturn errtrace.Wrap(QueryOldRecordsAndEnqueue(client, ctx))", Normalized: "return errtrace.Wrap(QueryOldRecordsAndEnqueue(client, ctx))"},
		{Content: "}", Normalized: "}"},
		{Content: "", Normalized: ""},
		{Content: "func QueryOldRecordsAndEnqueue(riverClient *riverpro.Client[*sql.Tx], ctx context.Context) error {", Normalized: "func QueryOldRecordsAndEnqueue(riverClient *riverpro.Client[*sql.Tx], ctx context.Context) error {"},
		{Content: "\tlogger := logging.Logger", Normalized: "logger := logging.Logger"},
	}

	// With 90% threshold, even the buggy lines match (93% similarity)
	// because pgx.Tx → *sql.Tx is a small textual change
	threshold := 0.90
	matches, total := fuzzyMatchLines(removed, added, threshold)

	t.Logf("Matched %d out of %d lines with threshold %.0f%%", matches, total, threshold*100)

	// All 7 lines match at 90% threshold (bug lines are 93% similar)
	assert.Equal(t, 7, total, "Should have 7 total lines")
	assert.Equal(t, 7, matches, "All lines match above 90% threshold")

	// Calculate overall hunk match score
	score := float64(matches) / float64(total)
	t.Logf("Overall hunk match score: %.2f", score)
	assert.Equal(t, 1.0, score, "Perfect match at line level")

	// However, individual line scores show the differences:
	// Test the two buggy lines specifically
	score1 := fuzzyMatchScore(removed[1].Normalized, added[1].Normalized)
	score2 := fuzzyMatchScore(removed[5].Normalized, added[5].Normalized)

	t.Logf("Buggy line 1 score: %.4f", score1)
	t.Logf("Buggy line 2 score: %.4f", score2)

	// These should be less than 1.0 (not perfect)
	assert.Less(t, score1, 1.0, "Buggy line should not be perfect match")
	assert.Less(t, score2, 1.0, "Buggy line should not be perfect match")

	// But above 90%
	assert.Greater(t, score1, 0.90, "Still high similarity")
	assert.Greater(t, score2, 0.90, "Still high similarity")
}

// Integration test using actual git repository
func TestIntegration_RealGitCommit(t *testing.T) {
	repo, err := git.PlainOpen(".")
	if err != nil {
		t.Skipf("Skipping test: %v", err)
		return
	}

	removed, err := getRemovedLines(repo, "e7c7b8a", "test_source.txt")
	if err != nil {
		t.Skipf("Skipping integration test: %v", err)
		return
	}

	added, err := getAddedLines(repo, "e7c7b8a", "test_dest.txt")
	if err != nil {
		t.Skipf("Skipping integration test: %v", err)
		return
	}

	if len(removed) == 0 && len(added) == 0 {
		t.Skip("No changes found in test commit - test environment may have changed")
		return
	}

	for i := range removed {
		removed[i].Normalized = normalize(removed[i].Content)
	}
	for i := range added {
		added[i].Normalized = normalize(added[i].Content)
	}

	result := compareMoves(removed, added)

	assert.Greater(t, result.PureMove, 0, "Should have some pure moves")
	assert.Greater(t, len(result.Substantive), 0, "Should have some substantive changes")

	// The test extraction should be mostly pure (function body is identical)
	total := result.PureMove + len(result.Substantive)
	if total > 0 {
		purity := (result.PureMove * 100) / total
		assert.Greater(t, purity, 50, "Extraction should be more than 50%% pure")
		t.Logf("Integration test results: %d pure moves, %d substantive changes, %d%% pure",
			result.PureMove, len(result.Substantive), purity)
	}
}

func TestBuildOverlapMatrix(t *testing.T) {
	removal1 := &Hunk{
		Lines: []Line{
			{Content: "func old() {", Normalized: "func old() {"},
			{Content: "  return 42", Normalized: "return 42"},
			{Content: "}", Normalized: "}"},
		},
		IsRemoval: true,
	}

	removal2 := &Hunk{
		Lines: []Line{
			{Content: "func another() {", Normalized: "func another() {"},
			{Content: "  return 100", Normalized: "return 100"},
			{Content: "}", Normalized: "}"},
		},
		IsRemoval: true,
	}

	addition1 := &Hunk{
		Lines: []Line{
			{Content: "func old() {", Normalized: "func old() {"},
			{Content: "  return 42", Normalized: "return 42"},
			{Content: "}", Normalized: "}"},
		},
		IsAddition: true,
	}

	addition2 := &Hunk{
		Lines: []Line{
			{Content: "func different() {", Normalized: "func different() {"},
			{Content: "  return 99", Normalized: "return 99"},
			{Content: "}", Normalized: "}"},
		},
		IsAddition: true,
	}

	removals := []*Hunk{removal1, removal2}
	additions := []*Hunk{addition1, addition2}

	matrix := buildOverlapMatrix(removals, additions, 0.90)

	assert.Len(t, matrix, 2, "Should have entry for each removal")
	assert.Len(t, matrix[removal1], 2, "Each removal should have scores for all additions")

	// Check match scores
	match1_1 := matrix[removal1][addition1]
	assert.Equal(t, 1.0, match1_1.MatchScore, "Perfect match should score 1.0")

	match1_2 := matrix[removal1][addition2]
	assert.Less(t, match1_2.MatchScore, 0.5, "Different functions should score low")

	match2_1 := matrix[removal2][addition1]
	assert.Less(t, match2_1.MatchScore, 0.5, "Different functions should score low")
}

func TestDetectRelationships_OneToOneMove(t *testing.T) {
	removal := &Hunk{
		Lines: []Line{
			{Content: "line 1", Normalized: "line 1"},
			{Content: "line 2", Normalized: "line 2"},
		},
		IsRemoval: true,
	}

	addition := &Hunk{
		Lines: []Line{
			{Content: "line 1", Normalized: "line 1"},
			{Content: "line 2", Normalized: "line 2"},
		},
		IsAddition: true,
	}

	matrix := buildOverlapMatrix([]*Hunk{removal}, []*Hunk{addition}, 0.90)
	relationships := detectRelationships(matrix, 0.30)

	require.Len(t, relationships, 1, "Should detect one relationship")
	assert.Equal(t, "move", relationships[0].Type)
	assert.Len(t, relationships[0].RemovalHunks, 1)
	assert.Len(t, relationships[0].AdditionHunks, 1)
	assert.Equal(t, removal, relationships[0].RemovalHunks[0])
	assert.Equal(t, addition, relationships[0].AdditionHunks[0])
}

func TestDetectRelationships_Split(t *testing.T) {
	// One removal splits into two additions
	removal := &Hunk{
		Lines: []Line{
			{Content: "func big() {", Normalized: "func big() {"},
			{Content: "  part1()", Normalized: "part1()"},
			{Content: "  part2()", Normalized: "part2()"},
			{Content: "}", Normalized: "}"},
		},
		IsRemoval: true,
	}

	addition1 := &Hunk{
		Lines: []Line{
			{Content: "func big() {", Normalized: "func big() {"},
			{Content: "  part1()", Normalized: "part1()"},
		},
		IsAddition: true,
	}

	addition2 := &Hunk{
		Lines: []Line{
			{Content: "  part2()", Normalized: "part2()"},
			{Content: "}", Normalized: "}"},
		},
		IsAddition: true,
	}

	matrix := buildOverlapMatrix([]*Hunk{removal}, []*Hunk{addition1, addition2}, 0.90)
	relationships := detectRelationships(matrix, 0.30)

	require.Len(t, relationships, 1, "Should detect one relationship")
	assert.Equal(t, "split", relationships[0].Type)
	assert.Len(t, relationships[0].RemovalHunks, 1)
	assert.Len(t, relationships[0].AdditionHunks, 2)
	assert.Equal(t, removal, relationships[0].RemovalHunks[0])
}

func TestDetectRelationships_Merge(t *testing.T) {
	// Two removals merge into one addition
	removal1 := &Hunk{
		Lines: []Line{
			{Content: "func partA() {", Normalized: "func partA() {"},
			{Content: "  return 1", Normalized: "return 1"},
			{Content: "}", Normalized: "}"},
		},
		IsRemoval: true,
	}

	removal2 := &Hunk{
		Lines: []Line{
			{Content: "func partB() {", Normalized: "func partB() {"},
			{Content: "  return 2", Normalized: "return 2"},
			{Content: "}", Normalized: "}"},
		},
		IsRemoval: true,
	}

	addition := &Hunk{
		Lines: []Line{
			{Content: "func partA() {", Normalized: "func partA() {"},
			{Content: "  return 1", Normalized: "return 1"},
			{Content: "}", Normalized: "}"},
			{Content: "func partB() {", Normalized: "func partB() {"},
			{Content: "  return 2", Normalized: "return 2"},
			{Content: "}", Normalized: "}"},
		},
		IsAddition: true,
	}

	matrix := buildOverlapMatrix([]*Hunk{removal1, removal2}, []*Hunk{addition}, 0.90)
	relationships := detectRelationships(matrix, 0.30)

	require.Len(t, relationships, 1, "Should detect one relationship")
	assert.Equal(t, "merge", relationships[0].Type)
	assert.Len(t, relationships[0].RemovalHunks, 2)
	assert.Len(t, relationships[0].AdditionHunks, 1)
	assert.Equal(t, addition, relationships[0].AdditionHunks[0])
}

func TestDetectRelationships_Unmatched(t *testing.T) {
	removal := &Hunk{
		Lines: []Line{
			{Content: "old code", Normalized: "old code"},
		},
		IsRemoval: true,
	}

	addition := &Hunk{
		Lines: []Line{
			{Content: "completely new", Normalized: "completely new"},
		},
		IsAddition: true,
	}

	matrix := buildOverlapMatrix([]*Hunk{removal}, []*Hunk{addition}, 0.90)
	relationships := detectRelationships(matrix, 0.30)

	// Should detect both as unmatched (below threshold)
	require.Len(t, relationships, 2, "Should detect two relationships")

	var removedRel, addedRel *HunkRelationship
	for i := range relationships {
		if relationships[i].Type == "removed" {
			removedRel = &relationships[i]
		} else if relationships[i].Type == "added" {
			addedRel = &relationships[i]
		}
	}

	require.NotNil(t, removedRel, "Should have removed relationship")
	require.NotNil(t, addedRel, "Should have added relationship")

	assert.Len(t, removedRel.RemovalHunks, 1)
	assert.Len(t, removedRel.AdditionHunks, 0)

	assert.Len(t, addedRel.RemovalHunks, 0)
	assert.Len(t, addedRel.AdditionHunks, 1)
}

func TestDetectRelationships_ComplexScenario(t *testing.T) {
	// Mix of move, split, merge, and unmatched
	removal1 := &Hunk{Lines: []Line{{Content: "move me", Normalized: "move me"}}, IsRemoval: true}
	removal2 := &Hunk{
		Lines: []Line{
			{Content: "split A", Normalized: "split A"},
			{Content: "split B", Normalized: "split B"},
		},
		IsRemoval: true,
	}
	removal3 := &Hunk{Lines: []Line{{Content: "merge me 1", Normalized: "merge me 1"}}, IsRemoval: true}
	removal4 := &Hunk{Lines: []Line{{Content: "merge me 2", Normalized: "merge me 2"}}, IsRemoval: true}
	removal5 := &Hunk{Lines: []Line{{Content: "deleted", Normalized: "deleted"}}, IsRemoval: true}

	addition1 := &Hunk{Lines: []Line{{Content: "move me", Normalized: "move me"}}, IsAddition: true}
	addition2 := &Hunk{Lines: []Line{{Content: "split A", Normalized: "split A"}}, IsAddition: true}
	addition3 := &Hunk{Lines: []Line{{Content: "split B", Normalized: "split B"}}, IsAddition: true}
	addition4 := &Hunk{
		Lines: []Line{
			{Content: "merge me 1", Normalized: "merge me 1"},
			{Content: "merge me 2", Normalized: "merge me 2"},
		},
		IsAddition: true,
	}
	addition5 := &Hunk{Lines: []Line{{Content: "brand new", Normalized: "brand new"}}, IsAddition: true}

	removals := []*Hunk{removal1, removal2, removal3, removal4, removal5}
	additions := []*Hunk{addition1, addition2, addition3, addition4, addition5}

	matrix := buildOverlapMatrix(removals, additions, 0.90)
	relationships := detectRelationships(matrix, 0.30)

	// Count relationship types
	typeCounts := make(map[string]int)
	for _, rel := range relationships {
		typeCounts[rel.Type]++
	}

	t.Logf("Detected relationships: %+v", typeCounts)

	assert.Greater(t, typeCounts["move"], 0, "Should detect move")
	assert.Greater(t, typeCounts["split"], 0, "Should detect split")
	assert.Greater(t, typeCounts["merge"], 0, "Should detect merge")
	assert.Greater(t, typeCounts["removed"], 0, "Should detect deleted")
	assert.Greater(t, typeCounts["added"], 0, "Should detect added")
}
