#!/usr/bin/env bash
# 输出 CHANGELOG.md 中指定版本一节的正文，作为 GitHub Release 说明。
# 用法：bash scripts/changelog-section.sh <版本号> [CHANGELOG 路径]
# 去掉 "## [<版本号>]" 标题本身，"### " 小节提升为 "## "，首尾空行去掉；
# 找不到该版本或正文为空时以非零状态退出。
set -euo pipefail

version="${1:?usage: changelog-section.sh <version> [changelog]}"
changelog="${2:-CHANGELOG.md}"

section="$(awk -v header="## [$version]" '
  { sub(/\r$/, "") }
  index($0, header) == 1 && (length($0) == length(header) || substr($0, length(header) + 1, 1) == " ") {
    found = 1
    next
  }
  found && /^## / { exit }
  found {
    sub(/^### /, "## ")
    print
  }
' "$changelog" | sed -e '/./,$!d')"
# 命令替换会去掉末尾空行，sed 去掉开头空行。

if [ -z "$section" ]; then
  echo "CHANGELOG section for $version is missing or empty in $changelog" >&2
  exit 1
fi
printf '%s\n' "$section"
