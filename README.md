# Argus
Argus aims to detect **promotion abuse**, or rather scenarios in which users create multiple accounts to repeatedly redeem promotional offers intended for new customers, causing financial losses to the company providing the product or service.

An important distinction can be made between two types of products:
- **Physical products:** require shipping, which generally provides a time window during which the company can verify the legitimacy of a transaction before fulfilling the order.
- **Digital products or services:** are typically expected to be delivered immediately, leaving limited time for manual fraud verification before fulfillment.

Our idea is to introduce a risk assessment mechanism into the fulfillment process for digital products and services. If a transaction is flagged as suspicious, its fulfillment can be temporarily suspended until a human reviewer determines whether the transaction is legitimate.

Therefore, a fundamental property of Argus is **explainability**: the system must not only identify potentially suspicious transactions but also provide the reasons behind its assessment, allowing human reviewers to make informed decisions.

## Threat Model

### Attacker's Objective
The attacker aims to redeem a promotional offer multiple times by creating different accounts, circumventing restrictions intended to limit redemption to a single customer.

### Attacker's Capabilities
In our initial threat model, we assume that the attacker operates from the **same physical device** but can modify several attributes of their browsing environment, including:
- IP address.
- Cookies.
- Local storage values.
- Browser and browser profile.
- Browsing mode (regular or private browsing).

### Detection Objective
Argus attempts to correlate different accounts by combining multiple signals associated with their devices, browsers, network environments, and client-side storage.

Rather than relying on a single identifier, the system assesses the likelihood that a redemption attempt is related to previous promotional redemptions.

For each redemption attempt, Argus returns:
- A **risk score**, representing the estimated risk of promotion abuse.
- A set of **explanations**, describing the signals that contributed to the risk assessment.

It is important to distinguish device identification from user identification: multiple legitimate users may share the same physical device. Consequently, a correlation between accounts represents evidence of potential abuse rather than definitive proof of malicious activity.

### Scope
The initial implementation focuses on **same-device multi-account abuse detection**.

Although coupon redemption is used as the primary demonstration scenario, Argus could potentially be integrated into other workflows, such as:
- Account registration and authentication.
- Physical and digital product purchases.
- Free trial activation.
- Referral reward redemption.

### Future Work
Future versions of Argus may extend the threat model to consider attackers operating across multiple physical devices.


## System Architecture
Argus is organized into three main components:
- **Frontend:** a demonstration website that simulates a promotional redemption workflow and collects browser-side signals.
- **Backend:** a Go application responsible for exposing REST APIs, managing authentication, interacting with the database, and orchestrating the risk assessment process.
- **Database:** a PostgreSQL database hosted on Supabase, responsible for storing accounts, collected signals, redemption attempts, and risk assessments.

### Detection Engine
The detection engine is implemented as an independent Go package within the backend.

Its responsibilities include:
- Comparing signals associated with different redemption attempts.
- Identifying potential correlations between accounts.
- Computing a risk score.
- Providing explanations for the resulting assessment.

The detection engine is designed to be independent of the HTTP and persistence layers. It receives the information required for its analysis and returns a risk assessment.

The initial implementation will use rule-based detection and similarity metrics. This modular architecture allows future versions to introduce machine learning models or an external detection service without substantially modifying the application backend.

## Signals
It's possible to identify four families of signals:
- Storage signals: Cookies / Local Storage
- Browser signals: User Agent / Language / Browser properties (fingerprintJS)
- Device  signals: Screen, CPU, Memory, GPU
- Network signals: IP Addr, TLS Fingerprint

For each signal we need to reason on the following properties:
- Distinctiveness: quanto distingue dispositivi differenti.
- Stability: quanto rimane stabile tra sessioni differenti.
- Robustness: quanto resiste alle modifiche previste dal threat model.
- Collection cost: quanto costa raccoglierlo.

Separating the detection engine from the backend allows us to change the algorithm without modifying the application logic of the backend. Thus, we may evolve the detection engine as:
1. Rule-based detection: Weighted similarity, deterministic scoring, explicit explanations.
2. Machine learning: Logistic regression, Random Forest, XGBoost.
3. Deep learning: Siamese networks, learned fingerprint similarity, account embeddings.