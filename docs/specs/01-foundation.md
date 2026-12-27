# 01: Foundation

Status: Approved

## Goal

Anyone can clone the repository, start everything with one command, and see in the browser that the
application and its database of fake customers are ready.

## Acceptance criteria

Listed in the order we plan to build them.

**Tests for the transcript export**
- [x] AC-1: `make test` checks the export script: a planted email address, username, account ID and
  API key are all replaced, everything else stays the same, and a damaged transcript stops the export
  with an error. (verified: `scripts/test_export_sessions.py`)

**API**
- [x] AC-2: `GET /healthz` returns 200 while the API is running, even when the database is down.
  (verified: `TestHealthzWhileDatabaseIsDown`, `TestHealthzAnswersWhileReadyzWaits`,
  `TestProgramStartsWhileDatabaseIsDown`)

**Database and fake customers**
- [x] AC-3: Setup creates all tables in an empty database. Running it again changes nothing.
  (verified: `TestRunCreatesTables`, `TestRunAgainChangesNothing`, `TestTableRules`)
- [x] AC-4: When a migration fails, setup stops with an error that names the migration, and exits
  with a non-zero code.
  (verified: `TestRunNamesFailedMigration`, `TestRunRecoversFromFailedMigration`, `TestExitCode`)
- [x] AC-5: On an empty database, setup creates exactly 5,000 users and their shopping events. About
  10% of the users have no events. When users already exist, it adds and changes nothing.
  (verified: tests in `backend/internal/seed`, such as `TestFillSavesEverything`, which compares every
  saved value, and `TestRunAgainChangesNothing`)
- [x] AC-6: Creating the data twice for the same day gives identical users and events. Creating it for
  a later day gives the same users, with every date moved by the same number of days.
  (verified: `TestGenerateSameDay`, `TestGenerateLaterDay`, `TestFillSameDayGivesSameRows`)
- [x] AC-7: The data includes at least one person for each of these cases:
  - in Istanbul, added to the cart in the last 30 days, and: never bought, bought only before that,
    or bought after it
  - each of the four combinations of SMS and email consent
  - no phone, no email, consent to SMS without a phone, and consent to email without an email
  - a first name with "ş" or "ğ", and a first name of at least 20 characters

  (verified: `TestGenerateSuitsExampleCampaign`, `TestGenerateSpecialCases`,
  `TestFillSavesEverything`, `TestFillSavesContactDetails`)
- [x] AC-8: Every email address ends in `example.com`, and no phone number is valid.
  (verified: `TestGenerateSafeContactDetails`, `TestFillSavesContactDetails`)

**Readiness**
- [x] AC-9: `GET /readyz` returns 200 when the API can query the database. When it can't, it returns
  503 within 2 seconds, and returns 200 again once the database is back, without restarting the API.
  (verified: `TestReadyzFollowsDatabase`, `TestReadyzRecoversFromHangingConnections`)
- [x] AC-10: When the API isn't ready, the reason is in its log. Neither the log nor the response
  contains connection details: the password, user, database name or address.
  (verified: `TestReadyzFollowsDatabase`, `TestReadyzWithWrongPassword`, `TestReason`)

**Page**
- [x] AC-11: The page shows separately whether the API and the database are working. It tells "the API
  can't be reached" apart from "the database is down", and updates within 10 seconds without a reload.
  (verified: `frontend/src/status/SystemStatus.test.ts`, and once in Chrome with the real API and
  database: every change showed within 8 seconds, without a reload)

**Everything together**
- [x] AC-12: In a fresh clone without a `.env` file, `docker compose up` starts the database, setup,
  the API and the page, and the page shows that both are working.
  (checked in a fresh clone, with the page open in Chrome)
- [x] AC-13: When setup fails, the API doesn't start.
  (checked with a conflicting table: setup failed, the API wasn't started, and the page said so)
- [x] AC-14: The page (port 3000) and the API (port 8080) can be reached only from this computer. The
  database has no published port, and other machines can't reach it.
  (checked on a Mac with Docker 28: the ports in `docker compose config`, and connections to
  `127.0.0.1` and to the computer's network address. Not tried from a second machine. `DECISIONS.md`
  D-14 describes the limits on Linux.)
- [x] AC-15: `.env.example` lists every setting the application reads, and changing a port in `.env`
  works.
  (verified: `scripts/test_settings.py`. Changing both ports was checked in a clone.)
- [x] AC-16: `make test` needs only Make and Docker, runs the Go unit and integration tests, the page
  tests and the export tests, and fails if any of them fails. Running it while the application is up
  doesn't change the application's data.
  (checked without Go, Node and Python, beside the running application, and with one broken test in
  each part)

## Edge cases

| Case | Covered by |
|---|---|
| Database down at start or while running | AC-2, AC-9, AC-11 |
| Database accepts connections but doesn't answer | AC-9 |
| Old connections never get an answer after a network failure | AC-9 |
| `docker compose up` run a second time | AC-3, AC-5 |
| Two setups at the same time | AC-3, AC-5 (`TestRunAtTheSameTime`) |
| Broken migration | AC-4, AC-13 |
| Password appearing in a response | AC-10 |

## Out of scope

- Claude, audience rules, campaigns, the worker, the queue and the mock provider. The worker and
  provider containers are added in the delivery milestone.
- Whether people without contact details count in an audience (A-11), and what "without buying" means
  (A-5). The data covers every meaning.
- Delivery metrics.
- Refreshing the dates in an existing database. Use `docker compose down -v`.
