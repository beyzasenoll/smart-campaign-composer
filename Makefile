.PHONY: test test-export test-go test-page export-sessions

test: ## Run all tests in Docker. Every part runs, even if another one fails.
	@$(MAKE) --no-print-directory --keep-going test-export test-go test-page

test-export: ## Test the transcript export and .env.example
	docker compose -f compose.test.yaml run --rm --build export-tests

test-go: ## Check and test the Go code
	trap 'docker compose -f compose.test.yaml down --remove-orphans' EXIT; \
	docker compose -f compose.test.yaml run --rm --build go-tests

test-page: ## Check and test the page
	docker compose -f compose.test.yaml run --rm --build page-tests

export-sessions: ## Copy redacted Claude Code transcripts to ai-sessions/
	python3 scripts/export_sessions.py
