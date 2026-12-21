#!/usr/bin/env bash
# usage: loc_dir.sh <repoRoot> <subdir> ; 生产 Go 代码行（总行 - 注释行 - 空行，不含 _test.go），口径同 scripts/loc.sh
root=$1; sub=$2
find "$root/$sub" -name '*.go' ! -name '*_test.go' -print0 2>/dev/null | xargs -0 awk '
  FNR==1 { } { total++; line=$0; sub(/^[ \t]+/, "", line); if (line=="") blank++; else if (line ~ /^\/\//) comment++ }
  END { printf "%d\n", total-comment-blank }'
