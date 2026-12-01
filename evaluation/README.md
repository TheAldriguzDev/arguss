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
