# Assumptions and Open Questions

Unclear requirements, contradictions and the assumptions we make about them.
Technical choices and their alternatives go in `DECISIONS.md`.

**Status:** `Open` means the proposal is not agreed yet, so don't build on it.
`Confirmed` means it was agreed. `Replaced` means a later entry changed it; keep the old one.

## Approval

### A-1: Is the audience a rule or a fixed list of people? (Confirmed)
Users may start or stop matching the segment rule between approval and sending.
- **Agreed:** save the list of recipients at approval, so the approved audience can't change
  without anyone noticing.

### A-2: Does a consent withdrawal require reapproval? (Confirmed)
Audience changes require reapproval, but consent can be withdrawn after approval and must be
respected. Applied literally, one withdrawal would stop the whole campaign.
- **Agreed:** skip that person on that channel without reapproval. Removing people for consent
  is allowed; adding anyone is not.

### A-3: Can a campaign be edited once sending has started? (Confirmed)
Some recipients would already have the old version.
- **Agreed:** no. Content and audience are locked when sending starts.

### A-4: Who can approve? (Confirmed)
Approval must come from a person, but the requirements don't mention login or roles.
- **Agreed:** anyone who can open the page, without login. It is only reachable from this computer. The README
  lists this as a known limitation.

### A-21: Does approval start the sending? (Confirmed)
A change after approval has to cancel it. If sending started at once, there would be no time for a change.
- **Agreed:** two clicks. "Approve" saves the messages, and "Start sending" releases them. Until then, a change
  cancels the approval and deletes the messages.

### A-22: What if the audience changes between viewing and approving? (Confirmed)
"The last 30 days" moves on while the marketer edits, and someone may change their consent.
- **Agreed:** the periods end when the campaign was saved, not at approval. If the list is different anyway, the
  approval is refused, and the page shows the new numbers.
- Someone who buys after the campaign was saved still gets the message. This can't happen with our fake data.

## Audience

### A-5: What does "without buying" mean? (Confirmed)
It could mean never, not in the last 30 days, or not since adding to the cart. On the fake data, the
example brief matches about 170, 410 or 500 people, depending on the meaning. The exact number changes
a little during the day, because the 30 days end at the current time.
- **Agreed:** no purchase since the most recent cart addition. The page says so in words. A brief that
  clearly asks for one of the other meanings gets that one.

### A-6: Which channels does a person receive? (Confirmed)
- **Agreed:** every channel in the campaign that they have consented to, so one person can
  receive both an SMS and an email. For now, every campaign uses both channels.

### A-11: Does someone who agreed to a channel but has no contact detail for it count? (Confirmed)
A person can agree to SMS and still have no phone number. The fake data includes such people.
- **Agreed:** they match, but don't count as reachable. The page shows both numbers separately: how
  many people match, and how many of them we can reach on at least one channel and on each channel.

### A-12: What if a brief asks for something we can't filter by? (Confirmed)
For example "women over 40": we store neither gender nor age. Leaving that part out would reach far
more people than the marketer asked for.
- **Agreed:** show no audience, name the part, and list what is possible. This also holds when the rest
  of the brief is fine, and for the mock model.
- Our code notices only one thing that a model leaves out without saying so: a city from our data, see
  A-16. The mock leaves nothing out, because it accounts for every word. For Claude, the rest depends on
  the prompt, so the evals must include such briefs.

### A-13: What if a brief names no audience? (Confirmed)
"Offer 30% off" doesn't say to whom.
- **Agreed:** ask the marketer. Everyone is the audience only if the brief says so. An empty rule is
  always an error.

### A-14: What exactly are "the last 30 days"? (Confirmed)
Whole days would depend on a time zone.
- **Agreed:** the 30 × 24 hours before now. Periods can be 1 to 365 days long.
- Something that happened exactly 30 × 24 hours ago, or right now, is still within them.
- Signups and events in the future are ignored, as if they hadn't happened. This also holds for "never
  bought" and "not since adding to the cart".
- The signup is stored as a day without a time. It counts as 00:00 UTC on that day.

### A-15: What if a brief names a city we don't have? (Confirmed)
Nobody would match, and the marketer couldn't tell a typing mistake from an empty audience.
- **Agreed:** say that the city isn't in our data. Different spellings such as "İstanbul" are fine.
  A valid rule that matches nobody shows 0 with a note.

### A-16: What if a city in the brief isn't about the audience? (Confirmed)
"Tell everyone about our new shop in Istanbul" is for everyone. Until milestone 03 it gives an error,
because the audience ignores the city.
- **Agreed:** Claude lists such cities separately, and the page says that they weren't used to choose
  people. A city that is neither used nor listed still makes the answer invalid.

## Content

### A-7: How are 160 SMS characters counted? (Confirmed)
A single SMS holds 160 characters in the basic GSM alphabet, but only 70 if it contains
characters outside it, such as "ş" or "ğ". The requirement only says 160 characters.
- **Agreed:** enforce 160 characters as written, and warn when a phone network would split the text into
  several SMS. "ş" counts as one character.
- A name can cause the split too. About one in six first names in our fake data has such a letter.

### A-8: What if personalization exceeds the limit for only some recipients? (Confirmed)
- **Agreed:** the draft isn't ready, and the page shows how many recipients are affected. It can't be
  approved like this. Never cut text silently.

### A-17: Which variables can a text contain? (Confirmed)
The requirements give `{{first_name}}` only as an example.
- **Agreed:** `{{first_name}}` and `{{city}}`, because every customer has both. Anything else in braces
  is an error, so that no customer receives a text with a broken variable.

### A-18: In which language are the drafts? (Confirmed)
- **Agreed:** in the language of the brief. The mock writes Turkish for the Turkish briefs it understands,
  and English otherwise. Writing in each customer's own language stays optional.

### A-19: How long can an email be? (Confirmed)
The requirements limit only the subject.
- **Agreed:** plain text of at most 5,000 characters, before the variables are filled in. That is far
  more than a campaign email needs, and stops a huge text from being checked for thousands of people.

### A-20: What happens to edited texts when the brief changes? (Confirmed)
They were written for another brief, and perhaps for other people. But only the marketer could write them again.
- **Agreed:** they stay and are marked as outdated. An outdated draft can't be approved until it is updated:
  the brief is the same again, or new drafts replace it. Until approval exists, it is never "ready".
- Texts without edits still disappear, because the model can write them again.

## Delivery

### A-9: Do retries count toward 100 messages per second? (Confirmed)
- **Agreed:** yes. Every request to the provider counts, including retries.

### A-10: What happens when a send has an unknown outcome? (Confirmed)
If the connection drops after the provider accepts a message, we can't tell whether it was sent.
Preventing duplicates then depends on the provider recognizing repeated requests.
- **Agreed:** the mock provider supports idempotency keys, and we retry with the same key. The
  README states that a provider without them couldn't give this guarantee.
- The mock provider remembers the keys in PostgreSQL, so this also holds after it restarts.

### A-23: What do "sent", "failed" and "unknown" mean? (Confirmed)
- **Agreed:** "sent" means that the provider accepted the message. We don't learn whether it arrived.
- "Failed" means that the provider certainly didn't accept it. If even one request might have been accepted and no
  later one was, the message ends as "unknown", because the person may have received it.
- A 5xx answer counts as not accepted. The mock provider guarantees this. With a real one, we would have to ask.

### A-24: Which metrics are required? (Confirmed)
The requirements ask for a metrics endpoint, but name neither its path nor the metrics.
- **Agreed:** `/metrics` has the numbers of all campaigns together, and the page shows live numbers for each one.
