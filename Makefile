.PHONY: export-sessions

export-sessions: ## Copy redacted Claude Code transcripts to ai-sessions/
	python3 scripts/export_sessions.py
