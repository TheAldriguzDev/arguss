# Arguss: backend strategies

Research shortlist · 11 November 2026 · [System design](../docs/system_design.md)

Start with simple rules and several signal families. Approve clear, low-risk claims quickly; run deeper checks on pending claims. Priorities below are proposals, not measured results.

## Detection techniques

| Category | Start with | Optional experiments |
| --- | --- | --- |
| **Browser** | First-party cookie, headers/Client Hints, locale, time zone, screen/touch, CPU/memory hints | Canvas, WebGL, fonts, Web Audio, math/codecs/features, GPU timing, cross-browser matching |
| **Network** | IP, recent account counts, ASN | Prefix patterns, approximate location, VPN/Tor/hosting/residential-proxy reputation, JA3/JA4, HTTP/2–3 characteristics |
| **Account** | Verified email reuse, provider-specific aliases | Disposable-domain/MX checks, verified phone, phone type/reassignment, payment fingerprints, delivery/billing reuse, external login IDs |
| **Promotion history** | Previous claims/redemptions, signup-to-claim time, account age, short/long-window account counts | Repeated beneficiaries, referral cycles, reward concentration, abandonment after benefits |
| **Automation / behavior** | Completion time, navigation/focus, paste/autofill counts | WebDriver/headless indicators, inconsistent browser attributes, pointer/typing patterns |
| **Account matching** | Exact shared identifiers and fingerprint components | Fuzzy similarity, rarity-weighted matches, shared neighbors, coordinated bursts and graph patterns |

Keep individual fingerprint components for comparison. Measure missing signals, stability, collisions and collection cost. Later activity can inform later decisions, not earlier assessments.

## Models to compare

| Priority | Options |
| --- | --- |
| **First version** | Rules and weighted risk score |
| **First ML baseline** | Logistic regression |
| **Main supervised comparison** | CatBoost, XGBoost or LightGBM |
| **Account matching experiment** | Pairwise classifier or probabilistic record linkage |
| **Optional offline experiments** | Isolation Forest, LOF, one-class SVM; DBSCAN/HDBSCAN; TabPFN |
| **Later, if justified** | Dense-subgraph methods, CARE-GNN, sequence models, autoencoders and embeddings |
| **Optional reviewer aid** | LLM-generated summaries grounded in recorded evidence |

Train only with independent labels. Separate account-link labels from abusive-claim labels. Use counts/categories/comparisons rather than numeric hashes or memorized account IDs. Treat initial scores as rankings; probabilities require calibration.

References: [CatBoost](https://catboost.ai/docs/en/features/categorical-features), [XGBoost](https://xgboost.readthedocs.io/en/latest/parameter.html), [LightGBM](https://papers.nips.cc/paper/2017/hash/6449f44a102fde848669bdd9eb6b76fa-Abstract.html), [anomaly detection](https://scikit-learn.org/stable/modules/outlier_detection.html), [HDBSCAN](https://scikit-learn.org/stable/modules/generated/sklearn.cluster.HDBSCAN.html), [TabPFN](https://www.nature.com/articles/s41586-024-08328-6), [FRAUDAR](https://www.kdd.org/kdd2016/papers/files/rfp0110-hooiA.pdf), [CARE-GNN](https://arxiv.org/abs/2008.08692).

## Tools and supporting controls

- **Browser baseline:** [FingerprintJS](https://github.com/fingerprintjs/fingerprintjs); automation experiments: [BotD](https://github.com/fingerprintjs/BotD).
- **Optional enrichment:** [MaxMind](https://support.maxmind.com/knowledge-base/articles/anonymizer-and-proxy-data-maxmind), [Twilio](https://www.twilio.com/docs/lookup/v2-api), [Stripe fingerprints](https://docs.stripe.com/api/setup_intents/object?api-version=2024-10-28.acacia).
- **Optional commercial comparison:** [Fingerprint](https://fingerprint.com/products/smart-signals/), [SEON](https://docs.seon.io/getting-started/device-intelligence). Benchmark cost, coverage, false positives and latency ourselves.
- **Linkage research:** [Splink](https://moj-analytical-services.github.io/splink/index.html), [FP-STALKER](https://ieeexplore.ieee.org/document/8418634/); transport signals: [JA3/JA4](https://developers.cloudflare.com/bots/additional-configurations/ja3-ja4-fingerprint/).
- **Controls:** verified contacts, rate limits, pending checks, owner review, coupon expiry, single-use redemption, cooldowns and campaign budgets. Optional [Turnstile](https://developers.cloudflare.com/turnstile/get-started/server-side-validation/) requires backend validation.

## Limits to remember

- Shared devices/IPs, VPNs, aliases and automation do not prove abuse. Fingerprints and client data are spoofable; missing values are not matches.
- Verification proves control, not one person. Normalize email per provider; passkeys are not universal device IDs. Challenges do not prevent manual repeat claims.
- No dependable web access to MAC/IMEI/serial numbers; no guaranteed WebRTC VPN bypass. Skip cookie resurrection, invasive probes and raw keystroke/clipboard collection.
- Keep collection disclosed, minimal and access-controlled. Strong evasion may leave no detectable links.

## Evaluation checklist

Compare IP-only, cookie-only, exact fingerprint, contact/business rules and combined signals; add one model only after these baselines. Remove signal families individually to measure added value.

Test aliases, private browsing/storage resets, changed IP/browser/device, spoofing, bots, slow abuse, referral rings and duplicate/concurrent requests. Include legitimate shared-device/NAT users, privacy browsers, accessibility/autofill and missing JavaScript.

Use independent participant/claim labels, time/group holdouts and decision-time data. Report precision, recall, false positives, linkage errors, verification/abandonment rates, signal coverage, quick-response time and total pending time. Keep suspected, rejected and confirmed abuse separate. [Evaluation reference](https://fraud-detection-handbook.github.io/fraud-detection-handbook/Chapter_5_ModelValidationAndSelection/ValidationStrategies.html).
