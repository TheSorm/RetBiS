// Side menu: open beside the page on wide screens, a drawer over it on narrow ones. Wide, it remembers being closed.
const narrow = matchMedia("(max-width: 899px)");
const menuBtn = document.getElementById("menu");
const sideOpen = () => narrow.matches ? document.body.classList.contains("side-open") : !document.body.classList.contains("side-closed");
const setSide = open => {
  if (narrow.matches) document.body.classList.toggle("side-open", open);
  else { document.body.classList.toggle("side-closed", !open); try { localStorage.setItem("side", open ? "1" : "0"); } catch (e) {} }
  menuBtn.setAttribute("aria-expanded", String(open));
};
try { if (localStorage.getItem("side") === "0") document.body.classList.add("side-closed"); } catch (e) {}
menuBtn.setAttribute("aria-expanded", String(sideOpen()));
menuBtn.addEventListener("click", () => setSide(!sideOpen()));
document.getElementById("scrim").addEventListener("click", () => setSide(false));
document.addEventListener("keydown", e => { if (e.key === "Escape" && narrow.matches) setSide(false); });
narrow.addEventListener("change", () => { document.body.classList.remove("side-open"); menuBtn.setAttribute("aria-expanded", String(sideOpen())); });

// Menu groups fold. The group holding the open page unfolds; others stay as they were left.
const setFold = (group, open) => {
  group.classList.toggle("open", open);
  group.querySelector(".fold").setAttribute("aria-expanded", String(open));
};
for (const group of document.querySelectorAll(".side .group")) {
  group.querySelector(".fold").addEventListener("click", () => setFold(group, !group.classList.contains("open")));
  group.querySelector(".head").addEventListener("click", () => setFold(group, true));
}

// Pages by hash: #/t1-bis/gear and so on. A link from before the menu was grouped by list (#/gear/t1-bis) still
// opens its gear page. The site opens on Phase 1 BiS Gear, or on the first gear page with data while Phase 1 BiS has none; the
// brand link goes there too.
const DEFAULT = (PAGES["t1-bis"] ? "t1-bis" : Object.keys(PAGES)[0] || "t1-bis") + "/gear";
document.querySelector(".brand").setAttribute("href", "#/" + DEFAULT);
function route() {
  let name = location.hash.replace(/^#\/?/, "").replace(/^gear\/([^/]+)$/, "$1/gear");
  const bySource = name.endsWith(BY_SOURCE);
  if (bySource) name = name.slice(0, -BY_SOURCE.length);
  // A page split into several (Raids) opens on its first.
  const first = document.querySelector(`.view[data-view^="${CSS.escape(name)}/"]`);
  if (name.includes("/") && first) name = first.dataset.view;
  if (!document.querySelector(`.view[data-view="${name}"]`)) name = DEFAULT;
  let title = "";
  for (const v of document.querySelectorAll(".view")) { v.hidden = v.dataset.view !== name; if (!v.hidden) title = v.dataset.title; }
  for (const a of document.querySelectorAll(".side a.sub")) a.toggleAttribute("aria-current", a.getAttribute("href") === "#/" + name);
  const current = document.querySelector(".side a.sub[aria-current]");
  if (current) {
    current.setAttribute("aria-current", "page");
    for (let g = current.closest(".group"); g; g = g.parentElement.closest(".group")) setFold(g, true);
  }
  document.getElementById("crumb").textContent = title;
  document.title = `${title} · Retribution BiS`;
  if (narrow.matches) setSide(false);
  window.scrollTo(0, 0);
  // A gear page's address says how its Simple view groups the items; the By source one opens on that list.
  const view = document.querySelector(`.view[data-view="${name}"]`), page = PAGES[view.dataset.page];
  if (!page?.raids || !page.lists) return;
  const by = bySource ? "source" : "slot";
  if (page.by !== by || (bySource && page.mode !== "simple")) {
    use(page); page.by = by;
    if (bySource) page.mode = "simple";
    renderSlots();
  }
  if (bySource) view.querySelector(".listbar").scrollIntoView({ behavior: "instant" });
}
addEventListener("hashchange", route);
route();
