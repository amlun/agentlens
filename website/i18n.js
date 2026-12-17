(() => {
  const STORAGE_KEY = "agentlens.lang";
  const catalogs = Object.create(null);
  let locale = "en";
  let readyPromise;

  // Same matching as Sweep's website: first supported tag in preference order.
  function matchTag(tag) {
    if (!tag) return null;
    const lower = String(tag).toLowerCase();
    if (lower === "zh" || lower.startsWith("zh-") || lower.startsWith("zh_")) return "zh";
    if (lower === "en" || lower.startsWith("en-") || lower.startsWith("en_")) return "en";
    return null;
  }

  function detectLocale() {
    const tags = [...(navigator.languages || []), navigator.language || ""];
    for (const tag of tags) {
      const matched = matchTag(tag);
      if (matched) return matched;
    }
    return "en";
  }

  function resolveLocale() {
    try {
      const saved = localStorage.getItem(STORAGE_KEY);
      if (saved === "zh" || saved === "en") return saved;
    } catch (_) {
      /* ignore storage failures */
    }
    return detectLocale();
  }

  function htmlLang(code) {
    return code === "zh" ? "zh-CN" : "en";
  }

  function t(key) {
    const active = catalogs[locale] || catalogs.en || {};
    if (Object.prototype.hasOwnProperty.call(active, key)) return active[key];
    const fallback = catalogs.en || {};
    if (Object.prototype.hasOwnProperty.call(fallback, key)) return fallback[key];
    return key;
  }

  function setMeta(selector, attr, key) {
    const node = document.querySelector(selector);
    if (!node) return;
    node.setAttribute(attr, t(key));
  }

  function applyAttributes(node) {
    const spec = node.getAttribute("data-i18n-attr");
    if (!spec) return;
    for (const part of spec.split(",")) {
      const trimmed = part.trim();
      if (!trimmed) continue;
      const splitAt = trimmed.indexOf(":");
      if (splitAt <= 0) continue;
      const attr = trimmed.slice(0, splitAt).trim();
      const key = trimmed.slice(splitAt + 1).trim();
      if (!attr || !key) continue;
      node.setAttribute(attr, t(key));
    }
  }

  function applyNode(node) {
    const key = node.getAttribute("data-i18n");
    if (key) node.textContent = t(key);
    applyAttributes(node);
  }

  function apply(nextLocale) {
    locale = nextLocale === "zh" ? "zh" : "en";
    document.documentElement.lang = htmlLang(locale);
    document.documentElement.dataset.locale = locale;
    document.title = t("site.meta.title");
    setMeta('meta[name="description"]', "content", "site.meta.description");
    setMeta('meta[property="og:title"]', "content", "site.meta.ogTitle");
    setMeta('meta[property="og:description"]', "content", "site.meta.ogDescription");

    document.querySelectorAll("[data-i18n], [data-i18n-attr]").forEach(applyNode);

    document.querySelectorAll("[data-lang]").forEach((button) => {
      const active = button.getAttribute("data-lang") === locale;
      button.setAttribute("aria-pressed", String(active));
      button.classList.toggle("is-active", active);
    });

    window.dispatchEvent(
      new CustomEvent("agentlens:locale", { detail: { locale } }),
    );
  }

  async function setLocale(nextLocale) {
    const code = nextLocale === "zh" ? "zh" : "en";
    try {
      localStorage.setItem(STORAGE_KEY, code);
    } catch (_) {
      /* ignore storage failures */
    }
    apply(code);
  }

  function bindSwitcher() {
    document.querySelectorAll("[data-lang]").forEach((button) => {
      button.addEventListener("click", () => {
        setLocale(button.getAttribute("data-lang"));
      });
    });
  }

  async function loadCatalogs() {
    const urls = {
      en: "i18n/locales/en.json",
      zh: "i18n/locales/zh.json",
    };
    const entries = await Promise.all(
      Object.entries(urls).map(async ([code, url]) => {
        const response = await fetch(url, { cache: "no-cache" });
        if (!response.ok) throw new Error("failed to load " + url);
        return [code, await response.json()];
      }),
    );
    for (const [code, data] of entries) catalogs[code] = data;
  }

  readyPromise = (async () => {
    locale = resolveLocale();
    document.documentElement.lang = htmlLang(locale);
    document.documentElement.dataset.locale = locale;
    await loadCatalogs();
    apply(locale);
    bindSwitcher();
    return locale;
  })();

  window.AgentLensI18n = {
    t: (key) => t(key),
    getLocale: () => locale,
    setLocale,
    whenReady: () => readyPromise,
  };
})();
