// Without JavaScript all three views are visible and each screenshot links to its file.
function t(key, fallback) {
  if (window.AgentLensI18n && typeof window.AgentLensI18n.t === "function") {
    const value = window.AgentLensI18n.t(key);
    if (value && value !== key) return value;
  }
  return fallback;
}

// Keep the original Chinese picture markup as the static fallback.
function pictureAsset(shot) {
  const source = [...shot.querySelectorAll("source[data-en-image]")].find(
    (source) => window.matchMedia(source.media).matches,
  );
  return source ? source.srcset : shot.querySelector("img").src;
}

function syncScreenshotLocale() {
  const english = window.AgentLensI18n?.getLocale() === "en";
  for (const node of document.querySelectorAll("[data-en-image]")) {
    const attribute = node.tagName === "SOURCE" ? "srcset" : "src";
    node.dataset.zhImage ??= node.getAttribute(attribute);
    const path = english ? node.dataset.enImage : node.dataset.zhImage;
    if (node.getAttribute(attribute) !== path) node.setAttribute(attribute, path);
  }
  document.querySelectorAll(".shot").forEach((shot) => {
    shot.href = pictureAsset(shot);
  });
}

let activeShot;

function initGallery() {
  syncScreenshotLocale();
  const tabs = document.querySelector(".tabs");
  const panels = [...document.querySelectorAll(".panel")];
  if (!tabs || !panels.length) return;

  function selectView(index) {
    panels.forEach((panel, i) => {
      const selected = i === index;
      const tab = tabs.children[i];
      if (!tab) return;
      tab.setAttribute("aria-selected", String(selected));
      tab.tabIndex = selected ? 0 : -1;
      panel.hidden = !selected;
    });
  }

  function syncTabLabels() {
    panels.forEach((panel, i) => {
      const heading = panel.querySelector("h3");
      const tab = tabs.children[i];
      if (heading && tab) tab.textContent = heading.textContent;
    });
  }

  if (!tabs.dataset.ready) {
    panels.forEach((panel, i) => {
      const heading = panel.querySelector("h3");
      const tab = document.createElement("button");
      tab.textContent = heading ? heading.textContent : panel.id;
      tab.id = panel.id + "-tab";
      tab.type = "button";
      tab.setAttribute("role", "tab");
      tab.setAttribute("aria-controls", panel.id);
      tab.addEventListener("click", () => selectView(i));
      tab.addEventListener("keydown", (event) => {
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
      if (heading) heading.hidden = true;
      panel.setAttribute("role", "tabpanel");
      panel.setAttribute("aria-labelledby", tab.id);
    });
    tabs.dataset.ready = "1";
    tabs.hidden = false;
    selectView(0);
  } else {
    syncTabLabels();
  }

  const viewer = document.querySelector("dialog");
  if (!viewer || typeof viewer.showModal !== "function") return;
  const canvas = viewer.querySelector(".canvas");
  const resize = viewer.querySelector(".resize");
  if (!canvas || !resize) return;

  function setZoom(shot, enlarged) {
    const img = canvas.querySelector("img");
    canvas.classList.toggle("enlarged", enlarged);
    resize.textContent = enlarged
      ? t("site.viewer.fit", "适应窗口")
      : t("site.viewer.enlarge", "放大细节");
    if (enlarged && img) {
      // Focus the relevant evidence, at least one CSS pixel per app point.
      const width = Math.min(
        img.naturalWidth,
        Math.max(img.naturalWidth / 2, canvas.clientWidth * 1.6),
      );
      canvas.style.setProperty("--zoom-width", width + "px");
      canvas.scrollLeft =
        img.clientWidth * (shot.dataset.x || 0.5) - canvas.clientWidth / 2;
      canvas.scrollTop =
        img.clientHeight * (shot.dataset.y || 0.5) - canvas.clientHeight / 2;
    }
  }

  if (!viewer.dataset.ready) {
    document.querySelectorAll(".shot").forEach((shot) => {
      const original = shot.querySelector("img");
      if (!original) return;
      original.addEventListener("load", () => {
        shot.href = pictureAsset(shot);
      });
      if (original.currentSrc) shot.href = pictureAsset(shot);
      shot.addEventListener("click", (event) => {
        if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
        if (!original.naturalWidth) return;
        event.preventDefault();
        viewer.querySelector("strong").textContent = shot.dataset.title;
        activeShot = shot;
        const img = new Image();
        img.alt = original.alt;
        img.src = pictureAsset(shot);
        canvas.replaceChildren(img);
        setZoom(shot, false);
        viewer.addEventListener(
          "close",
          () => {
            activeShot = undefined;
            canvas.replaceChildren();
            shot.focus({ preventScroll: true });
          },
          { once: true },
        );
        resize.onclick = () =>
          setZoom(shot, !canvas.classList.contains("enlarged"));
        viewer.showModal();
      });
    });
    viewer.querySelector(".close").addEventListener("click", () => viewer.close());
    viewer.addEventListener("click", (event) => {
      if (event.target === viewer) viewer.close();
    });
    viewer.dataset.ready = "1";
  } else if (activeShot) {
    const img = canvas.querySelector("img");
    img.alt = activeShot.querySelector("img").alt;
    viewer.querySelector("strong").textContent = activeShot.dataset.title;
    const asset = new URL(pictureAsset(activeShot), document.baseURI).href;
    if (img.src !== asset) {
      const shot = activeShot;
      img.addEventListener("load", () => {
        if (activeShot === shot && canvas.contains(img) && canvas.classList.contains("enlarged")) {
          setZoom(shot, true);
        }
      }, { once: true });
      img.src = asset;
    }
    resize.textContent = canvas.classList.contains("enlarged")
      ? t("site.viewer.fit", "适应窗口")
      : t("site.viewer.enlarge", "放大细节");
  }
}

function start() {
  const ready =
    window.AgentLensI18n && typeof window.AgentLensI18n.whenReady === "function"
      ? window.AgentLensI18n.whenReady()
      : Promise.resolve();
  ready.then(initGallery).catch(initGallery);
  window.addEventListener("agentlens:locale", initGallery);
}

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", start);
} else {
  start();
}
