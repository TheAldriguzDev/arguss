# Regression of the earlier experiments (integration validation)

Two passes of the four earlier drivers against the fixed backend. Analysis:
[`../TECHNICAL_REPORT.md`](../TECHNICAL_REPORT.md#13-regression-testing).

| Pass | Drivers | Runs |
|---|---|---|
| `no_fingerprint/` | `../scripts/regression/*_no_fingerprint.mjs` (copies; only change: Chrome cannot resolve `cdn.jsdelivr.net`) | V1 `202612012220`, graph `202612012222`, email `202612012224`, multi-signal `202612012227` |
| `fingerprint/` | original drivers, unchanged | V1 `202612012229`, graph `202612012231`, email `202612012233`, multi-signal `202612012237` |

Per driver: `results.csv` (original builders), `comparison.txt`
(`compare_regression.mjs` against `../../multisignal_graph/regression/*` and
`../../multisignal_graph/results.csv`), `classification.txt`
(`classify_regression.mjs`: every changed decision or score and its cause),
`ui-signal-check.txt` (V1 and graph: honeypage chips vs API with every label),
`raw/` (driver output, DB exports, multi-signal verification). Screenshots: all
for `no_fingerprint/`; four representative, downscaled ones for
`fingerprint/screenshots/` (the full set was ~550 MB).

Reproduce (backend and frontend running, from `evaluation/`):

```sh
S=integration_validation/scripts
node $S/regression/e2e_v1_no_fingerprint.mjs /tmp/nofp/v1 ABCDEFG      # likewise graph (ABCDE), email, multisignal
node baseline_v1/scripts/e2e.mjs /tmp/fp/v1 ABCDEFG                     # original drivers for the enabled pass
sh $S/regression/compare_pass.sh /tmp/nofp integration_validation/regression/no_fingerprint
node $S/check_ui_signals.mjs /tmp/nofp/v1/results-<RUN>.json
```
