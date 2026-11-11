# Arguss: simple system design

Brainstorm · [Project scope](cs487_project_overview.pdf) · [Detection research](backend_strategies.md)

## Three parts, one backend

```mermaid
flowchart LR
    C[Signup and coupon page] <-->|Signup, signals, coupon status| B[Backend]
    O[Owner dashboard] <-->|Statistics and reviews| B
    B <--> D[(Database)]
```

| Part | What it does |
| --- | --- |
| **Customer page** | A small HTML/CSS/JavaScript page we control: signup, basic account functionality and a coupon card. Sends browser observations to the backend. |
| **Backend** | Manages accounts and coupons, runs quick and background checks, and supplies dashboard data. |
| **Owner dashboard** | Shows activity, explains suspicious claims and lets the owner review them. |

Start with one demo website and one promotion. The backend handles the merchant's coupon logic directly. Background checks use the same backend code and database; no separate merchant adapter, message broker or fraud service is needed yet.

## How a coupon claim works

1. **Sign up and claim.** Verify email and collect browser observations, basic interaction timings and server-observed request information. Associate them with the account through its session.
2. **Run quick checks.** Check previous claims, recent activity and inexpensive account/browser matches. Approve clear, low-risk claims immediately; keep uncertain claims pending; reject clear policy violations.
3. **Check pending claims in the background.** Compare related accounts and fingerprints, run any heavier analysis, then approve, reject or request verification/owner review.
4. **Update the coupon card.** The page periodically asks for status. While pending, show “Your coupon is being verified” and an expected wait. The account stays usable; only coupon benefits are unavailable.
5. **Activate and redeem once.** Before approval, recheck eligibility and save the grant in one database transaction. The backend checks approval, ownership, expiry and unused status at redemption. Retries or simultaneous requests must not issue or redeem twice.

Store pending work in the database so checks can resume after a restart. Set a maximum automatic-check time; failed or overdue checks move to verification/review with a visible status, rather than being treated as fraud. Missing browser signals mean less evidence, not automatic approval or rejection.

## Data and dashboard

Keep accounts/sessions, observations, claims and coupon status, plus decision reasons, timestamps and review outcomes. Record pending attempts separately from successful grants. Preserve enough decision history to evaluate what was known at the time.

The dashboard needs only:

- **Activity:** claims, quick approvals, pending checks, rejections and redemptions.
- **Cases:** reasons, related accounts and owner labels: abuse, legitimate or uncertain.
- **Performance:** response/check times, overdue claims, errors and abandonment while waiting.
- **Evaluation:** precision, recall and false positives where independent ground truth exists.

Protect owner access and keep coupon decisions server-side. Browser attributes are untrusted clues; shared devices/IPs do not prove a shared person. Rejections and suspected cases must not be reported as confirmed scammers.

## First version

Build the complete flow using simple rules and stored observations. Add fuzzy matching, external lookups or one ML model only when evaluation shows a benefit. A separate graph database, general multi-merchant API and automated training pipeline can wait.

Before building, agree on who is eligible for one coupon, legitimate sharing cases, maximum waiting time and acceptable false positives. For the controlled study, use one benefit per participant per promotion; keep true participant IDs outside the detector.
