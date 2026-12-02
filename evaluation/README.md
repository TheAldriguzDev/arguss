# Argus evaluation
The evaluation consists in analyzing the results, compare different detection strategies and compute:
- True positive rate.
- False positive rate.
- Precision e recall.
- Latency overhead.
- Performance delle baseline.
## Evaluations
- [`baseline_v1/`](baseline_v1/README.md): persistent cookie and local storage identifiers.
- [`graph_correlation/`](graph_correlation/README.md): browser identifier graph (depth 2).
- [`email_correlation/`](email_correlation/README.md): email normalization, similarity and disposable detection.
- [`multisignal_graph/`](multisignal_graph/README.md): previous pending reviews as evidence and canonical email graph edges (mixed-signal paths).
- [`integration_review/`](integration_review/TECHNICAL_REPORT.md): review of the fingerprinting integration (Giovanni's merge, `702c8b1`).
- [`integration_validation/`](integration_validation/README.md): fixes and validation of the fingerprinting integration (fingerprint validation and versions, device hash requirements, client IP attribution, address validation, bounded retrieval), scenarios A–M and regression.
- [`final_scoring/`](final_scoring/README.md): final scoring function (weighted logistic pairwise model over signal families, unified graph path scoring, account multiplicity), demo scenarios A–H.
- [`final_ui/`](final_ui/README.md): redesigned honeypage result (decision, risk score, primary reason, score breakdown, collapsible correlated accounts with graph paths, technical details), validated on 9 demo scenarios.
