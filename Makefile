.PHONY: test test-export test-go test-page eval export-sessions

test: ## Run all tests in Docker. Every part runs, even if another one fails.
	@$(MAKE) --no-print-directory --keep-going test-export test-go test-page

test-export: ## Test the transcript export and the settings
	docker compose -f compose.test.yaml run --rm --build export-tests

test-go: ## Check and test the Go code
	trap 'docker compose -f compose.test.yaml down --remove-orphans' EXIT; \
	docker compose -f compose.test.yaml run --rm --build go-tests

test-page: ## Check and test the page
	docker compose -f compose.test.yaml run --rm --build page-tests

# --user: the results belong to whoever starts this, not to the user in the container.
eval: ## Ask the real Claude about the briefs in SET, audience or drafts. COSTS MONEY and needs ANTHROPIC_API_KEY in .env.
	trap 'docker compose -f compose.eval.yaml down --remove-orphans' EXIT; \
	docker compose -f compose.eval.yaml build && \
	docker compose -f compose.eval.yaml run --rm --user "$$(id -u):$$(id -g)" eval eval $(SET)

export-sessions: ## Copy redacted Claude Code transcripts to ai-sessions/
	python3 scripts/export_sessions.py
