# 02: Audience rules

Status: Approved

## Goal

A marketer describes an audience in plain language and sees how the application understood it, how many
people match, and how many of them it can reach. A mock model answers. The real Claude API follows in
the next milestone.

## Supported conditions

A rule is a list of conditions, and a person must meet all of them.

| About | Condition |
|---|---|
| City | is one of, or is none of, the given cities |
| Signup | within the last N days, or more than N days ago |
| Latest cart addition | within the last N days |
| Latest purchase | within the last N days, or not within them |
| Latest purchase | never |
| Latest purchase | not since the latest cart addition |
| Total spent | at least, or at most, X lira in the last N days |

N is a whole number from 1 to 365. "The last N days" are the N × 24 hours before now. A signup is stored
as a day and counts as 00:00 UTC.

## Acceptance criteria

Listed in the order we plan to build them.

**Checking a rule**
- [x] AC-1: Every supported condition is accepted. A rule is rejected, with a reason, if it:
  - isn't JSON, or has other text around the JSON
  - has no conditions
  - contains an unknown key, field or operator, or a value that is missing or doesn't belong there
  - asks about a name, contact detail or consent

  (verified: `TestParseAccepts`, `TestParseRejectsForm`, `TestParseRejectsWholeRule`)
- [x] AC-2: A rule is rejected, with a reason, if a number of days isn't from 1 to 365, a city isn't in
  our data, or an amount isn't a plain number from 0 to 1,000,000,000 lira with at most two decimals.
  (verified: `TestParseAccepts`, `TestParseRejectsValues`, `TestParseRejectsWholeRule`)

**Finding the audience**
- [x] AC-3: Each condition finds exactly the right people, including in these cases:
  - an event or signup exactly at the edge of the N days, which counts as within them
  - an event or signup in the future, which never counts
  - nothing in the cart ever: never matches "not bought since the latest cart addition"
  - a purchase before, after and at the same moment as the latest cart addition; at the same moment
    counts as bought
  - no purchases ever: matches "never bought" and "not bought within N days", and counts as having
    spent 0 lira

  (verified: `TestCountConditions`)
- [x] AC-4: With several conditions, only people who meet all of them are found.
  (verified: `TestCountNeedsEveryCondition`, `TestCountKeepsValuesApart`,
  `TestCountConditionsThatExcludeEachOther`)
- [x] AC-5: The audience has four numbers: people who match the rule, and of those, people reachable on
  at least one channel, by SMS, and by email. A person is reachable on a channel if they agreed to it
  and have the contact detail for it. Someone reachable on both counts once as reachable.
  (verified: `TestCountReachablePeople`)
- [x] AC-6: On the fake data, the rule for the example brief in `docs/requirements.md` gives the same
  four numbers as a separate calculation in Go. Each other meaning of "without buying" gives a
  different number of matching people. (verified: `TestCountExampleBriefOnFakeData`)

**Working with the model's answer**
- [x] AC-7: The model's answer is exactly one of these: a rule, "everyone", the parts of the brief we
  can't filter by, or "the brief names no audience". Anything else is invalid. "Everyone" matches all
  customers, but counts only the reachable ones as reachable. (verified: `TestParseAnswerAccepts`,
  `TestParseAnswerEveryone`, `TestParseAnswerRejects`, `TestProposeUsesValidAnswer`)
- [x] AC-21: An audience that ignores a city in the brief is an invalid answer, so AC-8 applies. Added after
  the review, because "everyone" for a brief about Istanbul would reach about three times as many people.
  - Each city from our data that the brief names must be in a city condition of the rule. "Everyone" has no
    conditions, so it is invalid as soon as the brief names one of our cities.
  - "İSTANBUL", "Istanbul" and "İstanbul'da" are the same city. A city we don't have isn't checked.
  - The check doesn't apply when the answer is "unsupported" or "names no audience".
  - The check doesn't know what the city means. "Tell everyone about our new shop in Istanbul" gives an
    error, and the marketer has to leave out the city.

  (verified: `TestProposeChecksCitiesInTheBrief`. Milestone 03 replaced the first and the last point: the model
  can say that a city isn't about the audience.)
- [x] AC-8: After an invalid answer, the model is asked once more and told the reason. If the second
  answer is valid, it is used. If not, the marketer gets an error and no audience. There is never a
  third attempt. (verified: `TestProposeAsksOnceMoreAfterInvalidAnswer`, `TestProposeWithoutUsableAnswer`)
- [x] AC-9: If the model fails or doesn't answer, the marketer gets an error and no audience, at most
  30 seconds after sending the brief, both attempts included. (verified: `TestProposeTimeLimit`,
  `TestProposeWithoutUsableAnswer`, `TestProposeStopsWhenTheMarketerLeaves`)

**The mock model**
- [x] AC-10: The mock turns English briefs into the right rule. It knows at least two wordings for every
  supported condition and understands the example brief. Changing the city or the number of days in a
  brief changes the rule. (verified: `TestMockUnderstandsConditions`,
  `TestMockGivesTheSameRuleForBothLanguages`)
- [x] AC-11: A Turkish brief gives exactly the same rule as the English example brief. Changing the city
  or the number of days changes both rules in the same way. The tests use this paraphrase:

  > İstanbul'da oturan ve son 30 gün içinde sepetine ürün koyup satın almayan müşterilere %30 indirimi
  > hatırlat. Kısa ve sıcak bir dille yaz.

  The original Turkish brief isn't in the repository, because we don't know if it may be public. It is
  checked by hand on the developer's computer, and must give the same rule too.

  (verified: `TestMockGivesTheSameRuleForBothLanguages` for the paraphrase. The original was compared
  outside the repository on 2027-01-01, also with other cities and numbers of days.)
- [x] AC-12: The mock never ignores a part of a brief. Every word must belong to a condition, to the
  message (such as the discount or the tone), or to a fixed list of filler words. Otherwise it returns
  no rule and names the parts it couldn't use. This covers:
  - things we don't store, such as "women over 40", and words it has never seen, such as "left-handed"
  - a city that isn't in our data, and a period longer than 365 days
  - "not", "or", "except" and similar words outside a known condition, which are never filler
  - briefs that can mean two audiences, such as "everyone but who never bought anything" and "not in
    Istanbul and in Ankara"

  (verified: `TestMockNamesWhatItCannotUse`, `TestMockNoticesEveryExtraWord`,
  `TestMockNeverTurnsAnExceptionAround`)
- [x] AC-13: "Everyone" is the answer only when the brief says so, for example "all customers". When
  the mock knows every word, but none describes an audience, it answers that the brief names none.
  (verified: `TestMockTellsEveryoneFromNoAudience`)

**The API**
- [x] AC-14: An empty brief, or one over 2,000 characters, is refused with a reason, and the model isn't
  asked. Characters such as "ş" count as one. (verified: `TestAudienceRefusesRequest`,
  `TestAudienceWhileDatabaseIsDown`)
- [x] AC-15: When the database can't be used, the marketer gets an error and no audience. The log says
  why, without connection details. No log entry contains the brief. (verified:
  `TestAudienceWhileDatabaseIsDown`, `TestAudienceWhenDatabaseFails`, `TestAudienceWithoutUsableAnswer`,
  `TestAudienceWhenModelIsTooSlow`,
  `TestProposeWithoutUsableAnswer`)

**The page**
- [x] AC-16: After sending a brief, the marketer sees the audience in plain words, including what
  "without buying" was taken to mean, and how many people match and how many can be reached, as
  separate numbers, with SMS and email below. A note explains when nobody matches, and when people
  match but none can be reached. (verified: `frontend/src/audience/AudienceFinder.test.ts`, `TestDescribe`,
  `TestAudienceAnswers`)
- [x] AC-17: Without an audience, the page shows no numbers, says what went wrong and what to do next.
  This covers a part we can't filter by (with a list of what is possible), a brief without an
  audience (with example briefs), a model error, and an API that can't be reached.
  (verified: `frontend/src/audience/AudienceFinder.test.ts`)
- [x] AC-18: While waiting, the page shows that it is working and doesn't send the brief again. When the
  marketer changes the brief, the old result disappears.
  (verified: `frontend/src/audience/AudienceFinder.test.ts`)
- [x] AC-19: The page says that a mock model is in use, which understands only simple wording.
  (verified: `frontend/src/audience/AudienceFinder.test.ts`)

**Everything together**
- [x] AC-20: After `docker compose up --build` without a `.env` file, the example brief shows an audience
  in the browser. So do the Turkish brief from AC-11 and a brief with another city. With
  `ANTHROPIC_API_KEY` set, nothing changes. (verified: once in Chrome on 2027-01-01, with other ports and
  a new database. Also with the database and the API stopped.)

## Edge cases

| Case | Covered by |
|---|---|
| The model returns SQL, or puts SQL into a value | AC-1, AC-2 |
| The brief or the model tries to include people without consent | AC-1, AC-5 |
| Agreed to a channel, but has no phone or email | AC-5 |
| Conditions that exclude each other | AC-4, AC-16 (shows 0) |
| Part of the brief is supported and part isn't | AC-7, AC-12 (no audience) |
| "İstanbul", "istanbul" and "İstanbul'da" | AC-10, AC-11 |
| "People who are not in Istanbul", "in Istanbul or Ankara", "in Izmir, but not in Ankara" | AC-10, AC-12 (understood or refused, never the opposite) |
| The brief names a city, but the model's audience ignores it | AC-21 |
| The model returns an empty rule | AC-1, AC-8 |

## Left for the Claude milestone

The review found these. The mock doesn't trigger the first two. Milestone 03 solved all but the first, which
only the evals can notice.

- The city check accepts "not in Istanbul" for a brief about customers in Istanbul, because the rule
  contains the city.
- The city check compares the start of each word, so "bursary" counts as Bursa. A correct "everyone" would
  then be refused.
- A brief with an invisible character, such as a zero-width space, is refused with a part that looks empty.
- Nothing checks automatically that the mock understands the example briefs on the page. They were checked
  once by hand.

## Out of scope

- The real Claude API, its prompt, the default model and the evals. They are the next milestone. The
  mock proves nothing about how well Claude understands briefs.
- Saving campaigns and recipients, and approval.
- SMS and email content. The discount and tone in a brief have no effect yet.
- Editing the rule by hand. The marketer changes the brief instead.
- Choosing channels for each campaign.
- A list of the people in the audience.
- "Or" between conditions, apart from several cities.
- Turkish briefs with other wording than the original and the paraphrase in AC-11, and other languages.
  The mock refuses them. The page itself is in English.
