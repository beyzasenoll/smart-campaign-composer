# Decisions

Important technical choices, what else we considered, and what each choice costs us.
What unclear requirements mean is tracked in [assumptions.md](assumptions.md).

These record the design we agreed on. Whether the code does what they say is proven by the
acceptance criteria in `docs/specs/`.

## D-1: PostgreSQL is the only data store

**Date:** 2026-12-27

**Context:** We need to store users, campaigns and messages, and let several workers write at the
same time.

**Decision:** Use PostgreSQL. Don't add a second data store unless a measured need appears.

**Alternatives**
- **SQLite:** simpler to run, but allows one writer at a time, which suits several workers poorly.
- **MySQL:** would work, but offers no advantage for this project.

**Cost:** One more container than SQLite would need.

## D-2: The message queue is our own PostgreSQL table

**Date:** 2026-12-27

**Context:** Approving a campaign must queue its messages. If approval and queueing are two writes
to two systems, one can fail: an approved campaign that never sends, or messages for a campaign
nobody approved.

**Decision:** Keep one row per message in a PostgreSQL table, and create the rows in the same
transaction as the approval.
- A unique rule on campaign, person and channel means approving twice adds nothing.
- Workers claim rows with `FOR UPDATE SKIP LOCKED`, so two workers don't take the same one.
- A claim expires, so another worker can pick up the message after a crash.
- A `next_attempt_at` column holds delayed retries.

**Alternatives**

| Option | Strength | Why not here |
|---|---|---|
| River (Go library on PostgreSQL) | Retries and recovery are included | We need our own message table for status anyway, and the library would hide the logic this project depends on most |
| Redis Streams | Fast, and good at shared rate limits | A second system to write to. Can lose recent writes in a crash, depending on its settings |
| RabbitMQ | The best pure job queue: redelivers unfinished work automatically | A second system to write to, for a load PostgreSQL handles easily |
| Kafka | Very high volume, and events can be replayed | Weak fit for single jobs with delayed retries, and the heaviest to run |

Each separate broker would also need an outbox: a PostgreSQL table of messages plus a process that
copies them over. We would then have the table and the broker.

**Cost**
- We write claiming and crash recovery ourselves, and they are easy to get subtly wrong. Integration
  tests must stop a worker in the middle of a send and count what the provider received.
- Workers poll, which adds a short delay before sending.
- The queue shares the database's capacity with the rest of the application.

**Limits:** No queue can guarantee exactly one delivery to an outside provider. That also depends on
the provider recognizing repeated requests, see A-10 in `assumptions.md`.

**Reconsider when:** load stays in the thousands of messages per second, or other services need to
read the same messages. The table can then become the outbox for a broker. To keep that change small,
all queue code stays in one package.

## D-3: The shared rate limit is kept in PostgreSQL

**Date:** 2026-12-27

**Context:** Each channel may send 100 messages per second in total, however many workers run. A
limit inside each worker process would multiply with every worker added.

**Decision:** Keep one row per channel. Workers reserve the next free send time from it, 10 ms after
the previous one, and wait for that time. When the provider answers HTTP 429, the row is paused until
`Retry-After` ends, which stops every worker on that channel.

**Alternatives**
- **Redis:** the usual choice, and faster. Not worth another service at 200 messages per second.
- **A fixed share for each worker:** no coordination needed, but wrong as soon as a worker starts,
  stops or crashes.
- **A single sending process:** simple, but it can't be scaled and stops all sending if it fails.

**Cost**
- All workers on a channel compete for one row. Reserving several send times at once would reduce
  that if it becomes a problem.
- Send times are spaced evenly, but network delays can still bunch requests up on arrival. The
  provider's 429 answer is the safety net.

## D-4: Live updates use Server-Sent Events

**Date:** 2026-12-27

**Context:** Two features are live: drafts appear while Claude writes them, and the dashboard shows
delivery progress. In both, data flows only from the server to the browser.

**Decision:** Use Server-Sent Events (SSE) for both. Dashboard updates are built from the message
table, so a browser that reconnects gets the current state and never depends on events it missed.

**Alternatives**
- **WebSockets:** two-way, which we don't need, and we would handle reconnecting ourselves.
- **Polling:** simplest, and good enough for the dashboard, but it can't show a draft as it's written.

**Cost**
- The browser's built-in `EventSource` only sends GET requests, so starting a generation needs a
  separate request.
- Any proxy in front of the API must not buffer these responses.

## D-5: The API, worker and mock provider run as separate services

**Date:** 2026-12-27

**Context:** The rate limit and duplicate protection have to hold across several workers. That can
only be shown with more than one worker process.

**Decision:** Three Go programs in one module. `docker compose up` starts one API, two workers and
one mock provider. The provider is reached over HTTP, like a real one.

**Alternatives**
- **API and worker in one process:** fewer containers, but restarting the API would interrupt
  sending, and the shared limit would go untested in normal use.
- **Mock provider as Go code inside the worker:** faster, but it can't produce real timeouts, lost
  connections or HTTP 429 answers.

**Cost:** More containers and configuration.

## D-6: Backend packages are grouped by purpose

**Date:** 2026-12-27

**Decision:**

```
backend/
  cmd/setup, cmd/api, cmd/worker, cmd/mockprovider
  internal/api        HTTP routes
  internal/database   database settings and safe error messages
  internal/segment    audience rules: validation and query building
  internal/content    templates, variables and length limits
  internal/campaign   drafts and approval
  internal/delivery   queue, rate limit and retries
  internal/llm        Claude, the mock model and prompts
  internal/seed       fake customers and their shopping events
  internal/testdb     an empty database for each integration test
  migrations/
frontend/             Vue 3, TypeScript, Vite
evals/                sample briefs and expected results
```

Folders are created when their first code is written, not in advance.

**Alternatives:** Grouping by layer (`handlers`, `services`, `models`) is familiar from other
languages, but one change then touches every folder, and Go packages end up depending on each other
in circles.

**Cost:** It isn't always obvious where code shared by two packages belongs. Decide case by case, and
don't create a general `utils` package.

## D-7: Go's standard HTTP server and pgx

**Date:** 2026-12-27

**Decision:** Use `net/http` for the API and `pgx` for PostgreSQL, with SQL written by hand. Other
libraries need a reason and the user's agreement.

**Alternatives**
- **Gin or Echo:** more built in, but `net/http` already routes by method and path, and we have few
  endpoints.
- **`database/sql`:** works with any database, but we only use PostgreSQL and `pgx` supports more of
  its features.
- **An ORM:** hides the SQL, and the queue depends on exact locking behavior.
- **`sqlc`:** generates typed Go code from SQL. A good option if handwritten queries become
  repetitive, but the audience query is built at run time, which it doesn't suit.

**Cost:** We write request parsing, error responses and row scanning ourselves.

## D-8: Shopping history is stored as events, consent as a yes/no per channel

**Date:** 2026-12-27

**Context:** Audience rules ask questions such as "added to the cart in the last 30 days and hasn't
bought since". What "without buying" means is explained in A-5 in `assumptions.md`.

**Decision:**
- **Users** have a first name, last name, email, phone, city, signup date, and a yes/no consent for
  SMS and for email. Email and phone can be missing.
- **Shopping events** have one row per cart addition or purchase, with the user, date and amount.
- **Amounts** are exact decimals in lira, the only currency.
- **The kind of event** is text, limited to `cart_add` and `purchase` by a check.

**Alternatives**
- **Summary columns on the user**, such as `last_cart_at`: simpler and faster to query, but each new
  kind of question needs a new column.
- **A consent history table:** shows when consent changed, which audits need. Nothing in our
  requirements uses it, and sending only needs the current answer.
- **Amounts in whole kuruş:** avoids decimals in Go, but "spent over 500" would have to become 50000
  in every rule from Claude, which is easy to get wrong.
- **A PostgreSQL enum for the kind:** as strict as the check, but harder to change later.

**Cost:** Audience queries have to look through events, which needs a suitable index.

## D-9: A one-time setup program runs migrations with goose

**Date:** 2026-12-27

**Context:** The database must be ready before the API and workers start. If each of them ran the
migrations, they could collide.

**Decision:** `cmd/setup` runs the migrations, creates the fake data and exits. Docker Compose starts
the other services only after it succeeds. Migrations are plain SQL files run by `goose` and built
into the program. They only go forward: a mistake is fixed with a new migration. A PostgreSQL
advisory lock lets only one setup work at a time. A second one waits, then finds nothing left to do.

**Alternatives**
- **The API does it at startup:** one program fewer, but the workers would have to wait for the API.
- **`golang-migrate`:** very similar. Either would do.
- **Our own runner:** no dependency, but it repeats solved work.
- **No lock:** Docker Compose starts one setup, but a second one started by hand would fail with a
  "duplicate key" error. The data would stay correct. Checking for users inside the transaction
  doesn't help, because it can't see what another transaction hasn't committed.
- **`goose`'s own lock:** covers the migrations, but not the fake data.
- **Scripts that undo each migration:** more code to test that we would probably never use.

**Cost:** A fourth program and one more dependency.

## D-10: Fake data is generated by code, with dates relative to today

**Date:** 2026-12-27

**Context:** With fixed dates, "in the last 30 days" would match nobody a month later.

**Decision:** Go code creates 5,000 users from a fixed random seed. The people are the same every
time, and event dates are counted back from the day the data is created.
- The day is the date in UTC, and the last events are from the day before. The result doesn't depend
  on the computer's time zone, and nothing is in the future.
- About 10% of the users have no events, because audience rules must handle such people too.
- Fixed shares of people left a cart recently, or bought soon after filling one. This way the example
  brief always finds enough people on fresh data, and a rule that forgets "without buying" gives a
  clearly different number.
- Emails look like `customer-0001@example.com`, because `example.com` is reserved for examples. Phone
  numbers are `+90000` and seven digits, because no Turkish number starts with a zero after the
  country code. A Go version of Google's phone number library rejects them as invalid.
- 5% have no email and 5% have no phone, independent of their consent.
- Everything is saved in one transaction with PostgreSQL's `COPY`. If half of it could be saved, the
  next run would see users and take the job for finished.

**Alternatives**
- **A SQL file:** easy to read, but its dates go stale.
- **Individual or batched inserts:** about 5.6 and 1.2 seconds, against 0.5 for `COPY`. Tests create
  this data many times.
- **Phone numbers with 555, as in films:** not safe in Turkey, where they count as valid mobile
  numbers.
- **Moving the dates on every start:** the data would never age, but setup would then change existing
  data.

**Cost:** Data in an existing database still ages, and after about a month the example brief finds
nobody. `docker compose down -v` starts again with fresh dates.

## D-11: Tests run in Docker with their own database

**Date:** 2026-12-27

**Decision:** `make test` starts a temporary PostgreSQL in Docker, runs every test in containers and
removes it afterwards. It never uses the application's database. Each integration test gets its own
empty database, and the test containers have no internet access. When one part fails, the others still
run, so one run shows every failure. We use PostgreSQL 18, because 19 has
only just had its first release and we need nothing new in it.

**Alternatives**
- **Testcontainers:** starts databases from inside the Go tests, but it needs access to Docker from
  within the test container and adds a dependency.
- **Replacing the database with a fake in tests:** faster, but it can't prove locking, unique rules
  or the audience queries.

**Cost:** The first run is slow, because it downloads images.

## D-12: Two health checks, and no connection details in logs

**Date:** 2026-12-27

**Decision**
- `/healthz` only says that the API is running. `/readyz` also sends a tiny query to the database and
  waits at most 1 second. The API starts while the database is down, and recovers by itself.
- An attempt to connect takes at most 2 seconds. By default, `pgxpool` waits up to 2 minutes, and
  hanging attempts kept `/readyz` at 503 long after the database was back.
- Every failed `/readyz` logs a short reason of our own, such as "connection refused" or a PostgreSQL
  error code. The response only says "unavailable". If the client cancels the request, nothing is
  logged, because that says nothing about the database.
- Neither the API nor setup logs the original text of a connection error. `pgx` puts the user,
  database and address into it, and calls its own hiding of passwords "best effort".

**Alternatives**
- **One health check:** a database outage would look like a broken API, and restarting the API
  wouldn't help.
- **Logging a failure only when the status changes:** quieter, but the API would have to remember its
  last status.
- **A fake database in the tests:** simpler than our small proxy in front of a real PostgreSQL, but it
  can't show that the connection pool recovers.

**Cost**
- The log doesn't say which address was tried. Whoever runs the API can see it in the settings.
- If the network fails silently while every connection in the pool is in use, `/readyz` recovers about
  15 seconds after the database is back (measured). `pgx` waits that long before it gives up a broken
  connection, and has no setting for it. A database that stops normally closes its connections, so
  recovery is immediate.

## D-13: A small Vue page that asks for the status every 5 seconds

**Date:** 2026-12-27

**Decision**
- Vue 3, TypeScript and Vite, tested with Vitest. Only Vue itself reaches the browser. No router,
  state library, CSS framework or linter until something needs one.
- The page asks `/readyz`, waits 5 seconds after each answer, and cancels a check after 3 seconds. A
  change shows after about 8 seconds at most.
- It checks the content of the answer as well as the status code, because a web server in front of
  the API uses the same codes.
- The browser only talks to the page's own address, and the page's web server passes requests on to
  the API.

**Alternatives**
- **Server-Sent Events for the status:** they need more code, and can't report that the API itself is
  down. We still use them for the drafts and the dashboard (D-4).
- **The browser calls the API directly:** the API would need rules for requests from other sites
  (CORS).
- **Tests in a real browser with Playwright:** a large download for one page. Consider it again when
  the campaign flow exists.
- **TypeScript 7:** `vue-tsc` 3.4.5 crashes with it, so we use 6.0.3.

**Cost:** `npm audit` reports a moderate problem in `glob`, which `@vue/test-utils` brings in. It only
runs in tests, on our own files.

## D-14: How Docker Compose starts the application

**Date:** 2026-12-27

**Decision**
- The database starts first, then setup, then the API, but only if setup succeeded.
- nginx serves the page in its own container and passes requests on to the API. The page doesn't wait
  for the API, so it can show that the API is missing.
- nginx looks up the API's address on each request. With the usual configuration, it refuses to start
  while the API isn't there.
- All Go programs share one small image without Go. No program of ours runs as root, and neither does
  nginx.
- The database password is fixed in `compose.yaml`. The database has no published port and holds only
  fake data.

**Alternatives**
- **The Go API serves the page:** one container fewer, but the page would disappear together with the
  API.
- **The password as a setting:** PostgreSQL uses it only when the volume is created, so a later change
  would lock the API out.
- **An automated test that starts everything:** slow, and it needs free ports. We checked by hand, and
  can add it if we set up a CI pipeline.

**Cost**
- This setup is for one computer. A real deployment needs a secret password and HTTPS.
- On Linux, programs on the same computer can connect to the database at its container address, with
  the password from `compose.yaml`. Docker allows this even without a published port. On a Mac, that
  address can't be reached from outside Docker's virtual machine.
- On Linux, use Docker 28 or newer. In older versions, other machines on the same local network can
  reach ports published on `127.0.0.1`, and with some network settings also ports that aren't
  published ([Docker: port publishing](https://docs.docker.com/engine/network/port-publishing/),
  [Docker 28 changes](https://www.docker.com/blog/docker-engine-28-hardening-container-networking-by-default/)).

## D-15: The model fills in a small rule format, and our code builds the SQL

**Date:** 2026-12-27

**Context:** Claude has to describe an audience in a way we can check completely. SQL written by the
model must never run.

**Decision**
- A rule is a flat list of conditions, each with a field, an operator and its values. All of them must
  be true.

  ```json
  {"conditions": [
    {"field": "city", "operator": "in", "cities": ["Istanbul"]},
    {"field": "last_cart_add", "operator": "within_days", "days": 30},
    {"field": "last_purchase", "operator": "not_since_last_cart_add"}
  ]}
  ```
- These are all the conditions:

  | Field | Operators | Values |
  |---|---|---|
  | `city` | `in`, `not_in` | `cities` |
  | `signup` | `within_days`, `more_than_days_ago` | `days` |
  | `last_cart_add` | `within_days` | `days` |
  | `last_purchase` | `within_days`, `not_within_days` | `days` |
  | `last_purchase` | `never`, `not_since_last_cart_add` | none |
  | `total_spent` | `at_least`, `at_most` | `amount` in lira, `days` |
- One function turns JSON into a rule and rejects everything it doesn't know. Other packages can't
  build a usable rule in another way, so an unchecked one can't reach the database by accident.
- One invalid condition rejects the whole rule, because leaving it out would find more people. The error
  lists every problem at once, because the model gets only one more try.
- We read the JSON with `encoding/json/v2`, which is part of Go. The older `encoding/json` accepts
  `"FIELD"` for `"field"`, and uses the last value when a key appears twice.
- Amounts are kept as whole kuruş in an `int64`, never as floating-point numbers, which can't hold
  499.90 exactly. An amount can be at most 1,000,000,000 lira. That is far more than anyone spends, so a
  larger number is a mistake. It also stays far below the largest `int64`, so turning lira into kuruş
  can't overflow. Plain digits are required, because JSON also allows `1e400`.
- Each allowed pair of field and operator has one fixed piece of SQL, written by us, in the same table
  that lists its values. Nothing from the model becomes part of the SQL: field and operator only select
  a piece, and values are passed as parameters, which PostgreSQL receives separately. Tests prove this
  with SQL as a city name, without relying on the check of the city.
- The current time comes from Go as a parameter, so every condition uses the same moment and tests can
  choose it. Signups are compared in UTC, whatever the time zone of the database session.
- The check for consent and contact details isn't part of the rule. The backend always adds it.
- "Everyone", "we can't filter by this" and "no audience named" are separate answers next to the rule,
  so an empty list never means everyone. Every answer names its type, and a value that belongs to
  another type makes it invalid:

  ```json
  {"answer": "rule", "rule": {"conditions": [ … ]}}
  {"answer": "everyone"}
  {"answer": "unsupported", "parts": ["women over 40"]}
  {"answer": "no_audience"}
  ```
- An unsupported part doesn't have to appear in the brief word for word, because a model may shorten it.

**Alternatives**
- **SQL from the model, checked by us:** more flexible, but checking SQL reliably is very hard.
- **One key for each answer, such as `{"everyone": true}`:** shorter, but allows `{"everyone": false}`.
- **Nested groups with "and" and "or":** can express more briefs, but is harder to check and to explain
  on the page. A city condition can list several cities, which covers the most common "or".
- **A query builder library:** saves little with about ten fixed pieces of SQL, and adds a dependency.
- **Showing an audience with a warning when a part can't be filtered:** more convenient, but easy to
  overlook, and the message would reach too many people.

**Cost**
- A brief that needs "or" between different conditions can't be expressed.
- The checks prove that a rule is safe, not that it is what the marketer meant. The page therefore
  shows it in plain words, and Claude's rules need evals.

## D-16: A mock model that recognizes key phrases, before the real Claude API

**Date:** 2026-12-27

**Decision**
- This milestone builds the rule, the query and the page with a mock. The real API, its prompt, the
  default model and the evals come right after.
- The mock looks for English key phrases, cities and numbers, so a changed brief gives a changed
  audience. It also knows the Turkish wording of the example brief, but no other Turkish.
- The mock has to account for every word. If one is left that it doesn't know, it gives no rule and
  names it. So it can never ignore part of a brief, which A-12 in `assumptions.md` forbids. Few words are
  ignored everywhere. "But" isn't one of them: "everyone but those in Istanbul" would select Istanbul.
- When a brief can mean two audiences, the mock refuses it instead of guessing. "But" is understood only
  where it can't mean "except", and a city to include can't follow one to exclude.
- After an invalid answer, the model is asked once more, with its answer and the reason. After a second
  one, the marketer sees an error.
- The marketer waits at most 30 seconds for both attempts and the database together. A limit for each
  attempt would cut off a slow first answer for no reason. A model has to stop when it is canceled,
  because Go can't stop it from outside.
- When the model fails, we don't ask again. A client for the real API can repeat such requests itself.
- Errors contain neither the brief nor the answer, because they are logged. The model's own error can
  quote the brief or an API key, so it isn't passed on. Instead, there are three fixed errors: failed, no
  answer in time, and invalid twice. The client for the real API can log safe details itself, such as the
  status code and the request number.
- If the brief names a city from our data and the audience ignores it, the answer is invalid. "Everyone"
  for a brief about customers in Istanbul would reach about three times as many people. The model gets
  its second attempt with this reason, and then the marketer sees an error. AC-21 in
  `docs/specs/02-audience-rules.md` describes the check. D-19 adds a way for the model to name cities that
  aren't about the audience.
- Our code can't check whether an answer fits the rest of the brief. The page therefore shows the audience
  in plain words with its size, a person has to approve it, and Claude's answers need evals.
- Tests that need bad or slow answers use their own fake model. No special words in a brief trigger
  errors.

**Alternatives**
- **Claude first:** shows the hardest part earlier, but rule errors and prompt errors would be hard to
  tell apart, and tests need the mock anyway.
- **A list of unsupported topics, such as age:** accepts more wordings, but silently ignores everything
  that isn't on the list. "Left-handed people in Istanbul" would give everyone in Istanbul.
- **Fixed answers for a few briefs:** simpler, but any other brief would fail or get a wrong audience.
- **Only a warning when a city is ignored:** never stops a correct answer, but is easy to overlook.
- **A second model that checks the first:** could notice more, but costs time and money, and can be wrong
  too. Consider it if the evals show that we need it.
- **No second attempt, or more than one:** without one, a single slip stops the marketer. With more,
  the wait grows for little gain.

**Cost:** "Tell everyone about our new shop in Istanbul" gives an error, although everyone is right. The
marketer has to leave out the city. We have to look at this again when the brief also shapes the message.
The log doesn't show what was wrong with an answer.

The mock refuses some briefs that are fine, because it doesn't know a harmless word in them.
It then names the word, and the page says that a mock is in use. Refusing too much is safer than
messaging too many people. The mock also doesn't understand what a city refers to: "a discount in
Istanbul" selects people in Istanbul. The page shows the rule in words, so the marketer can notice it.

## D-17: One request for the audience, described in words by the backend

**Date:** 2027-01-01

**Decision**
- `POST /api/audience` takes a brief and returns the audience, or what is missing. Nothing is saved yet.
- The backend turns each condition into words. They stand next to its SQL, so a new condition can't be
  added without thinking about both.
- Errors have a fixed code, such as `database_unavailable`. The page has the title and the advice for each.
- The API refuses requests from other websites with `http.CrossOriginProtection` from Go's standard library.
  Browsers let any website send requests to this computer, and each one could cost money. nginx passes on the
  original `Host`, because older browsers are recognized only by comparing it with `Origin`. This doesn't replace
  a login, and programs on this computer can still use the API.
- The page waits at most 35 seconds, a little longer than the API needs at most. When the marketer changes
  the brief, the running request is canceled and its result disappears. Edited texts stay, see A-20.
- The note about the mock is fixed text. It becomes an answer of the API when there is a second model.

**Alternatives**
- **The page turns the rule into words:** keeps all text in one place, but the page would have to know
  every condition, and could describe one differently from what the SQL does.
- **Streaming the result:** the answer is short, so there is nothing to show early. Drafts will use
  streaming (D-4).

**Cost:** Translating the page would also mean changing the backend.

## D-18: Claude Sonnet 5.6 through the official Go SDK

**Date:** 2027-01-01

**Decision**
- The default model is `claude-sonnet-5-6` at `medium` effort. `CLAUDE_MODEL` changes it. The setting isn't
  called `ANTHROPIC_MODEL`, because Claude Code reads that name too, and Docker Compose prefers the value
  from the developer's shell.
- We use `anthropic-sdk-go`. It brings 1 direct and 18 indirect modules (v2.27.0), and handles streaming,
  repeated requests and error types.
- Without `ANTHROPIC_API_KEY`, the mock answers. With a key, a failure of Claude is an error. Switching to
  the mock would show an audience that Claude never saw.
- The page sends the name of the model it shows with every brief, and the API refuses the brief if another
  model would read it. Otherwise, after a restart with a key, a page that says "mock" would send briefs to
  Anthropic. Asking the API every few seconds would only make that less likely.
- When Claude refuses a brief, the marketer is asked to reword it. No other model steps in.
- Claude gets the brief, our cities and the variable names, never anything about a customer. The brief is
  passed as data, and Claude has no tools.

**Alternatives** (prices per million tokens, input and output; costs are our estimate for 3,000 input and
1,500 output tokens per campaign)

| Model | Price | Per campaign | Why not the default |
|---|---|---|---|
| Opus 5.6 | $4 / $20 | about $0.04 | Twice the price, slower, and Anthropic must keep the briefs for 30 days. The first choice if the evals show that Sonnet isn't good enough |
| Haiku 5.5 | $0.10 / $0.50 | about $0.001 | Fastest and cheapest, but meant for simpler tasks. Worth it if the evals show the same quality |
| Fable 5.2 | $8 / $40 | about $0.08 | Made for much harder work |

Sonnet costs $2 / $10, about $0.02 per campaign.

- **Our own small client:** no new modules, but we would write and test streaming and retries ourselves.
- **Another model when Claude refuses:** the API offers it, but as a beta feature, and we would have to
  evaluate that model too. The evals count refusals, so we can look at it again.
- **Prompt caching:** saves little, because our prompts are short and rarely sent twice within minutes.

**Cost:** We don't know yet how good Sonnet is at this. The evals have to show it. With a key, every brief
goes to Anthropic and costs money.

## D-19: Claude answers in JSON, and drafts are streamed in the answer to one request

**Date:** 2027-01-01

**Decision**
- Both requests to Claude use a JSON schema. It makes wrong answers rare, but our own checks decide: the
  API doesn't enforce lengths, and an answer can be refused or cut off.
- The schema is built from the same list of conditions as our check, so the two can't drift apart.
- The brief is sent as a value inside JSON, apart from our instructions. No text in it can end that value and
  pretend to be something else. Whether Claude still follows such text is what the evals check.
- The audience answer also lists cities from our data that the brief names for another reason:
  `"other_cities": ["Istanbul"]`.
- The audience comes first, and the drafts need a second request. Nothing is written for an audience that
  isn't valid, and a mistake can be traced to one of the two prompts.
- Drafts are streamed in the order SMS, subject, email body. They count as unchecked until the answer is
  complete.
- The page sends one POST request, and the drafts are its answer, as Server-Sent Events. D-4 expected a
  separate request to start, because `EventSource` can only send GET. Reading the answer with `fetch`
  avoids that and needs no stored state. If the connection breaks, the marketer starts again.
- Campaigns aren't saved yet. The page sends the audience rule back with each request, and the backend
  checks it like an answer from a model. Approval must not rely on a rule from the browser.
- The page doesn't read this rule. The API sends it as `selection`, including the cities that aren't about the
  audience, so every check from the first request can run again.
- Before the first event, a problem is a normal HTTP error. After it, the status 200 is already sent, so the
  problem is an event of its own, `failed`.
- If a draft breaks a rule, Claude gets one more try with the reason. If the second one does too, the
  marketer sees it with its problems, because a text can be corrected by hand. An audience can't.
- After an edit, the page asks the backend to check all three texts, 0.4 seconds after the last key. No model
  takes part. The rules exist only once, in Go, and only the backend knows the recipients. Each text comes back
  as the recipient with the longest result would get it.

**Alternatives**
- **Plain text with markers between the parts:** streams every part word by word, but nothing guarantees
  the structure.
- **Audience and drafts in one request:** cheaper and faster, but Claude would write for an audience that
  nobody has checked.
- **Saving the campaign now:** the browser would only need its number. This belongs to approval, which
  decides what is saved and when.

**Cost:** Inside JSON, Claude sends a text in one piece until it is about 200 bytes long. The SMS and the
subject each appear at once, and only the email body grows on the page.
With `npm run dev`, the page notices a broken connection only after 65 seconds, because Vite's proxy doesn't
pass it on.

## D-20: Evals with fixed expectations, outside the tests

**Date:** 2027-01-01

**Decision**
- For now, 10 invented briefs in `backend/evals/`: 5 for audiences and 5 for drafts, each run once. The full sets,
  28 and 12 briefs run three times each, are optional and come later if at all.
- Code grades them. An audience is compared with the expected rule, and with the people it finds in the
  fake data. Drafts are checked for limits, variables, language, the discount, and facts that aren't in the
  brief. Rating the tone of a few by hand is optional.
- The targets are in `docs/specs/03-claude-audience-and-content.md`, set before the first run.
- `make eval` is separate from `make test` and costs money. A person approves every run and has to name the
  set, so nobody pays for the wrong one by accident. It uses a new database each time, because nobody in old
  fake data has a cart from the last 30 days.
- The draft briefs come with a fixed audience, so a run pays only for the texts. Code can't notice a fact
  that is invented in words, such as "only today". A person has to read the texts for that.
- Results are saved with the model, prompt version, tokens, cost and time. The prompt version is calculated
  from the instructions and the schema, so nobody can forget to change it.

**Alternatives**
- **A second model as the judge:** can rate the tone of many drafts, but has to be checked against people
  first. Consider it if rating by hand becomes too slow.
- **Evals inside `make test`:** would need a key and internet access, cost money, and fail at random.

**Cost:** Ten briefs, each run once, can show a serious problem, but they don't prove that Claude is
reliable. They also can't tell two models apart. We wrote them ourselves, so real marketers may phrase
things differently.

**Known limitation:** Claude can assume something that the brief doesn't say, and our code only notices
numbers, links, codes and placeholders. In the first run, the brief only mentioned a "new winter collection",
and the email said "refresh your wardrobe". That is wrong if the shop doesn't sell clothes. The draft was still
graded "right". The marketer has to read every text, and should name the products in the brief.
The check for hidden instructions looks for typical words in the same way, so it can also miss some wordings.

## D-21: A campaign is saved when its drafts are finished

**Date:** 2027-01-01

**Context:** D-19 left open what is saved and when. Approval must cover exactly what the marketer saw, and the
browser can't be trusted to say what that was.

**Decision**
- The campaign is saved with its brief, audience and texts as soon as the drafts are finished. Every checked edit
  gets a new version number. Only the latest version is kept.
- An approval names the version and the brief on the screen. If either doesn't match, the backend refuses.
- The list of recipients is made again at approval, for the time at which the campaign was saved. If it isn't
  exactly the list that the marketer saw the numbers of, the backend refuses (A-22).
- Approval creates the messages in the same transaction (D-2), each with its final text and address. Workers
  take them only after a second request has started the sending (A-21).
- The API accepts only `localhost` and `127.0.0.1` as its address. Another website could otherwise point its own
  domain to this computer, and the check for other websites wouldn't notice.
- No website may show our page inside its own. It could trick a person into clicking "Approve" there, and for the API
  that click would look like any other.
- If the API refuses a version, it says which one is saved. The page then saves the texts on the screen as the next
  version, and the marketer has to approve them again. Counting up by one isn't enough: if an answer gets lost, the
  page doesn't know how far the API is.

**Alternatives**
- **Saving only at approval:** one step less, but only the page could notice an outdated draft.
- **Keeping every version:** a history that nothing in the requirements uses.
- **Filling in the variables while sending:** fewer stored texts, but a changed name could make an approved
  text different or too long.

**Cost:** Messages hold copies of names and addresses. Real customer data would need a rule for deleting them.

## D-22: How workers send, repeat and keep to the limit

**Date:** 2027-01-01

**Decision**
- Every request to the provider gets a row in an `attempts` table, written before it is sent. After a crash, a row
  without a result shows that the outcome is unknown.
- A message gets at most 8 requests, whatever the reason for repeating it. The waits are 1, 2, 4, 8, 16, 32 and 60
  seconds, each changed a little at random so that messages don't all return together. That is about 2 minutes.
- HTTP 429 also uses up one of the 8. It pauses the whole channel, so only the few requests already on their way
  are affected, and all other messages wait without losing an attempt.
- The pause is as long as `Retry-After` says, but a message never waits less than its usual time. With
  `Retry-After: 0`, the channel goes on at once. Repeating the message at once too could use up its 8 requests in
  a moment. A date is compared with the `Date` of the same answer, because the provider's clock can differ from ours.
- A request is cancelled after 5 seconds. A claim on a message expires after 30.
- Repeats that are due go before messages that were never sent. Otherwise they would wait until a big campaign has
  sent everything else, which took up to 30 seconds longer in a test with 6,000 messages.
- We send 95 requests per second and channel, not 100 as in D-3. Delays in the network can push requests closer
  together, and this leaves room for about 50 ms. The time comes from the database, because computers' clocks differ.

**Alternatives**
- **429 doesn't count as an attempt:** a message could then be repeated forever.
- **More attempts:** would survive a longer outage, but campaigns would take longer to finish.
- **Exactly 100 per second:** 5% faster, but the smallest delay would break the limit.

**Cost**
- If the provider is down for longer than about 2 minutes, messages fail, and nobody can send them again from the page.
- Every request costs a few small writes to the database.

## D-23: The mock provider remembers idempotency keys in PostgreSQL

**Date:** 2027-01-01

**Decision:** The provider saves the key of every message it accepts before it answers, in a table of its own that
no other program uses. It saves a hash of the content, but no text or address. The same key with the same content
gets the same answer and is counted as a repeat. With other content, it is an error.

**Alternatives**
- **In memory:** simpler, but restarting the provider would forget the keys, and a repeat would become a duplicate.
- **A database of its own:** closer to a real provider, but one more container.

**Cost:** The provider can't accept anything while our database is down. A real one wouldn't have that problem.
Real providers also forget keys after some time, often a day.

## D-24: Metrics come from the database

**Date:** 2027-01-01

**Decision:** The dashboard and `/metrics` both calculate their numbers from the messages and attempts. `/metrics` is
part of the API and uses the text format of Prometheus, which we write ourselves. We don't run Prometheus.

The page gets all campaigns with all numbers in one Server-Sent Events stream, every second. Each event is complete,
so a page that was reloaded or lost its connection needs nothing else.

**Alternatives**
- **Counters inside each worker:** the usual way, but a restart sets them to zero, and something would have to add
  up the workers.
- **The official Go library for Prometheus:** right for many metrics, but a new dependency for a handful of lines.
- **Prometheus and Grafana in Docker Compose:** two more containers that nobody needs to see a campaign's progress.
- **A list of campaigns and a stream for each one:** less data in each event, but browsers open only 6 connections to
  one address, and the page would have to put both together.

**Cost:** Each request to `/metrics`, and each second of an open page, counts rows. That took 15 ms with
6,000 messages. With millions of messages, we would need counters.
