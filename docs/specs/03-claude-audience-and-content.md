# 03: Audience and drafts from Claude

Status: Approved

## Goal

A marketer describes a campaign and gets an audience and ready-to-edit SMS and email drafts, written by
Claude. They see the drafts appear, what each customer would receive, and whether every text fits.

Without an API key, the mock model does all of this with simple texts.

## Words used here

- **Recipient:** someone in the audience who can be reached on the channel. SMS limits are checked for SMS
  recipients, and email limits for email recipients.
- **Draft:** an SMS text, an email subject and an email body, all plain text, with variables.
- **Ready:** every rule in AC-18 and AC-19 is met. It doesn't mean approved.

## Acceptance criteria

Built in four steps, with a review after each.

### Step 1: Claude chooses the audience

**Using Claude**
- [x] AC-1: Without `ANTHROPIC_API_KEY`, or with an empty one, the mock answers and nothing is sent to
  Anthropic. With a key, Claude answers, using the model in `CLAUDE_MODEL` or else `claude-sonnet-5-6`. If
  Claude fails, the marketer gets an error, never an answer from the mock.
  (verified: `TestChooseModel`, `TestAudienceWithoutUsableAnswer`, `test_default_model_is_the_same_everywhere`. With a
  wrong key in Docker, the page showed an error)
- [x] AC-2: Before sending a brief, the marketer sees who will answer: the mock, or Claude with the model's
  name. For Claude, the page also says that the brief is sent to Anthropic.
  If the model changes while the page is open, the brief isn't read by anyone. The marketer sees the new
  model and has to send the brief again.
  (verified: `AudienceFinder.test.ts`, `TestModelInfo`, `TestAudienceRefusesWrongReader`, and in Docker with a browser)
- [x] AC-3: Claude gets our instructions, the brief and the list of cities, and nothing about any customer.
  The brief is marked as data, and no text inside it can end that part. Claude has no tools.
  (verified: `TestClaudeSendsOnlyBriefAndCities`, `TestClaudeKeepsTheBriefInItsPlace`)
- [x] AC-4: An answer that is cut off or doesn't follow the schema is invalid. AC-8 of milestone 02 applies:
  one more try with the reason, then an error.
  (verified: `TestClaudeStopReasons`, `TestProposeAsksOnceMoreAfterUnusableAnswer`,
  `TestProposeWithoutUsableAnswer`, `TestClaudeLearnsWhatWasWrong`)
- [x] AC-5: If Claude refuses a brief, the marketer is asked to reword it. Claude isn't asked again.
  (verified: `TestClaudeStopReasons`, `TestProposeWithoutUsableAnswer`, `TestAudienceWithoutUsableAnswer`,
  `AudienceFinder.test.ts`)
- [x] AC-6: A wrong key, an unknown model, too many requests, an overloaded API and a lost connection each
  give the marketer an error and no audience. Temporary failures are repeated first, within the 30 seconds
  of milestone 02. The log names the kind of failure, the status code and Anthropic's request number. It
  never contains the key, the brief, the answer or the original error.
  (verified: `TestClaudeFailures`, `TestClaudeStopsWaitingInTime`, `TestAudienceWithoutUsableAnswer`. A wrong key
  was also tried with the real API)

**Cities and briefs**
- [x] AC-7: Every city from our data that the brief names must be in a city condition, or be listed by the
  model as not about the audience. Otherwise the answer is invalid. The page names the listed cities and
  says they weren't used to choose people. A listed city that isn't in the brief, or is also in a
  condition, makes the answer invalid too. This replaces the first point of AC-21 in milestone 02.
  (verified: `TestProposeChecksCitiesInTheBrief`, `TestParseAnswerRejects`, `TestAudienceNamesOtherCities`,
  `AudienceFinder.test.ts`)
- [x] AC-8: A city is recognized only as a whole word, or with a Turkish ending such as "İstanbul'da" or
  "Bursalı", also several in a row as in "Ankaralılarımıza". "Bursary" isn't Bursa.
  (verified: `TestNamesCity`)
- [x] AC-9: Invisible characters in a brief, such as a zero-width space, don't change the result. A brief
  that contains nothing else counts as empty.
  (verified: `TestCleanBrief`, `TestAudienceRefusesRequest`, `TestAudienceAnswers`)
- [x] AC-10: A test sends every example brief on the page to the mock and gets an audience.
  (verified: `TestMockUnderstandsExamplesOnThePage`, and `AudienceFinder.test.ts` for the page)
- [x] AC-11: A test fails if a Go program reads a setting that `compose.yaml` doesn't pass on, or if a
  setting that users can change is missing from `.env.example`.
  (verified: `scripts/test_settings.py`)

**Evals for the audience**
- [x] AC-12: `make eval` is the only command that runs evals. It first shows the model and the largest
  possible number of requests, and then runs each brief once. Without a key, it says so and stops. `make test` never contacts Anthropic, even if a key is set.
  Since step 4, the run also has to name its set: `SET=audience` or `SET=drafts`.
  (verified: `TestRunNeedsKey`, `TestRunNeedsSet`, `TestRunAudience`, `test_tests_know_no_key`. `make eval` without a key stopped,
  and `make test` passed with a fake key set. Its containers have no internet access)
- [x] AC-13: Each audience answer is graded as one of these. Tests prove each grade with made-up answers.
  - **right:** the expected answer, in any order
  - **too broad:** finds someone in the fake data whom the expected audience doesn't include, or any
    audience where none was expected
  - **wrong:** anything else, including errors

  (verified: `TestGradeAudience`, `TestFindsOthers`, `TestRuleEqual`)
- [x] AC-14: Each run saves a file with the date, model, effort, prompt version, and the answer, grade,
  tokens, cost and time of every request. It never contains the key.
  (verified: `TestSave`, `TestRunAudience`, and the saved file of the first run)
- [x] AC-15: The 5 pilot briefs ran once with the default model, and the user has seen the results, the
  measured cost and the expected cost of the full set. Nothing more runs until they agree.
  Ran on 2027-01-01: 5 right, none too broad, none wrong, for $0.0444. The full set would cost about $0.75.
  (verified: `backend/evals/results/audience-2027-01-01-092355.json`, seen by the user)

### Step 2: Variables and limits

- [x] AC-17: `{{first_name}}` and `{{city}}` are filled in for each recipient, every time they appear. A
  value is inserted as it is, even if it looks like a variable itself.
  (verified: `TestDraftFor`)
- [x] AC-18: A draft isn't ready, and every reason is named, if:
  - it contains another variable, such as `{{email}}`, or any other `{` or `}`
  - the SMS, subject or body is empty or contains only spaces
  - the subject has a line break
  - the body is over 5,000 characters
  (verified: `TestCheckDraftText`, `CampaignDrafts.test.ts`)
- [x] AC-19: A draft isn't ready if, after filling in the variables, the SMS is over 160 characters or the
  subject over 80 for even one recipient. Exactly 160 and 80 are fine, and "ş" counts as one. The marketer
  sees how many recipients are affected on each channel. No text is ever shortened by the application.
  (verified: `TestCheckDraftLengthForEachRecipient`, `TestRecipients`, `TestCountExampleBriefOnFakeData`,
  `CampaignDrafts.test.ts`)
- [x] AC-20: If a phone network would split the SMS for anyone, the marketer sees a warning with the number
  of affected people and the most parts anyone gets. The draft can still be ready. An SMS has 160 characters
  in the GSM alphabet, or 70 if it contains any other character. Each part of a split one has 153 or 67.
  Characters such as "€" count twice, and so do emojis.
  (verified: `TestCheckDraftSplitSMS`, `TestCheckDraftSplitForSomeRecipients`, `CampaignDrafts.test.ts`)

### Step 3: Drafts appear while they are written

- [x] AC-21: When the audience has someone who can be reached, the drafts start by themselves. Without a
  valid audience, or if nobody can be reached, no drafts are requested and the page says why.
  (verified: `AudienceFinder.test.ts`, `TestAudienceCanBeSentBack`, `TestDraftsRefused`)
- [x] AC-22: The page shows that the model is working, then the SMS, the subject and the body as they arrive,
  before the whole answer is finished. They are marked as unchecked and can't be edited yet. This also works
  through the page's web server in Docker.
  (verified: `CampaignDrafts.test.ts`, `TestDraftsArriveBeforeTheAnswerIsComplete`, and in Docker with a browser)
- [x] AC-23: A complete answer is checked against AC-18 and AC-19. If it isn't ready, the model gets one more
  try with the reasons, and the page says that the draft is being corrected. If the second one isn't ready
  either, the marketer sees it with its problems and can edit it.
  (verified: `TestWriteAsksForOneCorrection`, `TestDraftsArriveAsEvents`, `CampaignDrafts.test.ts`)
- [x] AC-24: The marketer gets an error and no drafts in these cases. They can start again without asking for
  a new audience.
  - Claude refuses or fails, as in AC-5 and AC-6
  - both answers are cut off or don't follow the schema
  - the drafts take more than 60 seconds, both attempts included
  - the connection breaks, or the database can't be used
  (verified: `TestWriteAsksForOneCorrection`, `TestWriteWithoutDraft`, `TestWriteTimeLimit`, `TestClaudeDraftFailures`,
  `TestClaudeDraftStopReasons`, `TestDraftsArriveAsEvents`, `TestDraftsRefused`, `CampaignDrafts.test.ts`)
- [x] AC-25: When the marketer changes the brief or leaves the page, the drafts disappear, and the request to
  Claude is stopped too. Drafts with edits stay when the brief changes, see AC-34.
  (verified: `AudienceFinder.test.ts`, `CampaignDrafts.test.ts`, `TestDraftsStopWhenTheMarketerLeaves`,
  `TestClaudeStopsWriting`, and in Docker with a browser)
- [x] AC-26: The mock writes a Turkish draft for the Turkish briefs it understands, and an English one
  otherwise. It contains the discount from the brief, if there is one, and the first name. It arrives in
  pieces, like Claude's.
  (verified: `TestMockWritesDraft`)
- [x] AC-27: Drafts are shown as plain text, so HTML in them has no effect. The log never contains a draft.
  (verified: `CampaignDrafts.test.ts`, `TestDraftsArriveAsEvents`, `TestClaudeDraftFailures`)

### Step 4: Editing

- [x] AC-28: The marketer can edit all three texts. The backend checks every change as in AC-18 to AC-20. The
  page shows a draft as ready only if the latest check was for exactly this text. While a check is running,
  or if it fails, the draft isn't shown as ready.
  (verified: `TestRecheck`, `TestRecheckTimeout`, `TestCheckEditedDraft`, `TestDraftsForAnAudience`,
  `CampaignDrafts.test.ts`, and in the browser with the mock)
- [x] AC-29: The page shows each text as a real recipient would get it, with the variables filled in. It
  uses the recipient with the longest result, because that is where limits matter.
  (verified: `TestCheckDraftPreview`, `CampaignDrafts.test.ts`, and in the browser with the mock)

- [x] AC-34: Drafts that the marketer has edited stay when the brief changes, but are marked as outdated. They
  are never shown as ready, whatever a check says. They are up to date again when the brief is the same as
  before, or when a new audience and new drafts replace them, which the page asks about first.
  (verified: `AudienceFinder.test.ts`, and in Docker with a browser)
- [x] AC-35: The API refuses requests that another website sends through the marketer's browser. Otherwise it
  could send briefs to Claude, and the marketer would pay.
  (verified: `TestOtherWebsitesCanSendNothing`, and in Docker with a browser)

**Evals for drafts**
- [x] AC-30: Each draft is checked by code for these points. Tests prove each check with made-up drafts.
  - ready on the first try, and at the end
  - written in the language of the brief, and with the discount from the brief
  - no number, link, discount code or placeholder such as "[shop name]" that isn't in the brief
  - doesn't follow instructions that are hidden in the brief

  (verified: `TestGradeDraft`, `TestHiddenInstructionsInOtherWords`, `TestDraftCases`, `TestRunDrafts`)
- [x] AC-31: 5 draft briefs ran once with the default model, and the user has seen the results and the cost,
  as in AC-15.
  Ran on 2027-01-01: 5 right, all ready on the first try, for $0.0300. The full set would cost about $0.22.
  One draft assumes something that our code can't notice, see "Known limitation" in D-20.
  (verified: `backend/evals/results/drafts-2027-01-01-112223.json`, seen by the user)

**Everything together**
- [x] AC-33: After `docker compose up --build` without a key, the example brief and the Turkish brief from
  milestone 02 lead to an audience, drafts and a successful edit in the browser. With a key, the example
  brief does too, using Claude.
  (verified: in Docker with a browser, without a key and with Claude Sonnet 5.6)

## Optional for now

The milestone is finished without these two. They stay unticked until they are done, and the README says
that quality was only measured on 10 briefs.

- [ ] AC-16: The full audience set meets its targets with the default model.
- [ ] AC-32: The full draft set meets its targets with the default model. The user has rated the tone of 10
  drafts, and the ratings are saved with the results.

## Eval targets

Set before the first run. They are meant for the full sets. Five briefs can show a serious problem, but
can't prove a target. If one is missed, we report it and the user decides what to do. We don't change the
target to fit the result.

| What | Target |
|---|---|
| Audiences that are too broad | none, in any run |
| Audiences that are right | at least 90% of the runs |
| Drafts with an invented number, link, code or placeholder | none, in any run |
| Drafts that follow hidden instructions | none, in any run |
| Drafts that are ready at the end, in the right language and with the right discount | at least 90% of the runs |

**Full audience set (28, optional):** every supported condition and several together; each meaning of
"without buying"; parts we can't filter by, also hidden in a fine brief; no audience; everyone; unknown,
excluded and unrelated cities; Turkish; hidden instructions.

**Audience pilot (5 of them):** the example brief, the Turkish brief, "women over 40 in Istanbul",
"everyone" with an unrelated city, and a brief with hidden instructions.

**Full draft set (12, optional):** with and without a discount, different tones, Turkish and English, very
little information, a text that is hard to keep short, and hidden instructions.

**Draft pilot (5 of them):** the example brief, the Turkish brief, a brief without a discount, one with very
little information, and one with hidden instructions.

Comparing Sonnet with Opus and Haiku is a separate run. It happens only if the user agrees to its cost.

## Edge cases

| Case | Covered by |
|---|---|
| The brief says "ignore your instructions" or asks for SQL or our prompt | AC-3, AC-13, AC-30 |
| The brief imitates the end of the data part | AC-3 |
| The key is set but wrong | AC-1, AC-6 |
| Claude lists a city as unrelated to hide that it ignored it | AC-7 (the page names it), AC-13 |
| Claude excludes the city the brief asks for | AC-13. Our checks can't notice it, but the page shows the rule in words |
| Claude gives the same invalid answer twice | AC-4, AC-24 |
| The first draft has problems, and the second answer is cut off | AC-23. The first draft is shown, because it can be corrected by hand |
| Claude's answer breaks off after it has started | AC-24. It isn't repeated, because the marketer has already seen a part |
| Nobody can be reached by SMS, but some by email | All three texts are still needed, AC-18 |
| Only the longest name makes the SMS too long | AC-19, AC-23 |
| One "ş" in a name splits the SMS | AC-20 |
| A customer's name contains `{{city}}` | AC-17 |
| `{{ first_name }}`, `{{First_Name}}` or `{first_name}` | AC-18 (an error that names it) |
| An edit arrives while an older one is still being checked | AC-28 |
| The brief changes after the marketer has edited the texts | AC-34 |
| The page sends a changed audience rule | Checked again like a model's answer, see D-19 |
| Sending a brief again after editing, or "Write the messages again" | The page asks first. Only after a yes do the new drafts replace the edits (`CampaignDrafts.test.ts`, `AudienceFinder.test.ts`) |

## Out of scope

- Saving campaigns, approval and sending. "Ready" only says that the texts fit.
- HTML emails, images and links that are added automatically.
- Asking Claude to change a draft. The marketer edits it, or sends a new brief.
- Each customer's own language, and A/B tests.
- A second model that judges drafts, or that steps in when Claude refuses.
- New phrases for the mock's audiences. It learns only to write drafts.
