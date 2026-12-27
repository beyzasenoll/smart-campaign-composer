#!/bin/sh
# Formats a Go file after Claude edits it. Other files are ignored.
# Exit code 2 reports a syntax error back to Claude.
file=$(python3 -c 'import json, sys; print(json.load(sys.stdin)["tool_input"]["file_path"])') || exit 1

case "$file" in
*.go) gofmt -w "$file" || exit 2 ;;
esac
