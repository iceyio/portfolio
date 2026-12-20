// Mascot controller: one per .mascot (templates/mascot.html).
// Unified SVG stage backed by a single deferred sprite atlas (static/mascot/atlas.webp).
(() => {
  const root = document.documentElement;
  if (root.classList.contains("lite") || root.classList.contains("save-data")) return;

  const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const finePointer = matchMedia("(hover: hover) and (pointer: fine)").matches;
  const clamp = (v, a, b) => Math.min(b, Math.max(a, v));

  const PAGES = {
    home: {
      greet: ["Hey! Welcome 👋", "Hi there! Scroll around~"],
      hover: ["Check out the projects!", "Scrolling along with you~", "Click me… gently!", "Built with Go + htmx!", "Need anything?"],
    },
    projects: {
      greet: ["Here's everything I built!", "Pick a project to explore~"],
      hover: ["Built from scratch!", "Which one's your favorite?", "Lots of late-night coding here~", "Click a card link to check it out!"],
    },
    skills: {
      greet: ["Tools of the trade!", "Always learning more~"],
      hover: ["From Rust to React!", "Full-stack + AI + Linux~", "Click me… gently!"],
    },
    blog: {
      greet: ["Notes & dev thoughts!", "Grab a coffee and read~"],
      hover: ["Pick a post to read!", "Fresh dev notes here~", "Short reads, no fluff!", "Click me… gently!"],
    },
  };
  const path = location.pathname;
  const pageKey = path === "/projects" ? "projects" : path === "/skills" ? "skills" : path === "/blog" ? "blog" : "home";
  const pageCopy = PAGES[pageKey];
  const HURT = ["Ow!! Hey!", "Watch the glasses! > <", "Bonk! That hurt!", "Ouch, easy there!", "Oof! > <"];
  const SECTIONS = [
    ["#projects", "Ooh, check these out!"],
    ["#skills", "Tools I build with daily~"],
    ["#commits", "Fresh off GitHub!"],
    ["#contact", "Say hi anytime!"],
  ];

  for (const el of document.querySelectorAll(".mascot")) mascot(el);

  const PROX = 240;

  function mascot(el) {
    const d = el.dataset;
    const atlas = el.querySelector("#m-atlas");

    const flipped = Boolean(el.querySelector(".m-flip"));
    const sx = flipped ? -1 : 1;
    const headGroup = el.querySelector(".m-head-group");
    const irisL = el.querySelector(".m-iris-l");
    const irisR = el.querySelector(".m-iris-r");
    const rig = el.querySelector(".m-rig");
    const hitArea = el.querySelector(".m-hit-area");
    const bubble = el.querySelector(".m-bubble");
    const bubbleText = el.querySelector(".m-bubble-text");

    const cs = getComputedStyle(el);
    const nums = (s) => s.trim().split(/\s+/).map(Number);
    const rawHit = cs.getPropertyValue("--hit").split(",").map(nums);
    const HIT = rawHit.map(([a, b, c, e]) => (flipped ? [1 - c, b, 1 - a, e] : [a, b, c, e]));
    const rawEyes = nums(cs.getPropertyValue("--eyes"));
    const EYES = flipped ? [1 - rawEyes[0], rawEyes[1]] : rawEyes;
    const NECK = nums(cs.getPropertyValue("--neck"));

    let rect = el.getBoundingClientRect();
    let resizeRaf = 0;
    const updateRect = () => {
      if (resizeRaf) return;
      resizeRaf = requestAnimationFrame(() => {
        resizeRaf = 0;
        rect = el.getBoundingClientRect();
      });
    };
    addEventListener("resize", updateRect, { passive: true });

    let ptr = null;
    let near = false, over = false, visible = true, raf = 0, last = 0, ready = false;
    const cur = { px: 0, py: 0, hx: 0, hy: 0, hr: 0 };
    const tgt = { ...cur };
    let lastHead = "", lastIris = "";

    // Defer atlas image download until idle after first paint.
    const revealMascot = () => {
      if (ready) return;
      ready = true;
      el.classList.remove("is-loading");
      if (!reduce) el.classList.add("m-idle");
      rect = el.getBoundingClientRect();
      setTimeout(() => { if (visible && !document.hidden) say(pick(pageCopy.greet, "g"), { ms: 3400, prio: 0 }); }, 600);
    };
    if (atlas && atlas.dataset.src) {
      const hydrate = () => {
        atlas.addEventListener("load", revealMascot, { once: true });
        atlas.addEventListener("error", () => el.remove(), { once: true });
        atlas.setAttribute("href", atlas.dataset.src);
        atlas.setAttributeNS("http://www.w3.org/1999/xlink", "href", atlas.dataset.src);
        setTimeout(revealMascot, 1200);
      };
      if ("requestIdleCallback" in window) requestIdleCallback(hydrate, { timeout: 600 });
      else setTimeout(hydrate, 150);
    } else {
      revealMascot();
    }

    // --- chat bubble controller
    const lastPick = {};
    const pick = (list, key) => {
      if (list.length <= 1) return list[0];
      let idx;
      do { idx = Math.floor(Math.random() * list.length); } while (idx === lastPick[key]);
      lastPick[key] = idx;
      return list[idx];
    };

    let bubbleTok = 0, bubblePrio = 0, bubbleTimer = 0, lastHoverBubble = -Infinity;
    function say(text, { ms = 3000, prio = 0, hurt = false } = {}) {
      if (!ready || !bubble || !bubbleText || prio < bubblePrio) return;
      const tok = ++bubbleTok;
      bubblePrio = prio;
      clearTimeout(bubbleTimer);
      const wasOpen = bubble.classList.contains("is-open");
      bubbleText.textContent = text;
      bubble.classList.remove("is-pop", "is-hurt");
      if (wasOpen) void bubble.offsetWidth;
      bubble.classList.add("is-open");
      if (hurt) bubble.classList.add("is-hurt");
      else if (wasOpen) bubble.classList.add("is-pop");
      bubbleTimer = setTimeout(() => {
        if (tok !== bubbleTok) return;
        bubblePrio = 0;
        bubble.classList.remove("is-open", "is-pop", "is-hurt");
      }, ms);
    }

    // --- eyes & mouth expressions with priority (hurt reaction prio 2 beats blink prio 1 & hover prio 0)
    let eyeTok = 0, eyePrio = 0;
    function eyes(frames, prio) {
      if (prio < eyePrio) return;
      const tok = ++eyeTok;
      eyePrio = prio;
      const step = (i) => {
        if (tok !== eyeTok) return;
        const [state, ms] = frames[i];
        d.eyes = state;
        if (ms) setTimeout(() => step(i + 1), ms);
        else eyePrio = 0;
      };
      step(0);
    }

    let mouthTok = 0, mouthLocked = false;
    function syncMouth() {
      if (!mouthLocked) d.mouth = over ? "open" : "smile";
    }
    function hurtMouth(ms) {
      const tok = ++mouthTok;
      mouthLocked = true;
      d.mouth = "hurt";
      setTimeout(() => {
        if (tok !== mouthTok) return;
        mouthLocked = false;
        syncMouth();
      }, ms);
    }

    let blinkTimer = 0;
    const scheduleBlink = (delay) => {
      clearTimeout(blinkTimer);
      if (document.hidden) return;
      blinkTimer = setTimeout(() => {
        if (ready && visible && !document.hidden) eyes([["half", 50], ["closed", 70], ["half", 50], ["open"]], 1);
        scheduleBlink(2500 + Math.random() * 3500);
      }, delay);
    };
    scheduleBlink(1800 + Math.random() * 2000);

    // --- scroll section reactions (one-shot per section)
    if ("IntersectionObserver" in window) {
      const seen = new Set();
      const secIO = new IntersectionObserver((entries) => {
        for (const e of entries) {
          if (!e.isIntersecting) continue;
          const match = SECTIONS.find(([sel]) => e.target.matches(sel));
          if (match && !seen.has(match[0])) {
            seen.add(match[0]);
            say(match[1], { ms: 3000, prio: 0 });
            secIO.unobserve(e.target);
          }
        }
      }, { threshold: 0.35 });
      for (const [sel] of SECTIONS) {
        const target = document.querySelector(sel);
        if (target) secIO.observe(target);
      }
    }

    // --- pointer -> targets (uses cached rect since .mascot is position: fixed)
    function aim(r) {
      const wasOver = over;
      if (!ptr || !r.width || !r.height) {
        near = over = false;
        for (const k in tgt) tgt[k] = 0;
      } else {
        const [x, y] = ptr;
        const fx = (x - r.left) / r.width, fy = (y - r.top) / r.height;
        over = HIT.some(([a, b, c, e]) => fx >= a && fx <= c && fy >= b && fy <= e);
        const gap = Math.hypot(Math.max(r.left - x, 0, x - r.right), Math.max(r.top - y, 0, y - r.bottom));
        near = over || gap < PROX * (near ? 1.15 : 1);
        const ex = x - (r.left + EYES[0] * r.width), ey = y - (r.top + EYES[1] * r.height);
        const len = Math.hypot(ex, ey) || 1;
        const reach = Math.min(1, len / (r.height * 0.5));
        tgt.px = (ex / len) * reach;
        tgt.py = (ey / len) * reach;
        const a = near && !reduce ? 1 : 0;
        const nx = clamp(ex / (r.width * 2), -1, 1), ny = clamp(ey / r.height, -1, 1);
        tgt.hx = a * nx * 36;
        tgt.hy = a * ny * 18;
        tgt.hr = a * nx * 4;
      }
      if (over !== wasOver) {
        syncMouth();
        if (over) {
          const now = performance.now();
          if (now - lastHoverBubble > 3500) {
            lastHoverBubble = now;
            say(pick(pageCopy.hover, "h"), { ms: 2800, prio: 1 });
          }
        }
      }
    }

    function applyTransforms() {
      const ht = `translate(${(sx * cur.hx).toFixed(2)} ${cur.hy.toFixed(2)}) rotate(${(sx * cur.hr).toFixed(2)} ${NECK[0]} ${NECK[1]})`;
      if (ht !== lastHead) {
        headGroup.setAttribute("transform", ht);
        lastHead = ht;
      }
      const it = `translate(${(sx * cur.px * 42).toFixed(2)} ${(cur.py * 17).toFixed(2)})`;
      if (it !== lastIris) {
        irisL.setAttribute("transform", it);
        irisR.setAttribute("transform", it);
        lastIris = it;
      }
    }

    function frame(now) {
      raf = 0;
      const dt = Math.min(64, now - (last || now - 16));
      last = now;
      aim(rect);
      const k = reduce ? 1 : 1 - Math.exp(-dt / 90);
      let moving = false;
      for (const key in cur) {
        cur[key] += (tgt[key] - cur[key]) * k;
        if (Math.abs(tgt[key] - cur[key]) > 0.002) moving = true;
        else cur[key] = tgt[key];
      }
      applyTransforms();
      if (moving && visible && !document.hidden) raf = requestAnimationFrame(frame);
      else last = 0;
    }
    const wake = () => { if (!raf && visible && !document.hidden) raf = requestAnimationFrame(frame); };

    if (finePointer) {
      addEventListener("pointermove", (e) => {
        if (e.pointerType === "touch") return;
        ptr = [e.clientX, e.clientY];
        wake();
      }, { passive: true });
      addEventListener("mouseout", (e) => { if (!e.relatedTarget) { ptr = null; wake(); } });
    }

    const onClick = (e) => {
      const r = el.getBoundingClientRect();
      rect = r;
      const fx = (e.clientX - r.left) / r.width, fy = (e.clientY - r.top) / r.height;
      if (!HIT.some(([a, b, c, f]) => fx >= a && fx <= c && fy >= b && fy <= f)) return;
      eyes([["hurt", 650], ["open"]], 2);
      hurtMouth(650);
      say(pick(HURT, "c"), { ms: 2000, prio: 2, hurt: true });
      if (!reduce) {
        el.classList.remove("m-bounce");
        void rig.getBoundingClientRect();
        el.classList.add("m-bounce");
      }
    };
    (hitArea || el).addEventListener("pointerdown", onClick);
    rig.addEventListener("animationend", (e) => {
      if (e.animationName === "m-jump") el.classList.remove("m-bounce");
    });

    document.addEventListener("visibilitychange", () => {
      const off = !visible || document.hidden;
      el.classList.toggle("m-off", off);
      if (document.hidden) clearTimeout(blinkTimer);
      else {
        scheduleBlink(1500 + Math.random() * 2000);
        wake();
      }
    });

    new IntersectionObserver(([e]) => {
      visible = e.isIntersecting;
      el.classList.toggle("m-off", !visible || document.hidden);
      wake();
    }).observe(el);
  }
})();
