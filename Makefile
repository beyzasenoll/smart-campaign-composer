.PHONY: test export-sessions

test: ## Run all tests in Docker
	docker compose -f compose.test.yaml run --rm --build export-tests

export-sessions: ## Copy redacted Claude Code transcripts to ai-sessions/
	python3 scripts/export_sessions.py
