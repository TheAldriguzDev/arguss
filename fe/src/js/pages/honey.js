import { get, post, errorMessage, sentFingerprint } from "../api.js";
import { getLocalId } from "../signals/storage.js";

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
// Correlated accounts listed before the "Show more" toggle.
const VISIBLE_ACCOUNTS = 10;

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
// Signal families of the weighted correlation model (be/src/detection/model.go),
// in display order. Email signals all belong to the email family.
const FAMILIES = {
  persistent_identifiers: "Persistent identifiers",
  device_fingerprint: "Device fingerprint",
  email: "Email",
  shipping_address: "Shipping address",
  network: "Network",
};
const SIGNAL_FAMILY = {
  device_cookie_id: "persistent_identifiers",
  local_storage_id: "persistent_identifiers",
  fingerprint_id: "device_fingerprint",
  device_hash: "device_fingerprint",
  shipping_address: "shipping_address",
  ip_address: "network",
  http_headers: "network",
};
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
const CORRELATIONS = { direct: "Direct", indirect: "Indirect (graph)", email: "Email" };

// Redemption decisions: banner color, title and text.
const DECISIONS = {
  approved: { kind: "ok", title: "Approved", text: "The promotion was redeemed." },
  pending_review: { kind: "warn", title: "Pending review", text: "Possible promotion abuse: the redemption was sent to manual review." },
  denied: { kind: "bad", title: "Denied", text: "This account has already redeemed this promotion." },
};

// Previous redemption of the same promotion by a correlated account. Status
// weights are in be/src/detection/scoring.go: a pending review is a previous
// suspicious attempt (0.9), not confirmed abuse.
const PREVIOUS_STATUS = {
  approved: "Approved",
  pending_review: "Pending review",
  denied: "Denied",
  none: "None",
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
// Shipping address sent with the last redemption (shown in the technical details).
let sentAddress;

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

// ---------- small display helpers ----------

// Rounds a value for display, e.g. 97.0688 -> "97.07".
function num(value, digits = 2) {
  return Number((value || 0).toFixed(digits)).toString();
}

// Formats a status weight, e.g. "0.9".
function weightText(weight) {
  return Number(weight || 0).toString();
}

// Builds a definition list from [label, value] pairs; a value may be a node.
function facts(rows) {
  const list = el("dl", "facts");
  for (const [label, value] of rows) {
    const dd = el("dd");
    dd.append(value instanceof Node ? value : String(value ?? "—"));
    list.append(el("dt", "", label), dd);
  }
  return list;
}

// A collapsible section, closed by default.
function collapsible(title, className, ...content) {
  const section = el("details", className);
  section.append(el("summary", "", title), ...content);
  return section;
}

// Names the signals, e.g. "Device cookie + Local storage".
function signalNames(signals) {
  return (signals || []).map((s) => SIGNALS[s] || s).join(" + ");
}

// Renders the matching signals as chips.
function signalChips(signals) {
  const chips = el("div", "chips");
  (signals || []).forEach((s) => chips.append(el("span", "chip", SIGNALS[s] || s)));
  return chips;
}

// Names an account of a path: this account or the email of a linked one.
function accountName(id, ctx) {
  if (id === ctx.self) return "This account";
  return ctx.emails[id] || `${(id || "").slice(0, 8)}…`;
}

// Correlation strength before rounding (the model output when returned).
function correlationOf(account) {
  return account.correlation?.score ?? account.correlationScore ?? 0;
}

// Risk contribution before rounding: correlation × status weight.
function contributionOf(account) {
  return correlationOf(account) * (account.statusWeight || 0);
}

// ---------- summary ----------

// Shows the risk score, its bar and its position relative to the review threshold.
function renderScore(score) {
  const level = score >= REVIEW_THRESHOLD ? "warn" : "ok";
  const node = document.querySelector("#risk-score");
  node.className = `score ${level}`;
  node.firstChild.textContent = score;
  document.querySelector("#risk-bar").className = `meter-fill ${level}`;
  document.querySelector("#risk-bar").style.width = `${score}%`;
  document.querySelector("#risk-level").textContent = score >= REVIEW_THRESHOLD
    ? `At or above the review threshold (${REVIEW_THRESHOLD}).`
    : `Below the review threshold (${REVIEW_THRESHOLD}).`;
}

// Short summary of why an account is correlated: its graph path, or the
// families of its direct evidence (network only when nothing else matched).
function mainEvidence(account, ctx) {
  const labels = [];
  if (account.correlationType === "indirect") labels.push(`Graph path via ${accountName(account.path?.[1], ctx)}`);
  for (const [family, label] of Object.entries(FAMILIES)) {
    if (family === "email") {
      if (account.emailEvidence) labels.push(SIGNALS[account.emailEvidence.signals?.[0]] || label);
    } else if ((account.matchingSignals || []).some((s) => SIGNAL_FAMILY[s] === family)) {
      labels.push(label);
    }
  }
  const strong = labels.filter((label) => label !== FAMILIES.network);
  return (strong.length ? strong : labels).join(" + ") || "—";
}

// The reason behind the decision, in one line: the duplicate redemption, the
// account with the strongest risk contribution, or why no risk was added.
function renderPrimaryReason(detection, status, ctx) {
  const base = ctx.linked.find((a) => a.accountId === ctx.scoring.baseAccountId);
  let title;
  let text;
  if (status === "denied") {
    title = REASONS.duplicate_redemption;
    text = "One redemption per account, regardless of the risk score.";
  } else if (base) {
    const reason = ctx.reasons.find((r) => r.matchedAccountId === base.accountId);
    title = REASONS[reason?.code] || "Correlated account redeemed";
    text = `${base.email} · ${mainEvidence(base, ctx)} · correlation ${base.correlationScore}`;
    const more = ctx.scoring.qualifyingAccounts || 0;
    if (more > 0) text += ` · ${more} more correlated account(s) redeemed`;
  } else if (ctx.linked.length > 0) {
    title = "No correlated account redeemed this promotion";
    text = "Correlated accounts were found, but correlation alone adds no risk.";
  } else {
    title = "No correlated accounts found";
    text = "No evidence links this account to another one.";
  }
  document.querySelector("#primary-reason").replaceChildren(el("strong", "", title), el("p", "", text));
}

// Counts the correlated accounts and their previous redemptions.
function renderStats(linked) {
  const count = (status) => linked.filter((a) => a.previousRedemptionStatus === status).length;
  const stats = [
    ["Correlated accounts", linked.length],
    ["Previously approved", count("approved")],
    ["Previously pending review", count("pending_review")],
  ].map(([label, value]) => {
    const stat = el("div", "stat");
    stat.append(el("dt", "", label), el("dd", "", String(value)));
    return stat;
  });
  document.querySelector("#stats").replaceChildren(...stats);
}

// ---------- risk score breakdown ----------

// One term of the breakdown equation: a value and its label.
function term(label, value, className = "") {
  const node = el("div", `term ${className}`);
  node.append(el("span", "term-value", value), el("span", "term-label", label));
  return node;
}

// One step of the computation: title, formula and a short note.
function formulaStep(title, formula, note) {
  const item = el("li");
  item.append(el("strong", "", title), el("code", "formula", formula), el("p", "muted", note));
  return item;
}

// The formulas, then this redemption's numbers.
function computation(detection, ctx) {
  const s = ctx.scoring;
  const steps = el("ol", "steps");
  steps.append(
    formulaStep("Correlation of each pair of accounts", "z = bias + Σ weight × family value     strength = 100 · sigmoid(z) = 100 / (1 + e^−z)",
      "Family values are in [0, 1]. Without qualifying evidence the strength is 0: network data alone never links two accounts."),
    formulaStep("Graph paths (depth ≤ 2)", "path strength = 0.9^(depth − 1) × weakest edge",
      "Edges: both persistent identifiers 100, canonical email 95, one persistent identifier 80. The stronger of the direct and path strengths is kept, never their sum."),
    formulaStep("Risk contribution of each account", "contribution = correlation × status weight",
      "Status of its previous redemption of this promotion: approved 1.0, pending review 0.9, denied or none 0."),
    formulaStep("Final risk", `final = min(100, strongest contribution + min(${s.maxBonus}, ${s.alpha} · log2(1 + effective count)))`,
      `Effective count = Σ contribution / 100 of the other accounts with correlation ≥ ${s.minCorrelation}.`),
  );

  const base = ctx.linked.find((a) => a.accountId === s.baseAccountId);
  const applied = facts([
    ["Strongest contribution", base
      ? `${num(correlationOf(base))} × ${weightText(base.statusWeight)} = ${num(s.baseRisk)} (${base.email})`
      : "0: no correlated account redeemed this promotion"],
    ["Effective count", `${num(s.effectiveCount, 3)} from ${s.qualifyingAccounts || 0} other account(s)`],
    ["Multiplicity bonus", `min(${s.maxBonus}, ${s.alpha} · log2(1 + ${num(s.effectiveCount, 3)})) = ${num(s.multiplicityBonus)}`],
    ["Final risk", `min(100, ${num(s.baseRisk)} + ${num(s.multiplicityBonus)}) = ${num(s.finalRisk)}, shown as ${detection.riskScore}`],
  ]);
  return [steps, el("h4", "", "This redemption"), applied,
    el("p", "muted", "Family values, weights, sigmoid output and graph path of each account: expand it under Correlated accounts.")];
}

// Strongest contribution + multiplicity bonus = final risk, with the
// expandable computation.
function renderBreakdown(detection, ctx) {
  const s = ctx.scoring;
  const equation = el("div", "equation");
  equation.append(term("Strongest contribution", num(s.baseRisk)), el("span", "op", "+"),
    term("Multiplicity bonus", num(s.multiplicityBonus)), el("span", "op", "="),
    term("Final risk", String(detection.riskScore), "final"));
  const note = el("p", "muted", "Correlation strength measures how strongly two accounts appear related: on its own it adds no risk. "
    + "Promotion abuse risk comes only from correlated accounts that already redeemed this promotion. "
    + "All scores are heuristic values from 0 to 100, not probabilities.");
  document.querySelector("#breakdown").replaceChildren(equation, note,
    collapsible("How the score is computed", "explain", ...computation(detection, ctx)));
}

// ---------- correlated accounts ----------

// Explains a correlation: value × weight of each family, bias, weighted sum,
// sigmoid output (direct strength), graph path strength and the kept value.
function modelExplanation(correlation) {
  if (!correlation) return [el("p", "muted", "No model breakdown returned.")];
  const table = el("table", "model");
  const head = el("tr");
  ["Family", "Value", "Weight", "Value × weight"].forEach((h) => head.append(el("th", "", h)));
  table.append(head);
  for (const f of correlation.families || []) {
    const row = el("tr", f.feature ? "" : "zero");
    [FAMILIES[f.family] || f.family, num(f.feature), num(f.weight), num(f.contribution)].forEach((v) => row.append(el("td", "", v)));
    table.append(row);
  }
  const wrap = el("div", "table-wrap");
  wrap.append(table);

  const rows = [
    ["Bias", num(correlation.bias)],
    ["Weighted sum z", num(correlation.z)],
    ["Direct strength 100 · sigmoid(z)", correlation.directScore ? num(correlation.directScore) : "0 (no qualifying evidence)"],
  ];
  if (correlation.indirectScore) rows.push(["Graph path strength", num(correlation.indirectScore)]);
  rows.push(["Correlation strength", `${num(correlation.score)} (${correlation.selected} kept)`]);
  return [wrap, facts(rows)];
}

// Draws an indirect path as a chain of accounts joined by labeled edges
// (shared evidence and edge strength), with the resulting path strength.
function graphChain(account, ctx) {
  const path = account.path || [];
  const steps = account.pathEvidence || [];
  const chain = el("div", "chain");
  chain.append(el("span", "node self", accountName(path[0], ctx)));
  for (const step of steps) {
    const edge = el("span", "edge");
    edge.append(el("span", "edge-label", signalNames(step.matchingSignals)), el("span", "edge-score", `edge ${step.score}`));
    const target = step.toAccountId === account.accountId ? "node target" : "node";
    chain.append(edge, el("span", target, accountName(step.toAccountId, ctx)));
  }

  const box = el("div", "graph");
  box.append(chain);
  if (steps.length > 0) {
    const weakest = Math.min(...steps.map((s) => s.score));
    box.append(el("p", "muted", `Path strength = 0.9^(${steps.length} − 1) × weakest edge ${weakest} = ${num(account.correlation?.indirectScore ?? account.pathScore)}`));
  }
  if (!account.correlation?.directScore && path.length > 2) {
    box.append(el("p", "muted", `This account shares no qualifying evidence with ${accountName(account.accountId, ctx)}: they are correlated only through ${accountName(path[1], ctx)}.`));
  }
  return box;
}

// Explains the account's place in the final risk, when it adds risk.
function roleText(account, ctx) {
  if (account.accountId === ctx.scoring.baseAccountId) return "Strongest contribution (base of the risk score)";
  if ((ctx.scoring.qualifyingAccountIds || []).includes(account.accountId)) return "Counts toward the multiplicity bonus";
  if (contributionOf(account) > 0) return `Adds no bonus: correlation below ${ctx.scoring.minCorrelation}`;
  return "Adds no risk: no approved or pending redemption of this promotion";
}

// The reasons raised by this account (the multiplicity reason is in the breakdown).
function accountReasons(account, ctx) {
  return ctx.reasons.filter((r) => r.matchedAccountId === account.accountId).map((r) => {
    const item = el("div", "reason");
    item.append(el("strong", "", REASONS[r.code] || r.code), el("span", "mono", r.code), el("p", "muted", r.description));
    if (r.previousRedemptionStatus === "pending_review") {
      item.append(el("p", "muted", "The earlier attempt counts as a suspicious attempt (weight 0.9), not as confirmed abuse; its own risk score is never reused."));
    }
    return item;
  });
}

// Everything about one correlated account, shown when its row is expanded.
function accountDetail(account, ctx) {
  const box = el("div", "account-detail");
  const correlation = correlationOf(account);
  const depth = account.depth ? ` · depth ${account.depth}` : " · pairwise";
  box.append(facts([
    ["Account ID", el("span", "mono-value", account.accountId)],
    ["Correlation", `${CORRELATIONS[account.correlationType] || "Direct"}${depth} · strength ${num(correlation)} / 100`],
    ["Previous redemption", `${PREVIOUS_STATUS[account.previousRedemptionStatus] || PREVIOUS_STATUS.none} · status weight ${weightText(account.statusWeight)}`],
    ["Risk contribution", `${num(correlation)} × ${weightText(account.statusWeight)} = ${num(contributionOf(account))}`],
    ["Role", roleText(account, ctx)],
  ]));
  if (account.correlationType === "indirect") box.append(el("h4", "", "Graph path"), graphChain(account, ctx));
  if (account.matchingSignals?.length) box.append(el("h4", "", "Matching signals"), signalChips(account.matchingSignals));
  box.append(el("h4", "", "Correlation model"), ...modelExplanation(account.correlation));
  if (account.emailEvidence) {
    const e = account.emailEvidence;
    const similarity = [e.handleSimilarity != null && `handle ${e.handleSimilarity}`, e.stemSimilarity != null && `stem ${e.stemSimilarity}`].filter(Boolean);
    box.append(el("h4", "", "Email evidence"), el("p", "", `${e.explanation} Email score ${e.score}.`));
    if (similarity.length) box.append(el("p", "muted", `Similarity: ${similarity.join(" · ")}`));
  }
  const reasons = accountReasons(account, ctx);
  if (reasons.length) box.append(el("h4", "", "Reason"), ...reasons);
  return box;
}

// One expandable row: email, main evidence, previous redemption, contribution.
function accountRow(account, ctx) {
  const row = el("details", "account-row");
  const line = el("summary", "account-line");
  const email = el("span", "acc-email", account.email || "Unknown account");
  email.title = account.accountId;
  const status = account.previousRedemptionStatus || "none";
  const risk = el("span", "acc-risk");
  risk.append(el("strong", "", String(account.riskContribution || 0)),
    el("span", "muted", `${account.correlationScore || 0} × ${weightText(account.statusWeight)}`));
  line.append(email, el("span", "acc-evidence", mainEvidence(account, ctx)),
    el("span", `acc-previous ${status}`, PREVIOUS_STATUS[status] || PREVIOUS_STATUS.none), risk, el("span", "acc-toggle", "Details"));
  row.append(line, accountDetail(account, ctx));
  return row;
}

// Warns when the graph exploration, the candidate retrieval or the email
// retrieval stopped at a limit: the list of correlated accounts may then be
// incomplete.
function truncationNotes(detection) {
  const notes = [];
  const { exploration, observations } = detection;
  if (exploration?.truncated) {
    notes.push(`Graph exploration stopped at a limit (${exploration.truncatedBy}): this list may be incomplete.`);
  }
  if (observations?.truncated?.length) {
    notes.push(`Candidate retrieval reached its row limit (${observations.truncated.join(", ")} matches; newest kept): this list may be incomplete.`);
  }
  if (detection.email?.retrieval?.truncated) {
    notes.push(`Email retrieval stopped at ${detection.email.retrieval.limit} weaker candidates: this list may be incomplete.`);
  }
  return notes.map((text) => el("p", "warning", text));
}

// Lists the correlated accounts by descending risk contribution (then
// correlation), collapsed; the first ones are visible, the rest behind a toggle.
function renderLinked(detection, ctx) {
  const container = document.querySelector("#linked");
  const notes = truncationNotes(detection);
  if (ctx.linked.length === 0) {
    container.replaceChildren(el("p", "empty", "No correlated accounts found."), ...notes);
    return;
  }

  const sorted = [...ctx.linked].sort((a, b) => contributionOf(b) - contributionOf(a) || correlationOf(b) - correlationOf(a));
  const rows = sorted.map((account) => accountRow(account, ctx));
  const head = el("div", "account-head");
  ["Account", "Main evidence", "Previous redemption", "Risk contribution", ""].forEach((h) => head.append(el("span", "", h)));
  const accounts = el("div", "accounts");
  accounts.append(head, ...rows.slice(0, VISIBLE_ACCOUNTS));
  if (rows.length > VISIBLE_ACCOUNTS) {
    accounts.append(collapsible(`Show ${rows.length - VISIBLE_ACCOUNTS} more accounts`, "more", ...rows.slice(VISIBLE_ACCOUNTS)));
  }
  container.replaceChildren(...notes, accounts);
}

// ---------- technical details ----------

// The correlated accounts sharing evidence of a family directly.
function familyMatches(linked, family) {
  const rows = linked
    .map((a) => [a.email, (a.matchingSignals || []).filter((s) => SIGNAL_FAMILY[s] === family)])
    .filter(([, signals]) => signals.length > 0)
    .map(([email, signals]) => [email, signalNames(signals)]);
  return [el("h4", "", "Correlated accounts sharing it directly"), rows.length ? facts(rows) : el("p", "muted", "None.")];
}

// This account's email features and the accounts with email evidence.
function emailAnalysis(email, linked) {
  if (!email?.features) return [el("p", "muted", "No email features stored for this account: email correlation was skipped.")];
  const f = email.features;
  const rows = [
    ["Disposable provider", f.isDisposable ? "Yes (account-level flag: never links accounts nor raises the risk)" : "No"],
    ["Canonical email", f.canonicalEmail],
    ["Handle", f.handle],
    ["Normalized handle", f.normalizedHandle || "—"],
    ["Alphabetic stem", f.alphabeticStem || "—"],
    ["Tokens", (f.alphabeticTokens || []).join(", ") || "—"],
    ["Numbers", (f.numericTokens || []).join(", ") || "—"],
    ["Token key", f.tokenKey || "—"],
  ];
  const matches = linked.filter((a) => a.emailEvidence)
    .map((a) => [a.email, `${signalNames(a.emailEvidence.signals)} · email score ${a.emailEvidence.score}`]);
  return [facts(rows), el("h4", "", "Correlated accounts with email evidence"), matches.length ? facts(matches) : el("p", "muted", "None.")];
}

// The persistent identifiers of this browser.
function persistentIdentifiers() {
  const localId = getLocalId();
  return facts([
    ["Local storage ID", localId ? `${localId.slice(0, 8)}…` : "Not available"],
    ["Device cookie", "HttpOnly: sent by the browser, not readable by this page"],
  ]);
}

// The fingerprint sent by this browser: visitor ID, version, device components.
function fingerprintComponents() {
  const header = sentFingerprint();
  if (!header) return el("p", "muted", "Not sent: FingerprintJS was blocked or unavailable in this browser.");
  try {
    const fp = JSON.parse(header);
    const components = Object.entries(fp.components || {}).map(([name, value]) => [name, JSON.stringify(value)]);
    return facts([["Visitor ID", fp.visitorId], ["Library version", fp.version], ...components]);
  } catch {
    return el("p", "muted", "Unreadable fingerprint value.");
  }
}

// The shipping address sent with this redemption.
function addressText(address) {
  if (!address) return "No address sent with this redemption.";
  return `${address.street} ${address.number}, ${address.postalCode} ${address.city}, ${address.country}`;
}

// Cost and completeness of the graph exploration.
function explorationFacts(exploration, linked) {
  const x = exploration || {};
  return facts([
    ["Maximum depth", "2: indirect accounts are reached through one intermediate account"],
    ["Graph queries", x.queries],
    ["Identifier lookups", x.identifierLookups],
    ["Canonical email lookups", x.canonicalEmailLookups],
    ["Indirect accounts", linked.filter((a) => a.correlationType === "indirect").length],
    ["Complete", x.truncated ? `No: stopped at a limit (${x.truncatedBy})` : "Yes"],
  ]);
}

// The scoring policy and its parameters, as returned by the backend.
function scoringParameters(scoring, linked) {
  const model = linked.find((a) => a.correlation)?.correlation;
  const weights = model
    ? [["Bias", num(model.bias)], ...model.families.map((f) => [`Weight: ${FAMILIES[f.family] || f.family}`, num(f.weight)])]
    : [["Bias and weights", "Returned with each correlated account"]];
  return [facts([
    ["Policy", scoring.policy],
    ...weights,
    ["Graph hop factor", "0.9 per hop beyond the first"],
    ["Graph edges", "both persistent identifiers 100 · canonical email 95 · one persistent identifier 80"],
    ["Status weights", "approved 1.0 · pending review 0.9 · denied or none 0"],
    ["Multiplicity", `alpha ${scoring.alpha} · maximum bonus ${scoring.maxBonus} · minimum correlation ${scoring.minCorrelation}`],
    ["Review threshold", REVIEW_THRESHOLD],
  ]), el("p", "muted", "Weights are set by hand, not trained: the scores are heuristic, not calibrated probabilities.")];
}

// Candidate retrieval sizes, limits and timings.
function retrievalFacts(detection) {
  const o = detection.observations || {};
  const limits = o.limits || {};
  const r = detection.email?.retrieval || {};
  return facts([
    ["Observation rows matched", o.rows],
    ["Row limits", `identifiers ${limits.identifiers} · fingerprint ${limits.fingerprint} · address ${limits.address}`],
    ["Row limit reached", o.truncated?.length ? o.truncated.join(", ") : "No"],
    ["Email candidates", `${r.candidates ?? 0} retrieved, ${r.linked ?? 0} linked (limit ${r.limit}${r.truncated ? ", reached" : ""})`],
    ["Email retrieval time", `${num(r.elapsedMs, 1)} ms`],
    ["Graph exploration time", `${num(detection.exploration?.elapsedMs, 1)} ms`],
  ]);
}

// The technical details, one collapsed section per topic.
function renderTechnical(detection, ctx) {
  const linked = ctx.linked;
  document.querySelector("#technical").replaceChildren(
    collapsible("Email analysis", "tech", ...emailAnalysis(detection.email, linked)),
    collapsible("Persistent identifiers", "tech", persistentIdentifiers(), ...familyMatches(linked, "persistent_identifiers")),
    collapsible("Browser fingerprint components", "tech", fingerprintComponents(), ...familyMatches(linked, "device_fingerprint")),
    collapsible("Network metadata", "tech",
      el("p", "muted", "The IP address and the user agent and language are compared on the server; their raw values are not returned to this page. Network evidence is weak (it never links two accounts on its own)."),
      ...familyMatches(linked, "network")),
    collapsible("Shipping address", "tech", el("p", "", addressText(ctx.address)),
      el("p", "muted", "A shared address is conservative evidence: households share addresses."), ...familyMatches(linked, "shipping_address")),
    collapsible("Graph exploration", "tech", explorationFacts(detection.exploration, linked)),
    collapsible("Scoring parameters", "tech", ...scoringParameters(ctx.scoring, linked)),
    collapsible("Candidate retrieval and performance", "tech", retrievalFacts(detection)),
  );
}

// ---------- outcome ----------

// Shows the detection details returned in development mode.
function renderDetection(detection, status) {
  if (!detection) {
    details.hidden = true;
    return;
  }

  const linked = detection.potentialLinkedAccounts || [];
  const ctx = {
    linked,
    emails: Object.fromEntries(linked.map((a) => [a.accountId, a.email])),
    self: linked.find((a) => a.path?.length)?.path[0], // every path starts at this account
    reasons: detection.reasons || [],
    scoring: detection.scoring || {},
    address: sentAddress,
  };

  renderScore(detection.riskScore);
  renderPrimaryReason(detection, status, ctx);
  renderStats(linked);
  renderBreakdown(detection, ctx);
  renderLinked(detection, ctx);
  renderTechnical(detection, ctx);
  details.hidden = false;
}

// Shows the banner matching the redemption status, then the details.
function renderOutcome({ status, detection }) {
  const decision = DECISIONS[status];
  if (decision) showBanner(decision.kind, decision.title, decision.text);
  else showBanner("bad", "Unexpected response", "Something went wrong. Please try again.");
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

  sentAddress = shippingAddress();
  const res = await post("/api/redeem", { code, address: sentAddress });

  if (res.ok) renderOutcome(res.data);
  else showBanner("bad", "Redemption failed", failureMessage(res));

  result.scrollIntoView({ behavior: "smooth", block: "start" });
  redeeming = false;
  setRedeemDisabled(false);
}

loadPromotions();
