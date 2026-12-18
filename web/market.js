"use strict";

const el = id => document.getElementById(id);
const labels = {NEW: "В обработке", FINISHED: "Оплачен", CANCELLED: "Отменён"};
const reasons = {NO_ACCOUNT: "Счёт не открыт", INSUFFICIENT_FUNDS: "Недостаточно денег"};
const pageSize = 10;
let user = localStorage.getItem("market-user") ||
  "hse-" + crypto.getRandomValues(new Uint32Array(1))[0].toString(16);
let offset = 0, generation = 0, timer, toastTimer, recent;

function money(kopecks) {
  return (kopecks / 100).toLocaleString("ru-RU", {minimumFractionDigits: kopecks % 100 ? 2 : 0}) + " ₽";
}

function notice(message) {
  clearTimeout(toastTimer);
  el("notice").textContent = message;
  el("notice").hidden = false;
  toastTimer = setTimeout(() => el("notice").hidden = true, 4000);
}

async function request(path, data) {
  const response = await fetch(path, {
    method: data ? "POST" : "GET",
    headers: {"X-User-ID": user, "Content-Type": "application/json"},
    body: JSON.stringify(data),
    signal: AbortSignal.timeout(12000),
  });
  const body = await response.json();
  if (response.status === 404 && path === "/accounts/balance") return null;
  if (!response.ok) throw new Error(body.error);
  return body;
}

function text(tag, content, cls = "") {
  const node = document.createElement(tag);
  node.textContent = content;
  node.className = cls;
  return node;
}

function row(order) {
  const item = text("div", "", "row");
  const title = text("div", "");
  title.append(text("b", order.description), text("small", order.id));
  const date = new Date(order.created_at);
  const time = text("time", date.toLocaleString("ru-RU", {dateStyle: "short", timeStyle: "short"}));
  time.dateTime = order.created_at;
  const status = text("div", "", "status");
  status.append(text("b", labels[order.status], order.status));
  if (order.reason) status.append(text("small", reasons[order.reason]));
  item.append(title, time, text("b", money(order.amount)), status);
  return item;
}

async function refresh() {
  clearTimeout(timer);
  const version = ++generation;
  const problems = [];
  let pending = false;
  try {
    const orders = await request(`/orders?limit=${pageSize + 1}&offset=${offset}`);
    if (version !== generation) return;
    const visible = orders.slice(0, pageSize);
    el("prev").hidden = offset === 0;
    el("next").hidden = orders.length <= pageSize;
    el("orders").replaceChildren(...visible.map(row));
    if (!orders.length) el("orders").append(text("div", "Здесь появятся ваши заказы и статусы оплаты.", "empty"));
    pending = visible.some(o => o.status === "NEW");
    const last = visible.find(o => o.id === recent);
    if (last && last.status !== "NEW") {
      notice(last.status === "FINISHED" ? `Оплачено: ${money(last.amount)}` : `Заказ отменён: ${reasons[last.reason]}`);
      recent = null;
    }
  } catch (e) {
    if (version !== generation) return;
    problems.push("Заказы: " + e.message);
  }

  // Read after the order status, so the final refresh also sees the debit.
  try {
    const account = await request("/accounts/balance");
    if (version !== generation) return;
    el("balance").textContent = account ? money(account.balance) : "Счёт не открыт";
    el("open").hidden = !!account;
    el("deposit").hidden = !account;
    el("retry").hidden = true;
  } catch (e) {
    if (version !== generation) return;
    el("balance").textContent = "Недоступен";
    el("open").hidden = el("deposit").hidden = true;
    el("retry").hidden = false;
    problems.push("Баланс: " + e.message);
  }
  el("error").hidden = !problems.length;
  el("error").textContent = problems.join(" · ");
  if (pending || problems.length) timer = setTimeout(refresh, problems.length ? 4000 : 900);
}

async function send(path, data) {
  const buttons = document.querySelectorAll("button");
  buttons.forEach(b => b.disabled = true);
  try {
    const result = await request(path, data);
    if (path === "/orders") {
      offset = 0;
      recent = result.id;
      notice("Заказ принят. Проверяем оплату…");
    } else {
      notice(path === "/accounts" ? "Счёт открыт" : `Баланс пополнен на ${money(data.amount)}`);
    }
  } catch (e) {
    notice(e.message);
  } finally {
    await refresh();
    buttons.forEach(b => b.disabled = false);
  }
}

function switchUser() {
  localStorage.setItem("market-user", user);
  el("user").value = user;
  el("balance").textContent = "Загрузка…";
  el("orders").replaceChildren();
  el("open").hidden = el("deposit").hidden = el("notice").hidden = true;
  offset = 0;
  recent = null;
  refresh();
}

el("identity").onsubmit = e => {
  e.preventDefault();
  user = el("user").value;
  document.querySelector("main").inert = false;
  switchUser();
};
el("user").onfocus = e => e.target.select();
el("user").oninput = e => {
  // Do not charge the previous account while editing its visible identifier.
  document.querySelector("main").inert = e.target.value !== user;
  if (e.target.value !== user) notice("Нажмите → или Enter, чтобы сменить ID");
  else el("notice").hidden = true;
};
el("open").onclick = () => send("/accounts", {});
el("deposit").onsubmit = e => {
  e.preventDefault();
  send("/accounts/top-up", {amount: Math.round(el("amount").valueAsNumber * 100)});
};
document.querySelectorAll("[data-amount]").forEach(button => {
  const description = button.closest("article").querySelector("h3").textContent;
  button.onclick = () => send("/orders", {amount: Number(button.dataset.amount), description});
});
el("prev").onclick = () => { offset = Math.max(0, offset - pageSize); refresh(); };
el("next").onclick = () => { offset += pageSize; refresh(); };
el("refresh").onclick = el("retry").onclick = refresh;
switchUser();
