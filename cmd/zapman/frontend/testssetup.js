// The Run Tests dialog.
import { $, call, init, split, t } from "./common.js";

let built = false;

async function refresh() {
  const v = await call("SetupView");
  $("lblPick").textContent = t("TestsPick", v.Engine);
  if (built) {
    return;
  }
  // The list is made one time, so that the checks of the user stay when
  // the language changes.
  built = true;
  const checked = new Set(v.Checked ?? []);
  const list = $("list");
  list.replaceChildren();
  // The strategies are under the check of their catalog folder: it checks
  // or clears all the strategies of the folder.
  let folder = null;
  for (const name of v.Names ?? []) {
    const [dir, short] = split(name);
    if (dir !== folder) {
      folder = dir;
      if (dir !== "") {
        list.append(check("group-hdr", "", dir, dir, false));
      }
    }
    const l = check(dir !== "" ? "in-group" : "", name, short, name, checked.has(name));
    l.dataset.dir = dir;
    list.append(l);
  }
  syncGroups();
}

function check(cls, value, text, title, on) {
  const l = document.createElement("label");
  l.className = "check " + cls;
  l.title = title;
  const cb = document.createElement("input");
  cb.type = "checkbox";
  cb.value = value;
  cb.checked = on;
  const s = document.createElement("span");
  s.textContent = text;
  l.append(cb, s);
  if (cls === "group-hdr") {
    l.dataset.group = title;
    cb.addEventListener("change", () => {
      for (const b of boxes(title)) {
        b.checked = cb.checked;
      }
      syncGroups();
    });
  } else {
    cb.addEventListener("change", syncGroups);
  }
  return l;
}

// boxes gives the checks of the strategies, of one folder or of all.
function boxes(dir) {
  const sel = dir === undefined ? "label[data-dir] input" : `label[data-dir="${CSS.escape(dir)}"] input`;
  return [...$("list").querySelectorAll(sel)];
}

// syncGroups sets the check of each folder: on when all its strategies are
// checked, mixed when only some are.
function syncGroups() {
  for (const l of $("list").querySelectorAll("label[data-group]")) {
    const bs = boxes(l.dataset.group);
    const n = bs.filter((b) => b.checked).length;
    const cb = l.querySelector("input");
    cb.checked = n > 0 && n === bs.length;
    cb.indeterminate = n > 0 && n < bs.length;
  }
}

function setAll(on) {
  for (const b of boxes()) {
    b.checked = on;
  }
  syncGroups();
}

$("btnAll").addEventListener("click", () => setAll(true));
$("btnNone").addEventListener("click", () => setAll(false));
$("btnRun").addEventListener("click", () => {
  const typ = $("rbDpi").checked ? "dpi" : "standard";
  call("TestsStart", typ, boxes().filter((b) => b.checked).map((b) => b.value));
});
$("btnCancel").addEventListener("click", () => call("CloseDialog", "testssetup"));

init(refresh);
