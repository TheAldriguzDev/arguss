import { get, post, errorMessage } from "../api.js";

const button = document.querySelector("#logout");
const error = document.querySelector("#page-error");

button.addEventListener("click", async () => {
  error.textContent = "";
  button.disabled = true;

  const res = await post("/auth/logout");

  if (res.ok) {
    window.location.href = "/";
    return;
  }

  error.textContent = errorMessage(res);
  button.disabled = false;
});

// Promotions

const list = document.querySelector("#promotions");
const listStatus = document.querySelector("#promotions-status");
const result = document.querySelector("#result");
const message = document.querySelector("#redeem-message");
const details = document.querySelector("#detection");

// Mirrors ReviewThreshold in be/src/detection/scoring.go.
const REVIEW_THRESHOLD = 80;

// Human-readable names of the detection signals and reason codes.
const SIGNALS = {
  device_cookie_id: "Device cookie",
  local_storage_id: "Local storage",
  fingerprint_id: "Browser fingerprint",
  device_hash: "Device profile",
  shipping_address: "Shipping address",
  ip_address: "IP address",
  http_headers: "User agent and language",
  canonical_email_match: "Canonical email",
  email_handle_match: "Email handle",
  email_stem_match: "Email stem",
  email_token_match: "Email tokens",
  email_numeric_match: "Email numbers",
  email_handle_similarity: "Similar handle",
  email_stem_similarity: "Similar stem",
};
const BROWSER_SIGNALS = new Set([
  "device_cookie_id", "local_storage_id", "fingerprint_id", "device_hash",
  "shipping_address", "ip_address", "http_headers",
]);
const REASONS = {
  linked_account_previous_redemption: "Linked account already redeemed",
  indirectly_linked_account_previous_redemption: "Indirectly linked account already redeemed",
  email_linked_account_previous_redemption: "Email-linked account already redeemed",
  mixed_signal_linked_account_previous_redemption: "Mixed-signal linked account already redeemed",
  linked_account_previous_pending_review: "Linked account has a pending review",
  indirectly_linked_account_previous_pending_review: "Indirectly linked account has a pending review",
  email_linked_account_previous_pending_review: "Email-linked account has a pending review",
  mixed_signal_linked_account_previous_pending_review: "Mixed-signal linked account has a pending review",
  multiple_linked_accounts_previous_redemption: "Several correlated accounts redeemed",
  duplicate_redemption: "Duplicate redemption",
};
const LINKED_REASONS = new Set(Object.keys(REASONS).filter((code) => code !== "duplicate_redemption"));
const CORRELATIONS = { direct: "Direct", indirect: "Indirect", email: "Email" };
// Signal families of the weighted correlation model (be/src/detection/model.go).
const FAMILIES = {
  persistent_identifiers: "persistent IDs",
  device_fingerprint: "fingerprint",
  email: "email",
  network: "network",
  shipping_address: "address",
};

// Previous redemption of the same promotion by a correlated account, with
// the badge class. Mirrors the status weights in be/src/detection/scoring.go:
// a pending review is a previous suspicious attempt, not confirmed abuse.
const PREVIOUS_STATUS = {
  approved: { label: "Previously redeemed (approved)", kind: "bad" },
  pending_review: { label: "Previous attempt pending review", kind: "warn" },
  denied: { label: "Previous attempt denied", kind: "" },
  none: { label: "No previous redemption", kind: "" },
};

// Returns the shipping address, or undefined when the form is empty. An
// incomplete address is sent anyway, and rejected by the backend.
function shippingAddress() {
  const fields = Object.fromEntries(new FormData(document.querySelector("#address")));
  if (Object.values(fields).every((v) => v.trim() === "")) return undefined;
  return { ...fields, country: fields.country.trim().toUpperCase() };
}

// The address form has no submit button: pressing Enter must not reload the page.
document.querySelector("#address").addEventListener("submit", (event) => event.preventDefault());

// True while a redemption request is in progress.
let redeeming = false;

// Creates an element with an optional class and text. textContent keeps
// backend strings from being interpreted as HTML.
function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

// Turns a failed response into a message, asking to log in again on 401.
function failureMessage(res) {
  if (res.status === 401) return "Your session has expired. Please log in again.";
  return errorMessage(res);
}

// Shows the result banner: kind is "ok", "warn", "bad" or "" (neutral).
function showBanner(kind, title, text) {
  const icon = { ok: "✓", warn: "!", bad: "✕" }[kind] || "…";
  const body = el("div");
  body.append(el("strong", "", title));
  if (text) body.append(el("p", "", text));

  message.className = `banner ${kind}`;
  message.replaceChildren(el("span", "banner-icon", icon), body);
  result.hidden = false;
}

// Enables or disables every Redeem button.
function setRedeemDisabled(disabled) {
  list.querySelectorAll("button").forEach((b) => { b.disabled = disabled; });
}

// Builds the card of a promotion: code, description and Redeem button.
function renderPromotion(promotion) {
  const item = el("li", "promo");
  const redeemButton = el("button", "", "Redeem");
  redeemButton.addEventListener("click", () => redeem(promotion.code));

  item.append(el("span", "promo-code", promotion.code), el("p", "muted", promotion.description), redeemButton);
  return item;
}

// Loads and displays the active promotions.
async function loadPromotions() {
  const res = await get("/api/promotions");

  if (!res.ok || !Array.isArray(res.data)) {
    listStatus.textContent = failureMessage(res);
    listStatus.className = "error";
    return;
  }

  if (res.data.length === 0) {
    listStatus.textContent = "No promotions are available right now.";
    return;
  }

  listStatus.hidden = true;
  list.replaceChildren(...res.data.map(renderPromotion));
}

// Severity of a risk score: below the review threshold, at it, or maximal.
function severity(score) {
  if (score >= 100) return "bad";
  if (score >= REVIEW_THRESHOLD) return "warn";
  return "ok";
}

// Renders the matching signals as chips.
function signalChips(signals) {
  const chips = el("div", "chips");
  (signals || []).forEach((s) => chips.append(el("span", "chip", SIGNALS[s] || s)));
  return chips;
}

// Splits signals into browser identifiers and email signals.
function browserSignals(signals) {
  return (signals || []).filter((s) => BROWSER_SIGNALS.has(s));
}

// Labels one family of evidence (Browser, Graph, Email) in the table.
function familyBlock(label, ...content) {
  const block = el("div", "evidence");
  block.append(el("span", "family", label), ...content);
  return block;
}

// Formats the email similarity values, e.g. "handle 0.909 · stem 0.909".
function similarityText(evidence) {
  const parts = [];
  if (evidence.handleSimilarity != null) parts.push(`handle ${evidence.handleSimilarity}`);
  if (evidence.stemSimilarity != null) parts.push(`stem ${evidence.stemSimilarity}`);
  return parts.length ? `Similarity: ${parts.join(" · ")}` : "";
}

// Renders the email evidence: signals (optional), similarity values and
// the explanation of the strongest email evidence.
function emailEvidenceContent(evidence, withChips) {
  const content = [];
  if (withChips) content.push(signalChips(evidence.signals));
  const similarity = similarityText(evidence);
  if (similarity) content.push(el("div", "muted", similarity));
  content.push(el("div", "muted", `${evidence.explanation} (email score ${evidence.score})`));
  return content;
}

// Renders an account as email plus its short ID (full ID on hover).
function accountCell(email, id) {
  const cell = el("div", "account");
  const shortId = el("div", "mono", `ID ${id.slice(0, 8)}…`);
  shortId.title = id;
  cell.append(el("div", "", email || "Unknown account"), shortId);
  return cell;
}

// Names an account of a correlation path: the current account (first of
// every path) or the email of a linked account.
function pathLabel(id, path, emails) {
  if (id === path[0]) return "This account";
  return emails[id] || `${id.slice(0, 8)}…`;
}

// Formats a correlation path, e.g. "This account → a@… → b@…".
function pathText(path, emails) {
  return (path || []).map((id) => pathLabel(id, path, emails)).join(" → ");
}

// True when a path has a canonical email edge (mixed-signal path).
function isMixedPath(steps) {
  return (steps || []).some((step) => (step.matchingSignals || []).includes("canonical_email_match"));
}

// Describes the correlation of a linked account, e.g. "Indirect · depth 2 ·
// mixed-signal", "Direct · depth 1 + email", "Email · depth 1 (canonical,
// graph edge)" or "Email only (pairwise)".
function correlationText(type, depth, hasEmail, steps) {
  if (type === "email") return depth ? "Email · depth 1 (canonical, graph edge)" : "Email only (pairwise)";
  const mixed = type === "indirect" && isMixedPath(steps) ? " · mixed-signal" : "";
  return `${CORRELATIONS[type] || "Direct"} · depth ${depth || 1}${mixed}${hasEmail ? " + email" : ""}`;
}

// Renders the evidence of a linked account, one block per family: browser
// identifiers (direct), graph path (indirect: browser-only or mixed-signal)
// and email evidence (a canonical match at depth 1 is also a graph edge).
function evidenceCell(account, emails) {
  const box = el("div", "path");
  if (account.correlationType === "direct") {
    box.append(familyBlock("Browser", signalChips(browserSignals(account.matchingSignals))));
  } else if (account.correlationType === "indirect") {
    const label = isMixedPath(account.pathEvidence) ? "Mixed-signal graph" : "Graph";
    box.append(familyBlock(label, pathEvidence(account, account.pathEvidence, account.pathScore, emails)));
  }
  if (account.emailEvidence) {
    const label = account.correlationType === "email" && account.depth ? "Email (graph edge)" : "Email";
    box.append(familyBlock(label, ...emailEvidenceContent(account.emailEvidence, true)));
  }
  return box;
}

// Renders an indirect path: the accounts, then its steps.
function pathEvidence(account, steps, pathScore, emails) {
  const box = el("div", "path");
  box.append(el("div", "path-line", pathText(account.path, emails)), pathSteps(account, steps, pathScore, emails));
  return box;
}

// Renders one line per step of a path with its signals and edge strength,
// then the resulting indirect strength. The accounts of a step are in the
// path line and in the tooltip, so long emails are not repeated.
function pathSteps(account, steps, pathScore, emails) {
  const box = el("div", "path");
  (steps || []).forEach((step, i) => {
    const row = el("div", "path-step");
    row.title = `${pathLabel(step.fromAccountId, account.path, emails)} → ${pathLabel(step.toAccountId, account.path, emails)}`;
    row.append(el("span", "muted", `Step ${i + 1}`), signalChips(step.matchingSignals));
    if (step.score) row.append(el("span", "muted", `edge ${step.score}`));
    box.append(row);
  });
  if (pathScore) {
    box.append(el("div", "muted", `Indirect strength ${pathScore} / 100 (0.9^(depth − 1) × weakest edge)`));
  }
  return box;
}

// Rounds a model value for display, e.g. 97.0688 -> "97.07".
function num(value) {
  return Number((value || 0).toFixed(2)).toString();
}

// Explains the risk score: strongest contribution plus the multiplicity
// bonus of the other qualifying accounts, and the scoring policy.
function scoringText(scoring) {
  if (!scoring) return "";
  let text = ` Risk = strongest contribution ${num(scoring.baseRisk)}`;
  if (scoring.multiplicityBonus > 0) {
    text += ` + multiplicity bonus ${num(scoring.multiplicityBonus)} (${scoring.qualifyingAccounts} more account(s), effective count ${num(scoring.effectiveCount)})`;
    text += ` = ${num(scoring.finalRisk)}, capped at 100`;
  } else {
    text += ", no multiplicity bonus";
  }
  return `${text}. Policy ${scoring.policy}.`;
}

// Shows the risk score, its bar and its level. A duplicate redemption is
// denied by policy, independently of the score, so that is stated explicitly.
function renderScore(score, status, scoring) {
  const level = severity(score);
  const node = document.querySelector("#risk-score");
  node.className = `score ${level}`;
  node.firstChild.textContent = score;
  document.querySelector("#risk-bar").className = `meter-fill ${level}`;
  document.querySelector("#risk-bar").style.width = `${score}%`;
  let levelText = score >= REVIEW_THRESHOLD
    ? `High risk: at or above the review threshold (${REVIEW_THRESHOLD}).`
    : `Low risk: below the review threshold (${REVIEW_THRESHOLD}).`;
  levelText += scoringText(scoring);
  if (status === "denied") levelText += " The redemption was denied by the one-per-account rule, which does not depend on the score.";
  document.querySelector("#risk-level").textContent = levelText;
}

// Warns when the graph exploration or the direct candidate retrieval stopped
// at a limit: the list of correlated accounts may then be incomplete.
function truncationNote(exploration, observations) {
  const notes = [];
  if (exploration?.truncated) {
    notes.push(el("p", "muted note", `Graph exploration stopped at a limit (${exploration.truncatedBy}): this list may be incomplete.`));
  }
  if (observations?.truncated?.length) {
    notes.push(el("p", "muted note", `Candidate retrieval reached its row limit (${observations.truncated.join(", ")} matches; newest kept): this list may be incomplete.`));
  }
  return notes;
}

// Shows the correlation strength of an account (its strongest evidence),
// colored like the risk score, under its correlation type. It measures how
// likely the accounts are related, not promotion abuse.
function strengthCell(score) {
  return el("span", `strength ${severity(score || 0)}`, `Correlation ${score || 0} / 100`);
}

// Explains a correlation score with the weighted model: the families
// present (feature × weight), z and the direct score; for indirect accounts
// also the path score, and which of the two is kept (never their sum).
function modelText(correlation) {
  if (!correlation) return "";
  const terms = (correlation.families || []).filter((f) => f.feature > 0)
    .map((f) => `${FAMILIES[f.family] || f.family} ${num(f.feature)}×${num(f.weight)}`);
  let text = `Model: ${num(correlation.bias)}${terms.map((t) => ` + ${t}`).join("")} = z ${num(correlation.z)} → direct ${num(correlation.directScore)}`;
  if (correlation.indirectScore) text += ` · indirect ${num(correlation.indirectScore)}`;
  return `${text} · kept ${correlation.selected}`;
}

// Formats a status weight, e.g. "0.9".
function weightText(weight) {
  return Number(weight || 0).toString();
}

// Shows the previous redemption of the promotion by a correlated account and
// the promotion abuse risk it adds: correlation × status weight.
function previousRedemptionCell(account) {
  const status = PREVIOUS_STATUS[account.previousRedemptionStatus] || PREVIOUS_STATUS.none;
  const cell = el("div", "previous");
  cell.append(el("span", status.kind ? `badge ${status.kind}` : "badge", status.label));
  const contribution = account.riskContribution || 0;
  const formula = `${account.correlationScore || 0} × ${weightText(account.statusWeight)}`;
  cell.append(el("span", `strength ${severity(contribution)}`, `Risk contribution ${contribution} / 100`),
    el("div", "muted", `= correlation ${formula}`));
  return cell;
}

// Shows the correlated accounts, depth 1 (browser or canonical email), then
// indirect, then pairwise email-only, with their previous redemption of the
// promotion and the risk each one adds.
function renderLinked(linked, emails, exploration, observations) {
  const container = document.querySelector("#linked");
  if (linked.length === 0) {
    container.replaceChildren(el("p", "empty ok", "No correlated accounts found."), ...truncationNote(exploration, observations));
    return;
  }

  const headers = ["Account", "Correlation and risk", "Evidence"];
  const table = el("table", "linked-table");
  const head = el("tr");
  headers.forEach((h) => head.append(el("th", "", h)));
  table.append(head);

  for (const account of linked) {
    const row = el("tr");
    row.dataset.correlation = account.correlationType || "direct";
    const correlation = el("div");
    correlation.append(el("span", "correlation",
      correlationText(account.correlationType, account.depth, !!account.emailEvidence, account.pathEvidence)),
    strengthCell(account.correlationScore), el("div", "muted", modelText(account.correlation)), previousRedemptionCell(account));
    [accountCell(account.email, account.accountId), correlation, evidenceCell(account, emails)].forEach((content, i) => {
      const cell = el("td");
      cell.dataset.label = headers[i]; // shown as a label on narrow screens
      cell.append(content);
      row.append(cell);
    });
    table.append(row);
  }

  const wrap = el("div", "table-wrap");
  wrap.append(table);
  container.replaceChildren(wrap, ...truncationNote(exploration, observations));
}

// Shows the reasons that raised the risk or denied the redemption.
function renderReasons(reasons, emails) {
  const container = document.querySelector("#reasons");
  if (reasons.length === 0) {
    container.replaceChildren(el("p", "empty ok", "No promotion abuse detected."));
    return;
  }

  const items = el("ul", "reasons");
  for (const reason of reasons) {
    const indirect = reason.path?.length > 0;
    const linkedReason = LINKED_REASONS.has(reason.code);
    const item = el("li", linkedReason ? "reason warn" : "reason");
    const header = el("div", "chips");
    header.append(el("span", linkedReason ? "badge warn" : "badge bad", REASONS[reason.code] || reason.code), el("span", "mono", reason.code));
    item.append(header, el("p", "", reason.description));
    if (reason.scoring) item.append(el("p", "muted", scoringText(reason.scoring).trim()));

    if (reason.matchedAccountId) {
      const facts = el("dl");
      facts.append(el("dt", "", "Matched account"), el("dd"));
      facts.lastChild.append(accountCell(emails[reason.matchedAccountId], reason.matchedAccountId));
      if (indirect) {
        facts.append(el("dt", "", "Correlation"), el("dd", "", correlationText("indirect", reason.depth, false, reason.pathEvidence)));
        facts.append(el("dt", "", "Correlation path"), el("dd", "path-line", pathText(reason.path, emails)));
      }
      if (reason.matchingSignals?.length) {
        facts.append(el("dt", "", "Matching signals"), el("dd"));
        facts.lastChild.append(signalChips(reason.matchingSignals));
      }
      if (reason.emailEvidence) {
        facts.append(el("dt", "", "Email evidence"), el("dd"));
        facts.lastChild.append(...emailEvidenceContent(reason.emailEvidence, !reason.matchingSignals?.length));
      }
      if (reason.score) facts.append(el("dt", "", "Correlation strength"), el("dd", "", `${reason.score} / 100`));
      if (reason.previousRedemptionStatus) {
        const status = PREVIOUS_STATUS[reason.previousRedemptionStatus] || PREVIOUS_STATUS.none;
        facts.append(el("dt", "", "Previous redemption"), el("dd"));
        facts.lastChild.append(el("span", status.kind ? `badge ${status.kind}` : "badge", status.label));
        facts.append(el("dt", "", "Status weight"), el("dd", "", weightText(reason.statusWeight)));
        facts.append(el("dt", "", "Risk contribution"),
          el("dd", "", `${reason.riskContribution || 0} / 100 (= ${reason.score || 0} × ${weightText(reason.statusWeight)})`));
      }
      item.append(facts);
      // Evidence of each step of an indirect path (kept outside the facts, so
      // only the signals shared directly with this account appear there).
      if (indirect) item.append(pathSteps({ path: reason.path }, reason.pathEvidence, reason.pathScore, emails));
      if (reason.previousRedemptionStatus === "pending_review") {
        item.append(el("p", "muted note", "The linked account's earlier attempt was sent to manual review. It counts as a previous suspicious attempt (weight 0.9), not as confirmed abuse; its own risk score is never reused."));
      }
    }
    items.append(item);
  }
  container.replaceChildren(items);
}

// Shows the current account's email analysis: disposable flag, extracted
// features and candidate retrieval. Disposable email is an account-level
// flag: it never links accounts nor raises the risk score.
function renderEmail(email) {
  const container = document.querySelector("#email");
  const retrieval = email?.retrieval || {};
  if (!email?.features) {
    container.replaceChildren(el("p", "empty", "No email features stored for this account: email correlation was skipped."));
    return;
  }

  const f = email.features;
  const flag = el("span", f.isDisposable ? "badge warn" : "badge", f.isDisposable ? "Disposable email provider" : "Not a known disposable provider");
  const facts = el("dl", "facts");
  const rows = [
    ["Canonical email", f.canonicalEmail],
    ["Handle", f.handle],
    ["Normalized handle", f.normalizedHandle || "—"],
    ["Alphabetic stem", f.alphabeticStem || "—"],
    ["Tokens", (f.alphabeticTokens || []).join(", ") || "—"],
    ["Numbers", (f.numericTokens || []).join(", ") || "—"],
    ["Token key", f.tokenKey || "—"],
  ];
  rows.forEach(([label, value]) => facts.append(el("dt", "", label), el("dd", "mono-value", value)));

  let summary = `${retrieval.candidates} candidate account(s) retrieved by email, ${retrieval.linked} linked (${retrieval.elapsedMs} ms).`;
  if (retrieval.truncated) summary += ` Retrieval stopped at ${retrieval.limit} weaker candidates: the list may be incomplete.`;
  container.replaceChildren(flag, facts, el("p", "muted note", summary));
}

// Shows the detection details returned in development mode.
function renderDetection(detection, status) {
  if (!detection) {
    details.hidden = true;
    return;
  }

  const linked = detection.potentialLinkedAccounts || [];
  const reasons = detection.reasons || [];
  const emails = Object.fromEntries(linked.map((a) => [a.accountId, a.email]));

  renderScore(detection.riskScore, status, detection.scoring);
  renderLinked(linked, emails, detection.exploration, detection.observations);
  renderEmail(detection.email);
  renderReasons(reasons, emails);
  details.hidden = false;
}

// Shows the banner matching the redemption status.
function renderOutcome({ status, detection }) {
  const linked = detection?.potentialLinkedAccounts?.length || 0;
  const reasons = detection?.reasons?.length || 0;

  if (status === "approved" && reasons > 0) {
    showBanner("ok", "Promotion redeemed", "Promotion successfully redeemed. A correlated account already redeemed this promotion or has an attempt pending review, but the risk it adds stays below the review threshold.");
  } else if (status === "approved" && linked > 0) {
    showBanner("ok", "No promotion abuse detected", "Promotion successfully redeemed. Correlated accounts were found, but none of them has an approved or pending redemption of this promotion.");
  } else if (status === "approved") {
    showBanner("ok", "No suspicious activity found", "Promotion successfully redeemed.");
  } else if (status === "pending_review") {
    showBanner("warn", "Possible promotion abuse", "Your redemption is pending review.");
  } else if (status === "denied") {
    showBanner("bad", "Redemption denied", "Promotion redemption denied.");
  } else {
    showBanner("bad", "Unexpected response", "Something went wrong. Please try again.");
  }
  renderDetection(detection, status);
}

// Redeems a promotion. Buttons stay disabled until the request completes,
// preventing accidental duplicate submissions.
async function redeem(code) {
  if (redeeming) return;
  redeeming = true;
  setRedeemDisabled(true);
  showBanner("", "Redeeming…", `Checking ${code}.`);
  details.hidden = true;

  const res = await post("/api/redeem", { code, address: shippingAddress() });

  if (res.ok) renderOutcome(res.data);
  else showBanner("bad", "Redemption failed", failureMessage(res));

  result.scrollIntoView({ behavior: "smooth", block: "start" });
  redeeming = false;
  setRedeemDisabled(false);
}

loadPromotions();
