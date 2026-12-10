// Shared behaviour of the documents in docs/: the list of documents, a table of contents built
// from the page's own headings (so it never drifts from them), a filter, the theme and a back-to-top button.
// To add a document, add it to DOCS: every page picks it up.
const DOCS = [
  { group: "Kế hoạch", items: [
    ["backend-plan.html", "Backend plan"],
    ["backend-steps.html", "Backend — từng bước"],
    ["frontend-plan.html", "Frontend plan"],
    ["frontend-steps.html", "Frontend — từng bước"],
    ["frontend-remaining-plan.html", "Frontend — phần còn tồn đọng"],
    ["checkout-e2e-plan.html", "Trọn luồng mua hàng"],
    ["admin-security-plan.html", "Bảo mật khu quản trị"],
    ["k8s-plan.html", "Kubernetes plan"],
  ] },
  { group: "Thiết kế & tham chiếu", items: [
    ["database-design.html", "Database design"],
    ["database-diagram.html", "Sơ đồ database"],
    ["api-design.html", "API design"],
    ["api-changelog.html", "API changelog"],
    ["HEALTH-CONTRACT.html", "Health contract"],
    ["capacity.html", "Capacity"],
    ["deploy-docker.html", "Deploy bằng Docker"],
  ] },
];

const el = (tag, attrs = {}, text) => {
  const e = Object.assign(document.createElement(tag), attrs);
  if (text !== undefined) e.textContent = text;
  return e;
};

function theme() {
  const saved = localStorage.getItem("docs-theme");
  if (saved) document.documentElement.dataset.theme = saved;
  const dark = () =>
    document.documentElement.dataset.theme === "dark" ||
    (!document.documentElement.dataset.theme && matchMedia("(prefers-color-scheme: dark)").matches);
  const button = el("button", { type: "button", title: "Đổi sáng / tối", ariaLabel: "Đổi sáng hoặc tối" }, "◐");
  button.onclick = () => {
    const next = dark() ? "light" : "dark";
    document.documentElement.dataset.theme = next;
    localStorage.setItem("docs-theme", next);
  };
  return button;
}

function docList(box) {
  const here = location.pathname.split("/").pop();
  for (const { group, items } of DOCS) {
    box.append(el("h4", {}, group));
    const ul = el("ul");
    for (const [file, label] of items) {
      const a = el("a", { href: file }, label);
      if (file === here) a.className = "current";
      const li = el("li");
      li.append(a);
      ul.append(li);
    }
    box.append(ul);
  }
}

function toc(main, box, filter) {
  const heads = [...main.querySelectorAll("h2[id], h3[id]")];
  const ul = el("ul", { id: "toc" });
  const links = new Map();
  for (const h of heads) {
    const text = [...h.childNodes].filter((n) => !n.classList?.contains("anchor")).map((n) => n.textContent).join("");
    const a = el("a", { href: `#${h.id}` }, text);
    const li = el("li", { className: h.tagName.toLowerCase() });
    li.append(a);
    ul.append(li);
    links.set(h, a);
  }
  box.append(ul);

  filter.oninput = () => {
    const q = filter.value.trim().toLowerCase();
    for (const li of ul.children) li.hidden = q !== "" && !li.textContent.toLowerCase().includes(q);
  };

  const seen = new Set();
  const spy = new IntersectionObserver(
    (entries) => {
      for (const e of entries) (e.isIntersecting ? seen.add(e.target) : seen.delete(e.target));
      const first = heads.find((h) => seen.has(h));
      if (!first) return;
      for (const a of links.values()) a.classList.remove("active");
      const a = links.get(first);
      a.classList.add("active");
      a.scrollIntoView({ block: "nearest" });
    },
    { rootMargin: "0px 0px -75% 0px" },
  );
  heads.forEach((h) => spy.observe(h));
}

function build() {
  const main = document.querySelector("main");
  const side = document.querySelector("aside");
  if (!main || !side) return;

  const docs = el("div", { className: "box" });
  docList(docs);

  const filter = el("input", { type: "search", placeholder: "Lọc mục lục…", ariaLabel: "Lọc mục lục" });
  const tools = el("div", { className: "tools" });
  tools.append(filter, theme());
  const tocBox = el("div", { className: "box", id: "toc-box" });
  tocBox.append(el("h4", {}, "Trong trang này"));
  toc(main, tocBox, filter);

  side.append(tools, tocBox, docs);

  const top = el("button", { id: "top", type: "button", title: "Lên đầu trang", ariaLabel: "Lên đầu trang" }, "↑");
  top.onclick = () => scrollTo({ top: 0 });
  document.body.append(top);
  addEventListener("scroll", () => top.classList.toggle("show", scrollY > 900), { passive: true });
}

build();
