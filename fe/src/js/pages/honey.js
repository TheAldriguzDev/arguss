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
};
const REASONS = {
  linked_account_previous_redemption: "Linked account already redeemed",
  duplicate_redemption: "Duplicate redemption",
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

// Renders an account as email plus its short ID (full ID on hover).
function accountCell(email, id) {
  const cell = el("div", "account");
  const shortId = el("div", "mono", `ID ${id.slice(0, 8)}…`);
  shortId.title = id;
  cell.append(el("div", "", email || "Unknown account"), shortId);
  return cell;
}

// Shows the risk score, its bar and its level. A duplicate redemption is
// denied by policy, independently of the score, so that is stated explicitly.
function renderScore(score, status) {
  const level = severity(score);
  const node = document.querySelector("#risk-score");
  node.className = `score ${level}`;
  node.firstChild.textContent = score;
  document.querySelector("#risk-bar").className = `meter-fill ${level}`;
  document.querySelector("#risk-bar").style.width = `${score}%`;
  let levelText = score >= REVIEW_THRESHOLD
    ? `High risk: at or above the review threshold (${REVIEW_THRESHOLD}).`
    : `Low risk: below the review threshold (${REVIEW_THRESHOLD}).`;
  if (status === "denied") levelText += " The redemption was denied by the one-per-account rule, which does not depend on the score.";
  document.querySelector("#risk-level").textContent = levelText;
}

// Shows the correlated accounts, marking those that already redeemed.
function renderLinked(linked, redeemedIds) {
  const container = document.querySelector("#linked");
  if (linked.length === 0) {
    container.replaceChildren(el("p", "empty ok", "No correlated accounts found."));
    return;
  }

  const headers = ["Account", "Matching signals", "Promotion"];
  const table = el("table", "linked-table");
  const head = el("tr");
  headers.forEach((h) => head.append(el("th", "", h)));
  table.append(head);

  for (const account of linked) {
    const row = el("tr");
    const redeemed = redeemedIds.has(account.accountId);
    const badge = el("span", redeemed ? "badge bad" : "badge", redeemed ? "Already redeemed" : "Not redeemed");
    [accountCell(account.email, account.accountId), signalChips(account.matchingSignals), badge].forEach((content, i) => {
      const cell = el("td");
      cell.dataset.label = headers[i]; // shown as a label on narrow screens
      cell.append(content);
      row.append(cell);
    });
    table.append(row);
  }

  const wrap = el("div", "table-wrap");
  wrap.append(table);
  container.replaceChildren(wrap);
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
    const linkedReason = reason.code === "linked_account_previous_redemption";
    const item = el("li", linkedReason ? "reason warn" : "reason");
    const header = el("div", "chips");
    header.append(el("span", linkedReason ? "badge warn" : "badge bad", REASONS[reason.code] || reason.code), el("span", "mono", reason.code));
    item.append(header, el("p", "", reason.description));

    if (reason.matchedAccountId) {
      const facts = el("dl");
      facts.append(el("dt", "", "Matched account"), el("dd"));
      facts.lastChild.append(accountCell(emails[reason.matchedAccountId], reason.matchedAccountId));
      facts.append(el("dt", "", "Matching signals"), el("dd"));
      facts.lastChild.append(signalChips(reason.matchingSignals));
      item.append(facts);
    }
    items.append(item);
  }
  container.replaceChildren(items);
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
  const redeemedIds = new Set(reasons.filter((r) => r.matchedAccountId).map((r) => r.matchedAccountId));

  renderScore(detection.riskScore, status);
  renderLinked(linked, redeemedIds);
  renderReasons(reasons, emails);
  details.hidden = false;
}

// Shows the banner matching the redemption status.
function renderOutcome({ status, detection }) {
  const linked = detection?.potentialLinkedAccounts?.length || 0;

  if (status === "approved" && linked > 0) {
    showBanner("ok", "No promotion abuse detected", "Promotion successfully redeemed. Correlated accounts were found, but none of them has redeemed this promotion.");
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
