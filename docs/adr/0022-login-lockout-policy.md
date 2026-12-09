# Login lockout: two counters, one carried window, and a wait that is the moment it ends

**Status:** accepted (v2.1). No earlier ADR covers authentication throttling —
the threat model's T6 describes the mitigation, not the trade it makes — and this
one exists because the trade was re-litigated twice in a day from wrong premises
about it.

**Update (2026-12-05).** `docs/security/threat-model.md` was deleted once its
review closed; T6's text is in git history, and the mitigation it described is
this ADR plus `internal/server/login.go` and its tests.

## Context

Sign-in is the one place an unauthenticated visitor spends a guess. The limiter
that answers it has two counters, and each answers a different attack: the keyed
counter bounds the guesses at one account from one address, and the coarse
counter bounds a spray that walks one password across many usernames and would
otherwise never reach any single keyed threshold. The coarse counter reserves
before the credentials are checked, and a correct password must be able to spend
that reservation without being refused for it.

Both questions that keep coming back — "how long can a victim be locked out?"
and "how long does the page say the wait is?" — were answered wrongly twice today,
once from the belief that the worst case was one window, and once from a test's
numbers being read as production's. Both answers are stated here so neither has
to be derived again.

## Decision

**1. Two counters, one window, keyed differently.**

- **Keyed:** (client address, folded username). Threshold **5 failures**. It is
  what turns a victim's username into a lockout only for the address doing the
  guessing, and what stops one account being hammered from one place.
- **Coarse:** client address alone. Threshold **50 failures**, all usernames
  together. Deliberately an order of magnitude above the keyed threshold,
  because a NAT, a carrier gateway or an office egress shares one address between
  people who each mistype a few times.
- Both counters share **one fixed window**, and its length is configuration with
  a shipped default of **15 minutes** (`defaultRateWindow`,
  `internal/server/auth.go`). An attempt is reserved atomically, before the mail
  server is touched, so a concurrent burst cannot all read the same
  pre-increment count.

**2. The carry rule.** The lockout compares the threshold against the failures of
the current window **plus those still recorded in the window before it**. Without
it, a burst straddling the boundary spends the threshold twice; with it, the
count a window holds follows the client into the next one.

**3. The worst case is two windows — that is the durable fact, the window length
is not.** Five wrong passwords can refuse a **correct** password for the
remainder of the current window, plus one further full window when the current
count itself reached the threshold. At the shipped 15-minute default that is **up
to ~30 minutes**, and the operator accepted that knowingly, as the price of the
carry rule. **If the window is ever raised, the accepted worst case doubles and
the acceptance in this paragraph has to be revisited rather than inferred**: an
hour-long window would mean up to two hours, with nothing else changed.

**4. The coarse cap refunds the slot a success reserved.** A success is a success
whatever the address's budget: without the refund, fifty-one correct sign-ins
from one address inside a window answer "too many attempts" before the password
is read — which is reachable by automation and, far worse, by a shared egress of
real users. A person holding the right password must not be refused because
automation signed in often from the same address.

**5. The advertised wait is the moment a correct password will be accepted — not
a window length.** One computed duration feeds both the `Retry-After` header and
the on-page sentence, so they cannot disagree, and it is derived from the counter
that actually refused: a client whose current window is light is quoted the end of
that window, and a client whose count has reached the threshold is quoted the end
of the next one, because that is when the carried count finally clears. A retry
at exactly the advertised instant is accepted, and that is asserted in both
directions.

**6. The trap, named.** `RateWindow` is never set from `cmd/squaresphere/main.go` and
has no configuration field, so no window other than the 15-minute default can
reach the running server; a different one can only appear in tests, and does —
the login fixture uses one hour, which is where the "80 minutes" figure in
`4639ede` comes from. A reader who sees 80 minutes and greps for an hour-long
window will find nothing, exactly as happened twice today.

## Consequences

- **A locked-out client is refused without an authentication round trip**, so the
  lockout costs the mail server nothing; an attempt that never reached the mail
  server is released, so an outage neither counts toward a lockout nor causes one.
- **A counter that cannot be written fails open, on its own.** A counter-store
  outage does not take the sign-in page down with it, and a coarse-counter failure
  leaves the keyed verdict standing.
- **A shared address pays the coarse budget's headroom, not nothing.** Fifty
  failures in one window is generous for people and tight for a spray, and the
  budget is shared — the success refund is what keeps it from being spent by
  people who are already in.
- **Keying is per client address, so a distributed attempt is not throttled**;
  the key is only as trustworthy as the trusted-proxy configuration. That residual
  is the threat model's, and unchanged by this decision.

## Alternatives considered

- **No lockout at all.** Unlimited attempts make a weak password a mailbox, and
  the rate ceiling is the only defence that does not depend on the password's
  strength. Rejected, and not revisited since.
- **Keyed-only.** Cheap and obvious, and defeated by the spray it cannot see:
  guessing one password at a time across a hundred usernames never reaches any
  keyed threshold, so the only ceiling on an address's guesses would be the
  spray's patience. The coarse counter exists for that attack specifically, not
  for a hypothetical one.
- **Coarse counting every attempt — the shipped bug.** With the coarse counter
  charging for successes, the fifty-first correct sign-in from one address is
  refused a password it never read — hit in practice by a browser harness and
  misread as a broken harness — and would lock out a NAT of real users. Rejected
  in `41de3b6`: the success refund is not a
  leniency, it is the difference between a cap on failures and a cap on logins.
- **Revalidate the limiter per view or per request instead of at sign-in.**
  Refused: it puts counter state in front of requests that spend no guess, so a
  page's availability would depend on another client's failures and on a store
  read that has no verdict of its own. The wait belongs to the moment a
  credential is submitted, and to nowhere else.
- **Quote the rest of the window as the wait**, which is what the page used to
  say. Rejected in `4639ede` because it was false under the carry rule: the retry
  at that instant was refused again, which makes the form look broken. A wait
  that is not the moment of acceptance is worse than no wait, because it converts
  the lockout into a bug report.

## Follow-ups

| Item | Position |
| --- | --- |
| The window is not configurable | Deliberate for now: the accepted worst case above is only as good as the fact that nobody can silently raise it. Making it configurable means re-opening the acceptance, not adding a field |
| Move the shipped default to an hour, or to a sliding window | Not open. Either changes the worst case the operator accepted; treated as a new decision here first |
