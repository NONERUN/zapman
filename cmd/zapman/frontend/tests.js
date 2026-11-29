// The tests window.
import { $, call, init, t, table } from "./common.js";

// SUM is the key of the summary item in the list.
const SUM = "\u0000sum";

// sel is the key of the selected item: a strategy name or SUM. When the
// user did not select an item, the summary is selected when it is there,
// else the last strategy, as the PS GUI does with each new strategy.
let sel = "";
let userSel = false;
let shown = "";
let view = null;

// split gives the folder and the short name of the strategy key
// "<folder>/<name>".
function split(name) {
  const i = name.indexOf("/");
  return i < 0 ? ["", name] : [name.slice(0, i), name.slice(i + 1)];
}

function hasSum(v) {
  return (v.Summary?.Headers ?? []).length > 0;
}

function item(key, text, title, cls) {
  const el = document.createElement("div");
  el.className = "item" + cls;
  el.textContent = text;
  el.title = title;
  el.dataset.key = key;
  el.addEventListener("click", () => {
    sel = key;
    userSel = true;
    showPane();
  });
  return el;
}

// showList fills the list: the summary, then the strategies under the
// header of their folder.
function showList(v) {
  const tabs = v.Tabs ?? [];
  const sum = hasSum(v);
  if (!userSel || (sel !== SUM && !tabs.some((x) => x.Name === sel)) || (sel === SUM && !sum)) {
    userSel = false;
    sel = sum ? SUM : tabs.length > 0 ? tabs[tabs.length - 1].Name : "";
  }
  const key = (sum ? "s" : "") + tabs.map((x) => x.Name + (x.HasError ? "!" : "")).join("\n");
  if (key !== shown) {
    shown = key;
    const list = $("tabList");
    list.replaceChildren();
    if (sum) {
      list.append(item(SUM, t("TestsGrpSum"), t("TestsGrpSum"), " sum"));
    }
    let folder = null;
    for (const x of tabs) {
      const [dir, short] = split(x.Name);
      if (dir !== folder) {
        folder = dir;
        if (dir !== "") {
          const h = document.createElement("div");
          h.className = "group-hdr";
          h.textContent = dir;
          list.append(h);
        }
      }
      list.append(item(x.Name, short, x.Name, x.HasError ? " bad" : ""));
    }
  }
  showPane();
}

function showPane() {
  for (const el of $("tabList").querySelectorAll(".item")) {
    el.classList.toggle("sel", el.dataset.key === sel);
  }
  const v = view;
  if (sel === SUM) {
    $("paneHead").textContent = v.Best;
    table($("paneTable"), v.Summary);
    return;
  }
  const x = (v.Tabs ?? []).find((it) => it.Name === sel);
  $("paneHead").textContent = x ? x.Name : "";
  table($("paneTable"), x ? x.Table : {});
}

function setBar(bar, value, max) {
  if (max > 0) {
    bar.max = max;
    bar.value = value;
  } else {
    bar.removeAttribute("value");
  }
}

async function refresh() {
  const v = await call("TestsView");
  view = v;
  $("lblStatus").textContent = v.Status;
  $("lblStatus").title = v.Status;
  setBar($("bar"), v.Value, v.Max);
  $("lblStep").textContent = v.Step;
  setBar($("barStep"), v.StepValue, v.StepMax);
  // Before the first strategy there is no stage: the line and the bar keep
  // their place, but are not visible.
  $("barStep").style.visibility = v.StepMax > 0 ? "visible" : "hidden";
  const head = $("txtHead");
  const end = head.scrollTop + head.clientHeight >= head.scrollHeight - 4;
  head.textContent = v.Head;
  if (end) {
    head.scrollTop = head.scrollHeight;
  }
  $("tabs").style.display = v.Wait ? "none" : "flex";
  $("lblWait").style.display = v.Wait ? "flex" : "none";
  showList(v);
  const dpi = $("btnDPI");
  dpi.style.display = v.Recheck > 0 ? "" : "none";
  dpi.textContent = t("TestsToDPI", v.Recheck);
  dpi.title = t("TestsToDPITip");
  const btn = $("btnStop");
  btn.textContent = t(v.Done ? "BtnClose" : "BtnCancel");
  btn.toggleAttribute("data-default", v.Done);
}

$("btnDPI").addEventListener("click", () => call("TestsToDPI"));
$("btnStop").addEventListener("click", () => call("CloseDialog", "tests"));

init(refresh, ["tests"]);
