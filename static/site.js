const root = document.documentElement;
const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
const lite = reduce || root.classList.contains("lite");
const saveData = root.classList.contains("save-data");

// Keep scroll anchored on footer/lower sections if async HTMX fragments above change height.
document.body.addEventListener("htmx:beforeSwap", (e) => {
  const el = e.detail && e.detail.target;
  if (!el || !el.matches('[hx-get="/commits"], [hx-get="/contributions"]')) return;
  el._preH = el.offsetHeight;
  el._above = el.getBoundingClientRect().top < 0;
});
document.body.addEventListener("htmx:afterSwap", (e) => {
  const el = e.detail && e.detail.target;
  if (!el || !el._above || typeof el._preH !== "number") return;
  const delta = el.offsetHeight - el._preH;
  delete el._preH;
  delete el._above;
  if (delta) scrollBy({ top: delta, behavior: "instant" });
});

// Packet-loss resilient retries for lazy HTMX sections (/commits, /contributions).
const BACKOFF = [1000, 2500, 5000];
const retryFragment = (el) => {
  if (!el || !el.matches('[hx-get="/commits"], [hx-get="/contributions"]')) return;
  const tries = Number(el.dataset.retries || "0");
  if (tries < BACKOFF.length) {
    el.dataset.retries = String(tries + 1);
    const delay = BACKOFF[tries] + Math.floor(Math.random() * 400);
    const fire = () => {
      if (!document.body.contains(el)) return;
      if (navigator.onLine === false) {
        addEventListener("online", () => window.htmx && htmx.trigger(el, "retry"), { once: true });
        return;
      }
      if (window.htmx) htmx.trigger(el, "retry");
    };
    setTimeout(fire, delay);
    return;
  }
  const tag = el.tagName === "OL" ? "li" : "p";
  el.innerHTML = `<${tag} class="empty">Unable to load right now. <button type="button" class="retry-btn">Retry</button></${tag}>`;
};
document.addEventListener("click", (e) => {
  const btn = e.target.closest && e.target.closest(".retry-btn");
  if (!btn) return;
  const target = btn.closest("[hx-get]");
  if (!target) return;
  target.dataset.retries = "0";
  const tag = target.tagName === "OL" ? "li" : "p";
  target.innerHTML = `<${tag} class="empty">Retrying…</${tag}>`;
  if (window.htmx) htmx.trigger(target, "retry");
});

// Custom white field hints for the contact form (replaces native browser validation popups).
function validateContact(form) {
  for (const f of form.querySelectorAll(".field.has-hint")) f.classList.remove("has-hint");
  const show = (input, msg) => {
    const field = input.closest(".field");
    const hint = field && field.querySelector(".field-hint");
    if (hint) {
      hint.textContent = msg;
      field.classList.add("has-hint");
    }
    input.focus();
    return false;
  };
  const name = form.querySelector('input[name="name"]');
  const email = form.querySelector('input[name="email"]');
  const msg = form.querySelector('textarea[name="message"]');
  if (name && !name.value.trim()) return show(name, "Please enter your name");
  if (email) {
    const v = email.value.trim();
    if (!v) return show(email, "Please enter your email");
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v)) return show(email, "Please enter a valid email");
  }
  if (msg && !msg.value.trim()) return show(msg, "Please write a message");
  return true;
}

document.addEventListener("submit", (e) => {
  const form = e.target;
  if (form && form.id === "contact-form" && (!validateContact(form) || holdForTurnstile(form))) {
    e.preventDefault();
    e.stopImmediatePropagation();
  }
}, true);
document.addEventListener("input", (e) => {
  const field = e.target.closest && e.target.closest(".field.has-hint");
  if (field) field.classList.remove("has-hint");
});
const setFormError = (form, msg) => {
  let err = form.querySelector(".form-err");
  if (!err) {
    err = document.createElement("p");
    err.className = "form-err";
    err.setAttribute("role", "alert");
    form.insertBefore(err, form.querySelector('button[type="submit"]'));
  }
  err.textContent = msg;
};
const stopSending = (form) => {
  delete form.dataset.verifying;
  form.classList.remove("htmx-request");
};
const resetTurnstile = (form) => {
  const box = form && form.querySelector(".cf-turnstile[data-widget]");
  if (box && window.turnstile) {
    box.classList.remove("show");
    turnstile.reset(box.dataset.widget);
  }
};
const showContactNetworkError = (e) => {
  const el = e.target;
  if (!el) return;
  if (el.id === "contact-form") {
    stopSending(el);
    resetTurnstile(el);
    setFormError(el, "Could not reach the server. Please check your connection and try again.");
    return;
  }
  if (e.type === "htmx:responseError") {
    const status = e.detail && e.detail.xhr ? e.detail.xhr.status : 0;
    if (status > 0 && status < 500) return;
  }
  retryFragment(el);
};
// Turnstile: the script preloads on first focus in the contact form, the check runs only when Send is
// pressed, and the widget stays hidden unless Cloudflare needs the visitor to click it.
let turnstileWaiting = null; // form that pressed Send before the script finished loading
const loadTurnstile = () => {
  if (document.getElementById("cf-turnstile-js")) return;
  const s = document.createElement("script");
  s.id = "cf-turnstile-js";
  s.async = true;
  s.src = "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit&onload=onTurnstileLoad";
  s.onerror = () => {
    s.remove();
    const waiting = turnstileWaiting;
    turnstileWaiting = null;
    if (waiting) {
      stopSending(waiting);
      setFormError(waiting, "Could not load the verification check. Please check your connection or ad blocker and try again.");
    }
  };
  document.head.appendChild(s);
};
const renderTurnstile = () => {
  const box = document.querySelector("#contact-form .cf-turnstile");
  if (!box || !window.turnstile || box.dataset.widget) return box;
  const form = box.closest("form");
  box.dataset.widget = turnstile.render(box, {
    sitekey: box.dataset.sitekey,
    theme: "dark",
    size: "flexible",
    appearance: "interaction-only",
    execution: "execute",
    "before-interactive-callback": () => {
      box.classList.add("show");
      form.classList.remove("htmx-request"); // waiting on the visitor's click, not sending
    },
    callback: () => {
      if (!form.dataset.verifying) return; // e.g. a background token refresh, not a Send
      stopSending(form);
      form.requestSubmit();
    },
    "expired-callback": () => {
      stopSending(form);
      resetTurnstile(form);
    },
    "error-callback": () => {
      stopSending(form);
      resetTurnstile(form);
      setFormError(form, "Could not verify you are human. Please try again.");
      return true;
    },
  });
  return box;
};
const runTurnstile = (form) => {
  if (!window.turnstile) {
    turnstileWaiting = form;
    loadTurnstile();
    return;
  }
  turnstile.execute(renderTurnstile());
};
window.onTurnstileLoad = () => {
  renderTurnstile();
  if (turnstileWaiting) runTurnstile(turnstileWaiting);
  turnstileWaiting = null;
};
// True when the send must wait for a Turnstile token; starts the check if it is not running.
function holdForTurnstile(form) {
  const token = form.querySelector('[name="cf-turnstile-response"]');
  if (!form.querySelector(".cf-turnstile") || (token && token.value)) return false;
  if (!form.dataset.verifying) {
    form.dataset.verifying = "1";
    form.classList.add("htmx-request"); // shows "Sending…" while the check runs
    runTurnstile(form);
  }
  return true;
}
document.addEventListener("focusin", (e) => {
  const form = e.target.closest && e.target.closest("#contact-form");
  if (form && form.querySelector(".cf-turnstile")) loadTurnstile();
});
// Each form swap (error, "Send another") brings an empty widget box; tokens are single-use anyway.
document.body.addEventListener("htmx:beforeSwap", (e) => {
  const target = e.detail && e.detail.target;
  if (!target || target.id !== "contact-form") return;
  const box = target.querySelector(".cf-turnstile[data-widget]");
  if (box && window.turnstile) {
    turnstile.remove(box.dataset.widget);
    delete box.dataset.widget;
  }
});
document.body.addEventListener("htmx:afterSwap", (e) => {
  const target = e.detail && e.detail.target;
  if (target && (target.id === "contact-form" || (target.querySelector && target.querySelector("#contact-form")))) {
    renderTurnstile();
  }
});
document.addEventListener("htmx:sendError", showContactNetworkError);
document.addEventListener("htmx:timeout", showContactNetworkError);
document.addEventListener("htmx:responseError", showContactNetworkError);

// Smart back button on blog posts: return to / if opened from the homepage, otherwise /blog.
const setBack = (from) => {
  const back = document.querySelector("a[data-back]");
  if (back && (from === "/" || from === "/blog")) back.href = from;
};
let herePath = location.pathname;
try {
  const ref = new URL(document.referrer);
  if (ref.origin === location.origin) setBack(ref.pathname);
} catch {}

// Boosted links (hx-boost in layout.html) swap #page only, so update what lives outside it.
const pageChanged = () => {
  const path = location.pathname;
  const wasPost = root.classList.contains("show-scrollbar");
  const isPost = path.startsWith("/blog/");
  root.classList.add("in-site");
  root.classList.toggle("show-scrollbar", isPost);
  document.getElementById("page").classList.toggle("page-sub", path !== "/");
  for (const a of document.querySelectorAll(".dock a")) {
    if (a.pathname === (isPost ? "/blog" : path)) a.setAttribute("aria-current", "page");
    else a.removeAttribute("aria-current");
  }
  setBack(herePath);
  herePath = path;
  document.querySelector("main").focus({ preventScroll: true });
  dispatchEvent(new Event("pagechange"));
  if (wasPost && !isPost) dispatchEvent(new Event("resize")); // the mascot was hidden and could not measure itself
};
document.body.addEventListener("htmx:afterSwap", (e) => {
  if (e.target.id === "page") pageChanged();
});
document.body.addEventListener("htmx:historyRestore", pageChanged);
// Drop the live Turnstile widget before htmx saves the page, or going back restores a dead one.
document.body.addEventListener("htmx:beforeHistorySave", () => {
  const box = document.querySelector(".cf-turnstile[data-widget]");
  if (!box) return;
  if (window.turnstile) turnstile.remove(box.dataset.widget);
  delete box.dataset.widget;
  box.classList.remove("show");
  box.replaceChildren();
});
// Fall back to a normal page load when a boosted one fails, or when a deploy changed the CSS.
const isLink = (el) => el instanceof HTMLAnchorElement;
document.body.addEventListener("htmx:beforeSwap", (e) => {
  const { elt, xhr } = e.detail;
  const css = document.querySelector('link[rel="stylesheet"]').getAttribute("href");
  if (!e.detail.boosted || !isLink(elt) || (xhr.status < 400 && xhr.responseText.includes(css))) return;
  e.preventDefault();
  location.assign(elt.href);
});
for (const type of ["htmx:sendError", "htmx:timeout"]) {
  document.addEventListener(type, (e) => { if (isLink(e.target)) location.assign(e.target.href); });
}
document.addEventListener("htmx:historyCacheMissLoadError", () => location.reload());

// Dock guard: ignore clicks on the active page and prevent rapid spam navigation clicks.
const dock = document.querySelector(".dock");
if (dock) {
  let navigating = false, navTimer = 0;
  const resetNav = () => {
    navigating = false;
    clearTimeout(navTimer);
    dock.classList.remove("is-navigating");
  };
  addEventListener("pageshow", resetNav);
  addEventListener("pagechange", resetNav);
  // Capture, so a blocked click never reaches htmx on the link itself.
  dock.addEventListener("click", (e) => {
    const a = e.target.closest("a");
    if (!a || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
    let url;
    try { url = new URL(a.href, location.href); } catch { return; }
    if (url.origin !== location.origin) return;
    if (a.getAttribute("aria-current") === "page" || url.pathname === location.pathname) {
      e.preventDefault();
      e.stopPropagation();
      scrollTo({ top: 0, behavior: reduce ? "auto" : "smooth" });
      return;
    }
    if (navigating) {
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    navigating = true;
    dock.classList.add("is-navigating");
    navTimer = setTimeout(resetNav, 1500);
  }, true);
}

// Mark internal page navigations so the next page can skip the startup black fade-in.
document.addEventListener("click", (e) => {
  const a = e.target.closest && e.target.closest("a[href]");
  if (!a || e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0 || a.target === "_blank") return;
  try {
    const u = new URL(a.href, location.href);
    if (u.origin === location.origin && u.pathname !== location.pathname) sessionStorage.setItem("nav", "1");
  } catch {}
});

// Adaptive hover/touch prefetch for dock and blog post links on capable connections.
const conn = navigator.connection;
if (!lite && !saveData && !(conn && /2g/.test(conn.effectiveType || ""))) {
  const prefetched = new Set([location.pathname]);
  let hoverTimer = 0;
  const prefetch = (href) => {
    try {
      const u = new URL(href, location.href);
      if (u.origin !== location.origin || prefetched.has(u.pathname)) return;
      prefetched.add(u.pathname);
      const link = document.createElement("link");
      link.rel = "prefetch";
      link.as = "document";
      link.href = u.pathname;
      document.head.appendChild(link);
    } catch {}
  };
  document.addEventListener("pointerenter", (e) => {
    const a = e.target.closest && e.target.closest(".dock a, .post-row");
    if (!a) return;
    clearTimeout(hoverTimer);
    hoverTimer = setTimeout(() => prefetch(a.href), 65);
  }, true);
  document.addEventListener("pointerleave", (e) => {
    if (e.target.closest && e.target.closest(".dock a, .post-row")) clearTimeout(hoverTimer);
  }, true);
  document.addEventListener("touchstart", (e) => {
    const a = e.target.closest && e.target.closest(".dock a, .post-row");
    if (a) prefetch(a.href);
  }, { passive: true });
}

// Register Service Worker on idle after load so it never competes with critical paint.
if ("serviceWorker" in navigator) {
  addEventListener("load", () => {
    const reg = () => navigator.serviceWorker.register("/sw.js").catch(() => {});
    if ("requestIdleCallback" in window) requestIdleCallback(reg, { timeout: 2000 });
    else setTimeout(reg, 800);
  }, { once: true });
}

// Custom hover/tap popover for the GitHub contribution heatmap.
let hmCell = null, hmTip = null, hmHideTimer = 0, hmPinned = false, hmLastPtr = "";
const setHmTipText = (tip, raw) => {
  const text = raw.trim().replace(/\.$/, "");
  const sep = text.indexOf(" on ");
  if (sep > 0) {
    const strong = document.createElement("strong");
    strong.textContent = text.slice(0, sep);
    const span = document.createElement("span");
    span.textContent = text.slice(sep);
    tip.replaceChildren(strong, span);
    return;
  }
  tip.textContent = text;
};
const hideHmTip = () => {
  clearTimeout(hmHideTimer);
  hmHideTimer = 0;
  if (hmCell) hmCell.classList.remove("is-active");
  if (hmTip) {
    hmTip.classList.remove("is-open");
    hmTip.setAttribute("aria-hidden", "true");
  }
  hmCell = null;
  hmTip = null;
  hmPinned = false;
};
const showHmTip = (cell, pin) => {
  clearTimeout(hmHideTimer);
  hmHideTimer = 0;
  const hm = cell.closest(".heatmap");
  const tip = hm && hm.querySelector(".hm-tip");
  const raw = cell.dataset.tip;
  if (!hm || !tip || !raw) return;
  if (hmCell && hmCell !== cell) hmCell.classList.remove("is-active");
  if (hmTip && hmTip !== tip) {
    hmTip.classList.remove("is-open");
    hmTip.setAttribute("aria-hidden", "true");
  }
  hmCell = cell;
  hmTip = tip;
  hmPinned = Boolean(pin);
  cell.classList.toggle("is-active", hmPinned);
  setHmTipText(tip, raw);

  const hmRect = hm.getBoundingClientRect();
  const cellRect = cell.getBoundingClientRect();
  const scale = hm.offsetWidth ? hmRect.width / hm.offsetWidth : 1;
  const x = (cellRect.left + cellRect.width / 2 - hmRect.left) / scale - hm.clientLeft;
  const y = (cellRect.top - hmRect.top) / scale - hm.clientTop;
  const tipW = tip.offsetWidth;
  const pad = 6;
  const maxLeft = Math.max(pad, hm.clientWidth - tipW - pad);
  const tipLeft = Math.max(pad, Math.min(x - tipW / 2, maxLeft));
  const arrowX = Math.max(12, Math.min(x - tipLeft, tipW - 12));
  tip.style.left = `${tipLeft}px`;
  tip.style.top = `${y}px`;
  tip.style.setProperty("--arrow-x", `${arrowX}px`);
  tip.setAttribute("aria-hidden", "false");
  tip.classList.add("is-open");
};

document.addEventListener("pointerdown", (e) => {
  hmLastPtr = e.pointerType || "";
}, { passive: true });
document.addEventListener("pointerover", (e) => {
  if (e.pointerType === "touch") return;
  const cell = e.target.closest && e.target.closest(".hm-grid .hm-cell");
  if (cell) showHmTip(cell, false);
});
document.addEventListener("pointerout", (e) => {
  if (e.pointerType === "touch" || !hmCell) return;
  const cell = e.target.closest && e.target.closest(".hm-grid .hm-cell");
  if (cell !== hmCell) return;
  const to = e.relatedTarget;
  if (to && to.closest && to.closest(".hm-grid .hm-cell")) return;
  if (to && to.closest && to.closest(".hm-grid") && !(to.classList && to.classList.contains("hm-pad"))) {
    hmHideTimer = setTimeout(hideHmTip, 60);
    return;
  }
  hideHmTip();
});
document.addEventListener("click", (e) => {
  if ((e.pointerType || hmLastPtr) !== "touch") return;
  const cell = e.target.closest && e.target.closest(".hm-grid .hm-cell");
  if (cell) {
    if (hmPinned && hmCell === cell) hideHmTip();
    else showHmTip(cell, true);
    return;
  }
  if (hmPinned) hideHmTip();
});
document.addEventListener("scroll", (e) => {
  if (hmTip && e.target && e.target.classList && e.target.classList.contains("hm-scroll")) hideHmTip();
}, { capture: true, passive: true });
addEventListener("resize", () => {
  if (hmTip) hideHmTip();
}, { passive: true });
