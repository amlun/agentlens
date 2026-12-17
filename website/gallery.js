// Without JavaScript all three views are visible and each screenshot links to its file.
const tabs = document.querySelector(".tabs");
const panels = [...document.querySelectorAll(".panel")];

function selectView(index) {
  panels.forEach((panel, i) => {
    const selected = i === index;
    const tab = tabs.children[i];
    tab.setAttribute("aria-selected", String(selected));
    tab.tabIndex = selected ? 0 : -1;
    panel.hidden = !selected;
  });
}

panels.forEach((panel, i) => {
  const heading = panel.querySelector("h3");
  const tab = document.createElement("button");
  tab.textContent = heading.textContent;
  tab.id = panel.id + "-tab";
  tab.type = "button";
  tab.setAttribute("role", "tab");
  tab.setAttribute("aria-controls", panel.id);
  tab.addEventListener("click", () => selectView(i));
  tab.addEventListener("keydown", event => {
    const count = panels.length;
    const next = {
      ArrowLeft: (i + count - 1) % count,
      ArrowRight: (i + 1) % count,
      Home: 0,
      End: count - 1,
    }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    selectView(next);
    tabs.children[next].focus();
  });
  tabs.append(tab);
  heading.hidden = true;
  panel.setAttribute("role", "tabpanel");
  panel.setAttribute("aria-labelledby", tab.id);
});
selectView(0);
tabs.hidden = false;

const viewer = document.querySelector("dialog");
const canvas = viewer.querySelector(".canvas");
const resize = viewer.querySelector(".resize");

function setZoom(shot, enlarged) {
  const img = canvas.querySelector("img");
  canvas.classList.toggle("enlarged", enlarged);
  resize.textContent = enlarged ? "适应窗口" : "放大细节";
  if (enlarged) {
    // Focus the relevant evidence, at least one CSS pixel per app point.
    const width = Math.min(img.naturalWidth, Math.max(img.naturalWidth / 2, canvas.clientWidth * 1.6));
    canvas.style.setProperty("--zoom-width", width + "px");
    canvas.scrollLeft = img.clientWidth * (shot.dataset.x || .5) - canvas.clientWidth / 2;
    canvas.scrollTop = img.clientHeight * (shot.dataset.y || .5) - canvas.clientHeight / 2;
  }
}

if (typeof viewer.showModal === "function") {
  document.querySelectorAll(".shot").forEach(shot => {
    const original = shot.querySelector("img");
    original.addEventListener("load", () => { shot.href = original.currentSrc; });
    if (original.currentSrc) shot.href = original.currentSrc;
    shot.addEventListener("click", event => {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
      if (!original.naturalWidth) return;
      event.preventDefault();
      viewer.querySelector("strong").textContent = shot.dataset.title;
      const img = new Image();
      img.alt = original.alt;
      img.src = original.currentSrc;
      canvas.replaceChildren(img);
      setZoom(shot, false);
      viewer.addEventListener("close", () => {
        canvas.replaceChildren();
        shot.focus({ preventScroll: true });
      }, { once: true });
      resize.onclick = () => setZoom(shot, !canvas.classList.contains("enlarged"));
      viewer.showModal();
    });
  });
  viewer.querySelector(".close").addEventListener("click", () => viewer.close());
  viewer.addEventListener("click", event => {
    if (event.target === viewer) viewer.close();
  });
}
