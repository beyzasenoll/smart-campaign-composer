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

### A-4: Who can approve? (Open)
Approval must come from a person, but the requirements don't mention login or roles.
- **Proposal:** one marketer role without login, listed as a known limitation in the README.

## Audience

### A-5: What does "without buying" mean? (Open)
It could mean never, not in the last 30 days, or not since adding to the cart.
- **Proposal:** no purchase since the most recent cart addition. The UI shows the
  interpretation so the marketer can correct it.

### A-6: Which channels does a person receive? (Open)
- **Proposal:** every channel in the campaign that they have consented to, so one person can
  receive both an SMS and an email.

### A-11: Does someone who agreed to a channel but has no contact detail for it count? (Open)
A person can agree to SMS and still have no phone number. The fake data includes such people.
- **Proposal:** no. The audience size counts only people we can reach on at least one channel, and
  shows the number for each channel.

## Content

### A-7: How are 160 SMS characters counted? (Open)
A single SMS holds 160 characters in the basic GSM alphabet, but only 70 if it contains
characters outside it, such as "ş" or "ğ". The requirement only says 160 characters.
- **Proposal:** enforce 160 characters as written, and warn when the text would be split into
  several SMS parts.

### A-8: What if personalization exceeds the limit for only some recipients? (Open)
- **Proposal:** block approval and show how many recipients are affected. Never cut text silently.

## Delivery

### A-9: Do retries count toward 100 messages per second? (Confirmed)
- **Agreed:** yes. Every request to the provider counts, including retries.

### A-10: What happens when a send has an unknown outcome? (Confirmed)
If the connection drops after the provider accepts a message, we can't tell whether it was sent.
Preventing duplicates then depends on the provider recognizing repeated requests.
- **Agreed:** the mock provider supports idempotency keys, and we retry with the same key. The
  README states that a provider without them couldn't give this guarantee.
