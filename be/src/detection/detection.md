# Argus detection engine
The argus detection pipeline is the following:

```mermaid
flowchart TD
    A["<b>Honeypage</b><br/>User clicks Redeem"]
    B["<b>EnableJWT()</b><br/>Retrieve account ID"]
    C["<b>EnableBrowserIdentification()</b><br/>Retrieve cookie ID and local storage ID"]
    D["<b>Redemption handler</b><br/>Retrieve promotion and relevant historical data"]
    E["<b>Detection Engine</b><br/>1. Find potentially related accounts<br/>2. Check previous successful redemptions<br/>3. Compute risk score<br/>4. Generate explanations"]
    F["<b>Save redemption in Supabase</b><br/>Observation + score + reasons + decision"]
    G["Approved"]
    H["Manual review"]

    A -->|POST /api/redeem| B
    B --> C
    C --> D
    D --> E
    E --> F
    F --> G
    F --> H

    style E stroke:#8b5cf6,stroke-width:2px
    style G fill:#14281d,stroke:#22c55e,color:#ffffff
    style H fill:#302211,stroke:#f59e0b,color:#ffffff
```

## Version 1 - Persistent cookie / local storage values
- Both IDs (Cookie and Local) match: strong correlation
- Only one ID matches: possible correlation
- No match: Cannot say anything

Implemented in `correlation.go`, `scoring.go` and `detector.go`: a linked
account that already redeemed the same promotion scores 100 (both IDs) or 80
(one ID); the final score is the maximum per account. See `be/README.md`.

## Version 2 - Weighted signals
Adds FingerprintJS (visitor ID and device profile), network signals (IP,
User-Agent and Accept-Language) and the shipping address. A linked account that
already redeemed the same promotion scores the sum of the weights of the
signals it shares, capped at 100; IP and headers only strengthen accounts
linked by another signal. Weights and examples in `be/README.md`.
