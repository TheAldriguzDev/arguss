# Signal Collection Strategy

## 1. Persistent Browser Identification
On the first visit, generate a random browser identifier and store it in a persistent first-party cookie (`argus-device-id`). A separate local storage identifier can provide an additional storage-based signal.

- Identifiers are independent of the authentication session and are not removed during logout.
- Identifiers are associated with the account at signup and recorded at each redemption attempt.
- A matching identifier across different accounts provides strong evidence of browser reuse.

**Limitations:** identifiers can be deleted or modified and are not shared across different browser profiles. Deliberately deleted identifiers should not be automatically restored.

## 2. Browser Fingerprinting

Use the open-source version of [FingerprintJS](https://github.com/fingerprintjs/fingerprintjs) to collect browser and device characteristics.

Store:

- `visitorId`: identifier computed by FingerprintJS.
- Selected fingerprint components for individual similarity comparisons.
- FingerprintJS version.

Comparing individual components allows us to detect partial similarities even when the overall fingerprint changes and to explain the resulting risk assessment.

**Limitations:** fingerprints may change across browsers, browser updates, or device configurations. Client-side signals can also be manipulated.

## 3. Network Fingerprinting

Collect network and HTTP information directly from the backend:

- IP address.
- User-Agent.
- Accept-Language.
- Client Hints, when available.

These signals provide supporting evidence and should not independently determine whether two accounts are related.

**Optional extension — TLS fingerprinting:** use JA4 to characterize the client's TLS implementation. This requires access to the TLS handshake at the TLS termination layer.

## 4. Account Signals

Compare information already associated with registered accounts:

- First and last names.
- Phone number, when available.
- Email address.
- Account creation timestamp.

Use exact and approximate matching where appropriate. Similar account information strengthens an existing correlation but may also occur among legitimate users.

## 5. Email Analysis

### Email Normalization

Apply provider-specific normalization rules to detect addresses potentially associated with the same mailbox.

For example, Gmail supports dot variations and plus addressing:

- `john.smith@gmail.com`
- `johnsmith@gmail.com`
- `johnsmith+shopping@gmail.com`

These addresses normalize to `johnsmith@gmail.com`.

Keep the authentication email separate from its normalized representation. Do not apply provider-specific transformations to unsupported domains.

### Email Provider Risk

Identify disposable email providers using an existing domain list, such as [disposable-email-domains](https://github.com/disposable-email-domains/disposable-email-domains).

Disposable addresses contribute to the risk score, especially when combined with similarities to previously observed accounts.

The use of a disposable email provider alone does not establish abuse.

## 6. Shipping Address Analysis

When shipping information is available, normalize addresses before comparing them:

- Capitalization, whitespace, and punctuation.
- Street abbreviations.
- Postal codes and country.
- House and apartment numbers.

Use fuzzy matching to identify minor variations and spelling differences while preserving meaningful address components.

A matching shipping address provides additional correlation evidence, although multiple legitimate customers may share an address.

**Optional:** applicable to physical product purchases, but not required for the digital promotion redemption MVP.

## 7. Password Reuse — Research Only

Password reuse across accounts may represent a correlation signal. However, storing comparable password-derived identifiers introduces additional security risks and undermines the isolation provided by individually salted password hashes.

Evaluate this hypothesis only using synthetic accounts and credentials in a controlled experiment.

Production authentication passwords remain protected by the existing bcrypt implementation.

## 8. Redemption History

Analyze the temporal and historical relationship between accounts and redemption attempts:

- Previous successful redemptions of the same promotion.
- Time between account creation and redemption.
- Time between related redemption attempts.
- Number of related accounts attempting to redeem the same promotion.

These signals provide behavioral context and help distinguish device reuse from potential promotion abuse.

## General Principles

- Combine complementary signals rather than relying on a single identifier.
- Distinguish missing signals from mismatching signals.
- Avoid counting correlated signals as independent evidence.
- Collect only necessary information, with defined retention and access controls.
- Provide explanations for each risk assessment.


# TODO IF WE HAVE TIME:
Supercookies like Favicon cache or ETag 