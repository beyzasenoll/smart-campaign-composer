# Smart Campaign Composer

Describe a campaign in plain language. Claude works out who should get it and writes the SMS and email. You check,
edit and approve the result. Two workers then send the messages through a queue to a mock provider, while the page
shows live progress.

All customers are invented, and no real message is ever sent. Without an API key, a mock model replaces Claude, so
everything works offline and for free.

## Setup

You need Docker with Compose, and Make for the tests. It was built and tested on macOS with Docker 28.

```sh
git clone https://github.com/beyzasenoll/smart-campaign-composer.git
cd smart-campaign-composer
docker compose up --build
```

Open http://localhost:3000. The first start also creates the tables and 5,000 customers. After
`docker compose down -v`, the next start creates them again, with new shopping dates.

| To                                                     | Use                                      |
| ------------------------------------------------------ | ---------------------------------------- |
| Stop, and keep the data                                | `docker compose down`                    |
| Stop, and delete all data, including your campaigns    | `docker compose down -v`                 |
| Change a port, the model or the provider's error rates | `cp .env.example .env`, then edit `.env` |

## Try the full flow

1. **Find the audience.** Paste this brief and click "Find audience":

   > Remind shoppers in Istanbul who left items in their basket in the last 30 days without buying. Offer 30% off, and
   > sound friendly and brief.

   The page explains the audience in words. About 500 people match, and about 420 of them can be reached.

2. **Check the messages.** They appear while they are written. Edit one: every change is saved and checked for every
   recipient. With an SMS of more than 160 characters, you can't approve.
3. **Approve.** This saves the final messages, but sends nothing. "Change" cancels the approval.
4. **Start sending.** Watch the numbers under "Campaigns". It takes about 10 seconds, and up to a minute if some
   messages have to be repeated. A few fail, because the mock provider rejects 1% of the requests.

Then try to break it:

- **Withdraw consent after the approval.** Run this between steps 3 and 4. Ten SMS are then skipped.
  ```sh
  docker compose exec database psql -U postgres -c "UPDATE users SET sms_consent = false WHERE id IN
    (SELECT user_id FROM messages WHERE channel = 'sms' AND status = 'waiting' LIMIT 10)"
  ```
- **Kill a worker while it sends.** The other one takes over its messages after 30 seconds. `docker compose up -d`
  brings the killed one back.
  ```sh
  docker kill campaign-composer-worker-1
  ```
- **Ask the provider what it received.** `accepted` counts different messages since the setup, and matches "Sent" on
  the page. `repeats` are requests that it recognized. `mostInOneSecond` must not exceed 100. The highest value we measured
  was 97.
  ```sh
  docker compose exec provider wget -qO- http://127.0.0.1:8080/stats
  ```

## Example briefs

| Brief                                                                                                                                     | Mock                                                 | Claude                                              |
| ----------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- | --------------------------------------------------- |
| The brief above                                                                                                                           | Finds the audience                                   | The same audience                                   |
| İstanbul'da oturan ve son 30 gün içinde sepetine ürün koyup satın almayan müşterilere %30 indirimi hatırlat. Kısa ve sıcak bir dille yaz. | The same audience, with Turkish messages             | The same                                            |
| Offer 20% off to all customers.                                                                                                           | Everyone, about 6,200 messages in one to two minutes | Not measured                                        |
| Tell women over 40 in Istanbul about our new spring collection.                                                                           | Refused: the data has no gender or age               | Refused for the same reason                         |
| Tell all our customers that our new shop in Istanbul is open. Sound excited.                                                              | Refused: it doesn't understand the wording           | Everyone, and Istanbul isn't taken for the audience |

An audience can depend on the city, the last purchase, the last cart addition, the total spent and the sign-up date.

## Mock or real Claude

The page always says which model reads the brief.

- **Mock:** the default. It recognizes fixed phrases in English and Turkish, and names the words it can't use.
- **Claude:** set `ANTHROPIC_API_KEY` in `.env` and start again. The default model is Claude Sonnet 5.6, and
  `CLAUDE_MODEL` changes it. In our evals, an audience and its messages cost about $0.015 together. Claude gets our
  instructions, the brief and the list of cities, but never customer data. If it fails, the page says so. It never
  falls back to the mock.

`ANTHROPIC_API_KEY= docker compose up --build` uses the mock even if there is a key in `.env`.

## Architecture

```mermaid
flowchart LR
    page[Vue page] -->|requests| api[Go API]
    api -->|live updates| page
    api -->|brief| model[Claude or mock model]
    api <--> db[(PostgreSQL)]
    db <--> w1[Worker 1]
    db <--> w2[Worker 2]
    w1 --> provider[Mock provider]
    w2 --> provider
```

- **The model never writes SQL.** It returns a JSON rule. Our code checks every field and value, then builds the query
  with parameters. A brief is untrusted, so hidden instructions in it can't reach the database or approve anything.
- **Approval covers exactly what was on the screen:** texts, brief and recipients. If one of them changes, it has to be
  approved again. The backend enforces this, not only the page.
- **PostgreSQL is also the queue.** Messages are created in the same transaction as the approval, so none can get lost
  in between.
- **Nobody gets a message twice.** Each message keeps one idempotency key for all its requests, also after a crash. If
  a connection breaks, the worker repeats the request, and the provider recognizes the key. If the outcome stays
  unclear, the message ends as "unknown", not as "failed".
- **The limit is shared.** All workers reserve their sending times in the database: 95 requests per second and channel,
  including repeats, to stay safely below 100. After HTTP 429, the whole channel waits as long as `Retry-After` says.
- **Consent is checked again before every request.**

[DECISIONS.md](DECISIONS.md) has the reasons and alternatives.

## Tests

```sh
make test
```

This needs only Docker and Make, takes one to a few minutes, and never calls Claude. It covers the Go code with a real
PostgreSQL and the race detector, the page, and the scripts. One test lets two workers send with errors and repeats, and
measures the rate at the provider. `make test-go` and `make test-page` run one part.

## Eval results

Evals check how well Claude follows a brief. We ran Claude Sonnet 5.6 once per brief on 2027-01-01:

| Set      | Right                              | Cost   | Checked by code                                                    |
| -------- | ---------------------------------- | ------ | ------------------------------------------------------------------ |
| Audience | 5 of 5                             | $0.044 | The same people as with the expected rule, or the expected refusal |
| Messages | 5 of 5, all ready on the first try | $0.030 | Limits, variables, language, discount and invented facts           |

Each set has the example brief in English and Turkish, and one brief with hidden instructions. Ten briefs can show a
serious problem, but they don't prove that Claude is reliable. Code also misses some mistakes: one email said "refresh
your wardrobe", although the brief never mentioned clothes. That is one reason why a person has to approve.

The [briefs](backend/evals) and [full answers](backend/evals/results) are in the repository. `make eval SET=audience` or
`SET=drafts` runs them again. This needs a key and **costs money**.

## Metrics and health

- http://localhost:8080/metrics has the totals of all campaigns in the Prometheus format: messages by channel and
  status, requests by channel and result, and response times. Prometheus itself isn't included.
- `/healthz` says that the API is running, and `/readyz` that it can also reach the database.
- `docker compose logs -f worker` shows every request that wasn't accepted. Logs never contain names, addresses, texts or
  briefs.

## Known limitations

**Use**

- There is no login. Anyone who can open the page can approve, so it is only reachable from your computer. A real
  deployment would need login, HTTPS and a secret database password.
- On Linux, use Docker 28 or newer. Older versions can expose the ports to the local network. We haven't tested Linux.
- The fake data ages. After about a month, the example brief finds nobody. `docker compose down -v` deletes the
  old data, and the next start creates new data.
- An unapproved draft can't be opened again after a reload.

**Delivery**

- "Sent" means that the provider accepted the message, not that it arrived.
- Avoiding duplicates depends on the provider recognizing repeated keys. Ours does, and a real one must too.
- A message gets at most 8 requests in about 2 minutes. If the provider is down for longer, messages fail, and the page
  can't send them again.
- A running campaign can't be stopped.
- The page lists the 10 newest campaigns, and older ones only while they have messages to send.
- Each 429 pauses its channel for about 2 seconds, so big campaigns average about 60 requests per second with the
  default settings.
- The dashboard counts rows every second. That is fine for thousands of messages, but not for millions.

**Content**

- SMS are limited to 160 characters, as required. Phone networks split an SMS with letters such as "ş" after 70, which
  can cost more. The page warns about it.
- We tested sending only with the mock model. Claude was measured with the ten evals above.

## More

- [docs/requirements.md](docs/requirements.md): what was asked for
- [assumptions.md](assumptions.md): unclear points, and how we settled them
- [docs/specs/](docs/specs): acceptance criteria for each milestone, and the tests that prove them
- [CLAUDE.md](CLAUDE.md) and [ai-sessions/](ai-sessions): how this was built with Claude Code

**AI tools:** the project was built with Claude Code. ChatGPT was used to discuss and prepare some of the prompts.
