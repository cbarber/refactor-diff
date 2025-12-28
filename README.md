# Refactor Diff

Validates code extraction refactors by comparing removed and added lines, showing only substantive changes.

## Installation

```bash
go build -o refactor-diff
```

Or with Nix:
```bash
nix build
nix run . -- <commit> [source-file dest-file]
```

## Usage

### Auto-Detect (Recommended)

```bash
refactor-diff <commit>
```

Finds modified files paired with new files in same directory, analyzes all pairs.

### Explicit Mode

```bash
refactor-diff <commit> <source-file> <dest-file>
```

Specify exact files when auto-detect fails or for files in different directories.

### Flags

- `--no-color` - Disable colors for CI/piping

## Output

```
--- test_source.txt
+++ test_dest.txt

Substantive changes (3):

+#!/usr/bin/env bash
+set -euo pipefail
+# Extracted function

Pure moves: 8 lines
Substantive changes: 3 lines
Extraction is 72% pure
```

**Colors:** Red (-), Green (+), White (headers/summary)

## How It Works

1. Extracts `-` lines from source, `+` lines from dest
2. Normalizes whitespace
3. Matches moved lines (pure moves)
4. Reports unmatched as substantive changes

Shows transformations like Nix `''${VAR}` → Bash `${VAR}` so you can verify they're expected.

## Testing

```bash
go test -v -cover
```

Try it:
```bash
./refactor-diff e7c7b8a
```

## Error Messages

The tool provides actionable suggestions for common errors:
- Commit not found → suggests `git log`, `git fetch`
- Not a git repo → suggests `git init`
- No commits yet → shows how to create first commit

## Troubleshooting

**No output or all changes substantive?**
- Tool expects code moved in a single commit
- Check with `git show <commit>`

**Best for:**
- Code extractions in single commit
- Cross-language refactors (Nix → Bash)
- Verifying "pure" moves with expected transformations
