.PHONY: test test-export test-go export-sessions

test: test-export test-go ## Run all tests in Docker

test-export: ## Test the transcript export
	docker compose -f compose.test.yaml run --rm --build export-tests

test-go: ## Check and test the Go code
	trap 'docker compose -f compose.test.yaml down' EXIT; \
	docker compose -f compose.test.yaml run --rm --build go-tests

export-sessions: ## Copy redacted Claude Code transcripts to ai-sessions/
	python3 scripts/export_sessions.py
