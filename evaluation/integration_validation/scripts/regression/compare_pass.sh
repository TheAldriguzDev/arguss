#!/bin/sh
# Builds the CSVs of one regression pass with the ORIGINAL builders, compares
# them with the last pre-integration reruns (multisignal_graph, 2026-12-01)
# and classifies every changed decision or score.
# Usage (from evaluation/): sh integration_validation/scripts/regression/compare_pass.sh <pass dir> <out dir>
# The pass dir holds v1/, graph/, email/, multisignal/ with one results-<RUN>.json each.
set -e
IN=$1; OUT=$2
S=integration_validation/scripts
MS=multisignal_graph
mkdir -p "$OUT/v1" "$OUT/graph" "$OUT/email" "$OUT/multisignal"
run() { basename "$1"/results-*.json .json | sed 's/results-//'; }

# The V1/graph builders pass DATABASE_URL to psql: a placeholder plus the
# sanitized psql shim keep the real URL out of argv and output.
SHIM="$PWD/$MS/scripts/shim"
R=$(run "$IN/v1"); PATH="$SHIM:$PATH" DATABASE_URL=placeholder node baseline_v1/scripts/build_results_csv.mjs "$IN/v1/results-$R.json" > "$OUT/v1/results.csv"
R=$(run "$IN/graph"); PATH="$SHIM:$PATH" DATABASE_URL=placeholder node email_correlation/scripts/regression/graph/build_results_csv.mjs "$IN/graph/results-$R.json" > "$OUT/graph/results.csv"
R=$(run "$IN/email"); node $S/safe_psql.mjs -q -At -v run=$R -f email_correlation/scripts/export_results.sql > "$IN/email/db-$R.json"
node email_correlation/scripts/build_results_csv.mjs "$IN/email/results-$R.json" "$IN/email/db-$R.json" > "$OUT/email/results.csv"
R=$(run "$IN/multisignal"); node $S/safe_psql.mjs -q -At -v run=$R -f $MS/scripts/export_results.sql > "$IN/multisignal/db-$R.json"
node $MS/scripts/build_results_csv.mjs "$IN/multisignal/results-$R.json" "$IN/multisignal/db-$R.json" > "$OUT/multisignal/results.csv"

C="node $MS/scripts/compare_regression.mjs"
$C $MS/regression/v1/results.csv "$OUT/v1/results.csv" scenario,account,attempt \
  expected_status,observed_status,expected_risk_score,observed_risk_score,expected_linked,observed_linked,expected_reasons,observed_reasons,ui_badges_consistent,api_matches_db,ui_matches_db,functional_result,detection_result > "$OUT/v1/comparison.txt" || true
$C $MS/regression/graph/results.csv "$OUT/graph/results.csv" scenario,account,attempt \
  expected_status,observed_status,expected_risk_score,observed_risk_score,expected_linked,observed_linked,expected_path_evidence,observed_path_evidence,expected_reasons,observed_reasons,api_matches_db,ui_matches_db,functional_result > "$OUT/graph/comparison.txt" || true
$C $MS/regression/email/results.csv "$OUT/email/results.csv" scenario,account,attempt \
  expected_status,observed_status,expected_risk_score,observed_risk_score,expected_email_evidence,observed_linked,observed_reasons,is_disposable,email_linked,email_truncated,graph_queries,http_status,requests_sent,api_matches_db,ui_matches_db,functional_result > "$OUT/email/comparison.txt" || true
$C $MS/results.csv "$OUT/multisignal/results.csv" scenario,attempt \
  expected_status,expected_score,api_status,api_score,db_status,db_score,ui_score,api_matches_db,ui_matches_db,requests,linked,reasons,graph_queries,expectation_met > "$OUT/multisignal/comparison.txt" || true

K="node $S/classify_regression.mjs"
$K $MS/regression/v1/raw/e2e-results-202612011624.json "$IN/v1/results-$(run "$IN/v1").json" > "$OUT/v1/classification.txt"
$K $MS/regression/graph/raw/e2e-results-202612011622.json "$IN/graph/results-$(run "$IN/graph").json" > "$OUT/graph/classification.txt"
$K $MS/regression/email/raw/e2e-results-202612011625.json "$IN/email/results-$(run "$IN/email").json" > "$OUT/email/classification.txt"
$K $MS/raw/e2e-results-202612011623.json "$IN/multisignal/results-$(run "$IN/multisignal").json" > "$OUT/multisignal/classification.txt"
for d in v1 graph email multisignal; do
  echo "== $d: $(tail -1 "$OUT/$d/comparison.txt") | $(tail -1 "$OUT/$d/classification.txt")"
done
