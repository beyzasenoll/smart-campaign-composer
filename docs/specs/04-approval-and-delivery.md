# 04: Approval and delivery

Status: Approved

## Goal

A marketer approves a campaign, starts it, and watches the messages go out. Everyone gets each message at most
once, even when the provider fails or a worker crashes. No real message is ever sent.

The reasons are in D-21 to D-24, and the meaning of each status in A-23.

## Acceptance criteria

Built in three steps, with a review after each.

### Step 1: Approval

- [x] AC-1: When the drafts are finished, the campaign is saved with its brief, audience and texts. Every checked
  edit is saved as a new version. An older edit that arrives late never replaces a newer one.
  (verified: `TestSave`, `TestSaveNothing`, `TestEdit`, `TestDraftsForAnAudience`, `TestDraftsThatCannotBeSaved`,
  `CampaignDrafts.test.ts`)
- [x] AC-2: The marketer sees how many SMS and emails would go out, and approves. This saves one message for each
  person and channel, with its final text and address. Either everything is saved or nothing. Nothing is sent yet.
  (verified: `TestApproveSavesMessages`, `TestApproveSavesAllOrNothing`, `CampaignDrafts.test.ts`, and in Docker with a
  browser)
- [x] AC-3: The backend refuses an approval, says why, and saves no messages if:
  - the draft isn't ready, or nobody can be reached
  - the texts or the brief aren't the ones on the screen
  - the list of recipients has changed. The page then shows the new numbers, and the marketer can approve again

  If another version is saved, the page saves the one on the screen as the newest, and the marketer can approve that.
  This also works after an answer got lost.
  (verified: `TestApproveRefused`, `TestApproveRefusesChangedRecipients`, `TestTimeDoesNotChangeTheRecipients`, `TestApproval`,
  `CampaignDrafts.test.ts`, and in Docker with a browser)
- [x] AC-4: After approval, the page locks the texts. "Change" unlocks them, cancels the approval and deletes the
  messages. The backend does the same for any change, whatever the page does.
  (verified: `TestChangeCancelsApproval`, `TestStartAndEditAtOnce`, `CampaignDrafts.test.ts`, `AudienceFinder.test.ts`)
- [x] AC-5: "Start sending" works only for an approved campaign. After that, neither the campaign nor its list can
  be changed. Approving or starting twice, even at the same moment, has no further effect.
  (verified: `TestStart`, `TestManyClicksAtOnce`, `TestStartAndEditAtOnce`, `TestApproval`, `TestTableRules`)
- [x] AC-6: The API refuses requests to any address other than `localhost` and `127.0.0.1`. Other
  websites can't show the page inside their own.
  (verified: `TestOnlyLocalAddresses`, and in Docker through the page's web server, including the header
  `Content-Security-Policy`)

### Step 2: Delivery

**Mock provider**
- [x] AC-7: It accepts SMS and emails over HTTP and sends nothing. Most requests succeed. Some are slow (1 to 3
  seconds), rejected, or answered with 5xx or 429, and some lose the connection before or after the message was
  accepted. `Retry-After` comes as seconds or as a date. More than 100 requests in a second on one channel also get a
  429. The shares can be set in `.env`.
  (verified: `TestFaults`, `TestShares`, `TestSlowAnswers`, `TestRetryAfterInBothFormats`, `TestLimitsEachChannel`,
  `TestReadShares`, and in Docker)
- [x] AC-8: It accepts each idempotency key only once, also if two requests arrive together or it was restarted in
  between. A repeat gets the same answer and is counted.
  (verified: `TestAcceptsEachKeyOnce`, `TestAcceptsSimultaneousRequestsOnce`)

**Workers**
- [x] AC-9: Two workers run by default. They send only messages of started campaigns, and never the same one at the
  same time.
  (verified: `TestTwoWorkersSendEachMessageOnce`, `TestStartReleasesOnlyItsMessages`, `TestTakeover`, and in Docker)
- [x] AC-10: Consent is checked right before every request, including repeats. Whoever has withdrawn it for that channel
  is skipped.
  (verified: `TestConsent`)
- [x] AC-11: Requests are repeated with the same key after a 5xx, a timeout or a lost connection, with growing waits.
  Another 4xx fails at once.
  (verified: `TestResults`, `TestWaitsGrow`, `TestWaitAfter`, `TestNoHiddenRepeats`, `TestRepeatsComeFirst`)
- [x] AC-12: After a 429, no worker uses that channel until `Retry-After` is over, in both formats. The other channel goes
  on. If the header is missing or unreadable, the usual wait applies. The message itself never waits less than usual.
  (verified: `TestThrottled`, `TestThrottledMessagesWaitLonger`, `TestRetryAfterWithAnotherClock`, `TestParseRetryAfter`)
- [x] AC-13: A message gets at most 8 requests, and 429s count. Then it is "failed", or "unknown" if one of them may have
  been accepted.
  (verified: `TestResults`, `TestThrottled`, `TestProviderIsDown`, `TestTakeover`)
- [x] AC-14: A worker that is stopped finishes its current requests first. If it crashes, another one takes over its
  messages after about 30 seconds, with the same keys.
  (verified: `TestStoppedWorkerFinishesItsRequests`,
  `TestProgramFinishesItsRequestsWhenStopped`, `TestTakeover`, `TestDatabaseIsAway`. In Docker, 17 requests of a killed
  worker were repeated after 30.0 to 31.4 seconds)
- [x] AC-15: While both workers send, the provider receives at most 100 requests per channel in any one second,
  including repeats. This is measured at the provider, in an automated test and with two containers in Docker. In
  both, each worker has sent a part, and some requests were repeats.
  (verified: `TestLimitIsShared`. In Docker, a campaign with 6,242
  messages needed 6,664 requests, and the provider measured at most 97 per second on both channels)
- [x] AC-16: The worker and the provider have health checks. Their logs never contain a text, name, address or connection
  detail.
  (verified: `TestProgramFinishesItsRequestsWhenStopped`, `TestLogHasNoCustomerData`, `TestDatabaseIsAway`,
  `TestRefusesBadRequests`, `TestWithoutDatabase`, and the health of the containers in Docker)

### Step 3: Dashboard and metrics

- [x] AC-17: The page lists approved and started campaigns, also after a reload: the 10 newest, and older ones that still
  have messages to send. If some can be missing, it says so. An approved one can be started there, or its approval
  cancelled.
  (verified: `TestLatest`, `TestLatestShowsWhatMatters`, `CampaignList.test.ts`, and in Docker with a browser)
- [x] AC-18: For each channel of a campaign, the page shows how many messages are waiting, sent, skipped, failed and
  unknown, and also requests per second, repeats, 429s, the average response time and a pause. It updates within 2
  seconds, without a reload.
  (verified: `TestLatest`, `TestProgressArrivesByItself`, `CampaignList.test.ts`, and in Docker with a browser)
- [x] AC-19: If the connection is lost, the page says that the numbers are old. It reconnects by itself and then shows
  the current state.
  (verified: `TestProgressEndsWithoutDatabase`, `CampaignList.test.ts`, and in Docker by stopping the API)
- [x] AC-20: `/metrics` gives the totals of all campaigns and both workers in the Prometheus format: messages by channel
  and status, requests by channel and result, and response times. It contains no customer data or texts. Without the
  database, it answers 503.
  (verified: `TestMetrics`, `TestMetricsWithoutDatabase`, `TestReadTotals`, and in Docker)
- [x] AC-21: After `docker compose up --build` without a key, the example brief can be approved, started and watched
  until it finishes, even if one worker is killed on the way. The provider then has accepted every "sent" message exactly
  once.
  (verified: in Docker with a browser. One worker was killed
  halfway. 595 of 599 messages were sent, each accepted exactly once, and the provider had rejected the other 4)

## Edge cases

| Case | Covered by |
|---|---|
| The same campaign is open in two tabs, and one of them edits it | AC-3, AC-5 |
| A change and "Start sending" arrive at the same moment | AC-4, AC-5: only one of them wins |
| The provider accepts a message, but the worker can't save the result | AC-14: repeated with the same key |
| A worker reports a result after another one has taken over | AC-9, AC-14: "sent" is never replaced |
| Consent is withdrawn after a request with an unknown outcome | AC-10, AC-13: not repeated, and ends as "unknown" |
| A shorter `Retry-After` arrives during a longer pause | AC-12: the longer one counts |
| `Retry-After` is 0 or a date in the past | AC-12: no pause for the channel, and the usual wait for the message |
| The clocks of the provider and the worker differ | AC-12: a date counts from the time on the provider's clock |
| Campaigns run at the same time | AC-15: they share the limit |
| No worker is running | AC-18: the messages stay "waiting" |

## Out of scope

- Stopping a campaign while it is sent, and sending failed messages again by hand.
- Login and roles, schedules, and news about whether a message arrived.
- Opening an unapproved draft again after a reload.
- A button for withdrawing consent. Tests cover it, and a documented database command lets you try it.
- Running Prometheus or Grafana.
