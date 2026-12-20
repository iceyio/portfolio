const root = document.documentElement;
const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
const lite = reduce || root.classList.contains("lite");
const saveData = root.classList.contains("save-data");

// Scroll effect: cross-fades the background to its blurred copy and gently dims it over scroll.
const bg = document.querySelector(".hero-bg");
const bgBlur = document.querySelector(".hero-bg-blur");
const scrollCue = document.querySelector(".scroll-cue");
if (bg && bgBlur && !lite && !saveData) {
  let raf = 0, vh = innerHeight || 800, settled = false;
  addEventListener("resize", () => { vh = innerHeight || 800; settled = false; }, { passive: true });
  const update = () => {
    raf = 0;
    const y = scrollY;
    if (scrollCue) scrollCue.classList.toggle("is-off", y > 80);
    const p = Math.max(0, y / vh);
    if (p >= 1.5) {
      if (!settled) {
        bgBlur.style.opacity = "1";
        bg.style.opacity = "0.6";
        settled = true;
      }
      return;
    }
    settled = false;
    bgBlur.style.opacity = Math.min(1, p / 0.6).toFixed(3);
    bg.style.opacity = (1 - 0.4 * Math.min(1, p / 1.5)).toFixed(3);
  };
  addEventListener("scroll", () => { if (!raf) raf = requestAnimationFrame(update); }, { passive: true });
  update();
} else if (scrollCue && lite) {
  scrollCue.classList.add("is-off");
}

// Fade-in: all non-.enter components start hidden and transition in cleanly on load and as they enter the viewport.
if (!lite) {
  const step = 70;
  const io = new IntersectionObserver((entries) => {
    let idx = 0;
    for (const e of entries) {
      if (!e.isIntersecting) continue;
      e.target.style.transitionDelay = `${idx++ * step}ms`;
      e.target.classList.add("in");
      io.unobserve(e.target);
    }
  }, { rootMargin: "0px" });
  const watch = (scope) => {
    const els = [...scope.querySelectorAll(
      ".col section > h2, .col section > p, .sec-head, .cards-bar, .post-row, .more, .card, .skill-group, .skills-summary, .timeline, .timeline li, .heatmap, .contact-hero, .foot"
    )].filter((el) => !el.closest(".enter"));
    for (const el of els) el.classList.add("reveal");
    if (els.length) requestAnimationFrame(() => requestAnimationFrame(() => els.forEach((el) => io.observe(el))));
  };
  watch(document);
  document.body.addEventListener("htmx:afterSwap", (e) => watch(e.detail.target));
}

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
  if (form && form.id === "contact-form" && !validateContact(form)) {
    e.preventDefault();
    e.stopImmediatePropagation();
  }
}, true);
document.addEventListener("htmx:beforeRequest", (e) => {
  const form = e.target;
  if (form && form.id === "contact-form" && !validateContact(form)) e.preventDefault();
});
document.addEventListener("input", (e) => {
  const field = e.target.closest && e.target.closest(".field.has-hint");
  if (field) field.classList.remove("has-hint");
});
const showContactNetworkError = (e) => {
  const el = e.target;
  if (!el) return;
  if (el.id === "contact-form") {
    let err = el.querySelector(".form-err");
    if (!err) {
      err = document.createElement("p");
      err.className = "form-err";
      err.setAttribute("role", "alert");
      el.insertBefore(err, el.querySelector('button[type="submit"]'));
    }
    err.textContent = "Could not reach the server. Please check your connection and try again.";
    return;
  }
  if (e.type === "htmx:responseError") {
    const status = e.detail && e.detail.xhr ? e.detail.xhr.status : 0;
    if (status > 0 && status < 500) return;
  }
  retryFragment(el);
};
document.addEventListener("htmx:sendError", showContactNetworkError);
document.addEventListener("htmx:timeout", showContactNetworkError);
document.addEventListener("htmx:responseError", showContactNetworkError);

// Smart back button on blog posts: return to / if opened from the homepage, otherwise /blog.
const back = document.querySelector("a[data-back]");
if (back && document.referrer) {
  try {
    const ref = new URL(document.referrer);
    if (ref.origin === location.origin && (ref.pathname === "/" || ref.pathname === "/blog")) {
      back.href = ref.pathname;
    }
  } catch {}
}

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
  dock.addEventListener("click", (e) => {
    const a = e.target.closest("a");
    if (!a || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
    let url;
    try { url = new URL(a.href, location.href); } catch { return; }
    if (url.origin !== location.origin) return;
    if (a.getAttribute("aria-current") === "page" || url.pathname === location.pathname) {
      e.preventDefault();
      scrollTo({ top: 0, behavior: reduce ? "auto" : "smooth" });
      return;
    }
    if (navigating) {
      e.preventDefault();
      return;
    }
    navigating = true;
    dock.classList.add("is-navigating");
    navTimer = setTimeout(resetNav, 1500);
  });
}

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
