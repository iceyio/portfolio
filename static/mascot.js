// Mascot controller: one per .mascot (templates/mascot.html).
// Unified SVG stage backed by a single deferred sprite atlas (static/mascot/atlas.webp).
(() => {
  const root = document.documentElement;
  if (root.classList.contains("lite") || root.classList.contains("save-data")) return;

  const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const finePointer = matchMedia("(hover: hover) and (pointer: fine)").matches;
  const clamp = (v, a, b) => Math.min(b, Math.max(a, v));

  // Decoding and animating the mascot during the page fade drops frames on slow devices, so both wait for it to end.
  const entranceDone = Promise.allSettled(
    document.getAnimations().filter((a) => /^(enter|enter-nav|fade-in)$/.test(a.animationName)).map((a) => a.finished));

  const PAGES = {
    home: {
      greet: ["Hey! Welcome 👋", "Hi there! Scroll around~"],
      hover: ["Check out the projects!", "Scrolling along with you~", "Click or drag me!", "Built with Go + htmx!", "Need anything?"],
    },
    projects: {
      greet: ["Here's everything I built!", "Pick a project to explore~"],
      hover: ["Built from scratch!", "Which one's your favorite?", "Lots of late-night coding here~", "Click a card link to check it out!"],
    },
    blog: {
      greet: ["Notes & dev thoughts!", "Grab a coffee and read~"],
      hover: ["Pick a post to read!", "Fresh dev notes here~", "Short reads, no fluff!", "Click or drag me!"],
    },
  };
  const path = location.pathname;
  const pageKey = path === "/projects" ? "projects" : path === "/blog" ? "blog" : "home";
  const pageCopy = PAGES[pageKey];
  const HURT = ["Ow!! Hey!", "Watch the glasses! > <", "Bonk! That hurt!", "Ouch, easy there!", "Oof! > <"];
  const HIT_COUNT = [
    (n) => `Hits from everyone: ${n}!`,
    (n) => `Global bonk counter: ${n} > <`,
    (n) => `Total bonks so far: ${n}. I'm counting!`,
  ];
  const HIT_COUNT_CHANCE = 0.4;
  const GRAB = ["Whoa!! Put me down!", "Hey, watch the glasses!", "I'm not a plushie!!", "Waaah, too high!"];
  const DROP = ["Oof, soft landing!", "Ooh, nice view here~", "New spot, I like it!", "Safe and sound!"];
  const FLING = ["Waaaaah!! See ya—", "Okay okay, I'll leave!!", "Wheeeeee—!", "Team Rocket blasting off—"];
  const SECTIONS = [
    ["#projects", "Ooh, check these out!"],
    ["#commits", "Fresh off GitHub!"],
    ["#contact", "Say hi anytime!"],
  ];

  const PROX = 240;
  const HOLD_MS = 180;
  const DRAG_PX = 6;
  const FLING_SPEED = 950;
  const EDGE_FLING_SPEED = 650;
  const GRAVITY_FLING = 1900;
  const POS_KEY = "mascot-pos";

  const loadPos = () => {
    try {
      const raw = sessionStorage.getItem(POS_KEY);
      if (!raw) return null;
      const p = JSON.parse(raw);
      return p && Number.isFinite(p.x) && Number.isFinite(p.y) ? p : null;
    } catch { return null; }
  };
  const savePos = (x, y, facingRight) => {
    try { sessionStorage.setItem(POS_KEY, JSON.stringify({ x: Math.round(x), y: Math.round(y), f: facingRight ? 1 : 0 })); } catch {}
  };
  const clearPos = () => {
    try { sessionStorage.removeItem(POS_KEY); } catch {}
  };

  // Total from all visitors; 0 until the server answers, and the mascot stays quiet about it until then.
  let hits = 0;
  const syncHits = async (method) => {
    try {
      // keepalive: the browser still delivers the hit if the visitor leaves right after it.
      const res = await fetch("/hits", { method, keepalive: true });
      // max: answers can arrive out of order.
      if (res.ok) hits = Math.max(hits, Number(await res.text()) || 0);
    } catch {}
  };
  const addHit = () => {
    if (hits) hits++;
    syncHits("POST");
  };

  function createBubble(el, canSpeak) {
    const bubble = el.querySelector(".m-bubble");
    const bubbleText = el.querySelector(".m-bubble-text");
    const lastPick = {};
    let tok = 0, curPrio = 0, timer = 0;

    const pick = (list, key) => {
      if (list.length <= 1) return list[0];
      let idx;
      do { idx = Math.floor(Math.random() * list.length); } while (idx === lastPick[key]);
      lastPick[key] = idx;
      return list[idx];
    };

    // A random line from the list, or sometimes the hit count once there is one.
    const pickOrCount = (list, key) =>
      hits && Math.random() < HIT_COUNT_CHANCE ? pick(HIT_COUNT, "count")(hits.toLocaleString("en-US")) : pick(list, key);

    const say = (text, { ms = 3000, prio = 0, hurt = false } = {}) => {
      if (!canSpeak() || !bubble || !bubbleText || prio < curPrio) return;
      const id = ++tok;
      curPrio = prio;
      clearTimeout(timer);
      const wasOpen = bubble.classList.contains("is-open");
      bubbleText.textContent = text;
      bubble.classList.remove("is-pop", "is-hurt");
      if (wasOpen) void bubble.offsetWidth;
      bubble.classList.add("is-open");
      if (hurt) bubble.classList.add("is-hurt");
      else if (wasOpen) bubble.classList.add("is-pop");
      timer = setTimeout(() => {
        if (id !== tok) return;
        curPrio = 0;
        bubble.classList.remove("is-open", "is-pop", "is-hurt");
      }, ms);
    };

    return {
      pick,
      pickOrCount,
      say,
      setLeft: (left) => { if (bubble) bubble.classList.toggle("is-left", left); },
      setBelow: (below) => { if (bubble) bubble.classList.toggle("is-below", below); },
      stop: () => { clearTimeout(timer); timer = 0; },
    };
  }

  function createExpressions(el, d, ctx) {
    let poseTok = 0, posePrio = 0, poseTimer = 0;
    let eyeTok = 0, eyePrio = 0, eyeTimer = 0;
    let mouthTok = 0, mouthLocked = false, mouthTimer = 0;
    let blinkTimer = 0, fidgetTimer = 0;

    function setPose(pose, { ms = 0, prio = 0, wave = false } = {}) {
      if (prio < posePrio) return;
      const tok = ++poseTok;
      posePrio = prio;
      clearTimeout(poseTimer);
      d.pose = pose;
      el.classList.toggle("m-wave", wave && pose === "wave" && !reduce);
      if (ms > 0) {
        poseTimer = setTimeout(() => {
          if (tok !== poseTok) return;
          posePrio = 0;
          if (ctx.isIdle()) {
            d.pose = "stand";
            el.classList.remove("m-wave");
          }
        }, ms);
      } else if (pose === "stand") {
        posePrio = 0;
      }
    }

    function eyes(frames, prio) {
      if (prio < eyePrio) return;
      const tok = ++eyeTok;
      eyePrio = prio;
      clearTimeout(eyeTimer);
      const step = (i) => {
        if (tok !== eyeTok || ctx.isDismissed()) return;
        const [eyeState, ms] = frames[i];
        d.eyes = eyeState;
        if (ms) eyeTimer = setTimeout(() => step(i + 1), ms);
        else eyePrio = 0;
      };
      step(0);
    }

    function syncMouth() {
      if (!mouthLocked) d.mouth = ctx.isOver() ? "open" : "smile";
    }

    function lockMouth(shape, ms) {
      const tok = ++mouthTok;
      mouthLocked = true;
      clearTimeout(mouthTimer);
      d.mouth = shape;
      if (ms > 0) {
        mouthTimer = setTimeout(() => {
          if (tok !== mouthTok) return;
          mouthLocked = false;
          syncMouth();
        }, ms);
      }
    }

    function playWave(ms = 1600, prio = 0) {
      if (!ctx.isIdle()) return;
      setPose("wave", { ms, prio, wave: true });
      eyes([["happy", ms], ["open"]], 1);
      if (!mouthLocked) lockMouth("open", Math.min(ms, 900));
    }

    function scheduleBlink(delay) {
      clearTimeout(blinkTimer);
      if (document.hidden || ctx.isDismissed()) return;
      blinkTimer = setTimeout(() => {
        if (ctx.isReady() && ctx.isVisible() && !document.hidden && ctx.isIdle()) {
          eyes([["half", 50], ["closed", 70], ["half", 50], ["open"]], 1);
        }
        scheduleBlink(2500 + Math.random() * 3500);
      }, delay);
    }

    function scheduleFidget(delay) {
      clearTimeout(fidgetTimer);
      if (document.hidden || ctx.isDismissed() || reduce) return;
      fidgetTimer = setTimeout(() => {
        if (ctx.isReady() && ctx.isVisible() && !document.hidden && ctx.isIdle() && !ctx.isOver()) {
          if (Math.random() < 0.6) playWave(1500, 0);
          else eyes([["half", 1100], ["open"]], 1);
        }
        scheduleFidget(10000 + Math.random() * 8000);
      }, delay);
    }

    scheduleBlink(1800 + Math.random() * 2000);
    scheduleFidget(9000 + Math.random() * 6000);

    return {
      syncMouth,
      playWave,
      onTap() {
        posePrio = 0;
        setPose("stand", { prio: 0 });
        eyes([["hurt", 650], ["open"]], 2);
        lockMouth("hurt", 650);
      },
      onHold() {
        posePrio = 2;
        eyePrio = 2;
        clearTimeout(poseTimer);
        clearTimeout(eyeTimer);
        d.pose = "dangle";
        d.eyes = "wide";
        lockMouth("surprised", 0);
      },
      onFling() {
        d.pose = "dangle";
        d.eyes = "hurt";
        lockMouth("surprised", 0);
      },
      onLand() {
        mouthLocked = false;
        eyePrio = 0;
        posePrio = 0;
        setPose("stand", { prio: 0 });
        syncMouth();
        eyes([["happy", 700], ["open"]], 1);
      },
      pause() {
        clearTimeout(blinkTimer);
        clearTimeout(fidgetTimer);
      },
      resume() {
        scheduleBlink(1500 + Math.random() * 2000);
        scheduleFidget(8000 + Math.random() * 6000);
      },
      stop() {
        clearTimeout(blinkTimer);
        clearTimeout(fidgetTimer);
        clearTimeout(poseTimer);
        clearTimeout(eyeTimer);
        clearTimeout(mouthTimer);
      },
    };
  }

  function createAtlasLoader(el, onReady, onError) {
    const atlas = el.querySelector("#m-atlas");
    let stopped = false, idleId = 0, delayId = 0, fallbackId = 0;

    const finishReady = () => {
      if (stopped) return;
      clearTimeout(fallbackId);
      fallbackId = 0;
      onReady();
    };
    const finishError = () => {
      if (stopped) return;
      stopped = true;
      clearTimeout(fallbackId);
      fallbackId = 0;
      onError();
    };

    if (atlas && atlas.dataset.src) {
      if (atlas.dataset.hydrated === "1") {
        atlas.addEventListener("error", finishError, { once: true });
        onReady();
      } else {
        const hydrate = () => {
          if (stopped) return;
          // The 1024px atlas is already sharp up to 2x screens and decodes 4x faster. Keep in step with templates/mascot.html.
          const small = root.classList.contains("low-net") || matchMedia("(max-width: 768px), (max-resolution: 2dppx)").matches;
          const src = (small && atlas.dataset.srcLow) ? atlas.dataset.srcLow : atlas.dataset.src;
          atlas.addEventListener("load", finishReady, { once: true });
          atlas.addEventListener("error", finishError, { once: true });
          atlas.setAttribute("href", src);
          atlas.setAttributeNS("http://www.w3.org/1999/xlink", "href", src);
          fallbackId = setTimeout(finishReady, 1200);
        };
        entranceDone.then(() => {
          if (stopped) return;
          if ("requestIdleCallback" in window) idleId = requestIdleCallback(hydrate, { timeout: 600 });
          else delayId = setTimeout(hydrate, 150);
        });
      }
    } else {
      onReady();
    }

    return {
      stop() {
        stopped = true;
        if (idleId && "cancelIdleCallback" in window) cancelIdleCallback(idleId);
        clearTimeout(delayId);
        clearTimeout(fallbackId);
      },
    };
  }

  function createLayout(el, { flipGroup, bubble, rawHit, rawEyes, isIdle, isDismissed }) {
    let facingRight = false;
    let sx = -1;
    let HIT = rawHit.map(([a, b, c, e]) => [1 - c, b, 1 - a, e]);
    let EYES = [1 - rawEyes[0], rawEyes[1]];

    const applyFacing = () => {
      if (flipGroup) flipGroup.setAttribute("transform", facingRight ? "" : "translate(1400 0) scale(-1 1)");
      el.classList.toggle("is-facing-right", facingRight);
      bubble.setLeft(facingRight);
      sx = facingRight ? 1 : -1;
      HIT = facingRight ? rawHit : rawHit.map(([a, b, c, e]) => [1 - c, b, 1 - a, e]);
      EYES = facingRight ? rawEyes : [1 - rawEyes[0], rawEyes[1]];
    };
    applyFacing();

    let posX = 0, posY = 0, posRestored = false;
    let minX = -200, maxX = 0, minY = -200, maxY = 0;
    let baseRect = el.getBoundingClientRect();
    let rect = baseRect;

    const getLiveRect = () => ({
      left: baseRect.left + posX,
      right: baseRect.right + posX,
      top: baseRect.top + posY,
      bottom: baseRect.bottom + posY,
      width: baseRect.width,
      height: baseRect.height,
    });

    const applyPos = () => {
      const idle = isIdle();
      const x = idle ? Math.round(posX) : posX;
      const y = idle ? Math.round(posY) : posY;
      el.style.transform = (x || y)
        ? `translate3d(${idle ? x : x.toFixed(1)}px, ${idle ? y : y.toFixed(1)}px, 0)`
        : "";
      rect = getLiveRect();
    };

    const syncFacing = () => {
      const cx = rect.left + rect.width * 0.5;
      if (cx < innerWidth * 0.42 && !facingRight) {
        facingRight = true;
        applyFacing();
      } else if (cx > innerWidth * 0.58 && facingRight) {
        facingRight = false;
        applyFacing();
      }
    };

    const syncBubbleEdge = () => {
      bubble.setBelow(rect.top < 72);
    };

    const measureBase = () => {
      if (isDismissed()) return;
      el.style.transform = "";
      baseRect = el.getBoundingClientRect();
      minX = Math.min(0, -(baseRect.left - 8));
      maxX = Math.max(minX, innerWidth - baseRect.right - 8);
      minY = Math.min(0, -(baseRect.top - 8));
      maxY = Math.max(minY, innerHeight - baseRect.bottom - 8);
      if (!posRestored) {
        posRestored = true;
        const saved = loadPos();
        if (saved) {
          if (saved.x < minX - 16 || saved.x > maxX + 16 || saved.y < minY - 16 || saved.y > maxY + 16) {
            posX = 0;
            posY = 0;
            clearPos();
          } else {
            posX = clamp(saved.x, minX, maxX);
            posY = clamp(saved.y, minY, maxY);
          }
        }
      } else if (isIdle()) {
        if (posX < minX - 16 || posX > maxX + 16 || posY < minY - 16 || posY > maxY + 16) {
          posX = 0;
          posY = 0;
          clearPos();
        } else {
          posX = clamp(posX, minX, maxX);
          posY = clamp(posY, minY, maxY);
        }
      }
      applyPos();
      if (isIdle()) {
        syncFacing();
        syncBubbleEdge();
        if (posX || posY) savePos(posX, posY, facingRight);
        else clearPos();
      }
    };

    let resizeRaf = 0;
    const onResize = () => {
      if (resizeRaf) return;
      resizeRaf = requestAnimationFrame(() => {
        resizeRaf = 0;
        measureBase();
      });
    };
    addEventListener("resize", onResize, { passive: true });

    return {
      getRect: () => rect,
      refreshLiveRect: () => { rect = getLiveRect(); return rect; },
      getPos: () => ({ x: posX, y: posY }),
      setPos: (x, y) => { posX = x; posY = y; },
      clampPos: () => { posX = clamp(posX, minX, maxX); posY = clamp(posY, minY, maxY); },
      getGeom: () => ({ facingRight, sx, HIT, EYES }),
      applyPos,
      measureBase,
      syncFacing,
      syncBubbleEdge,
      stop() {
        if (resizeRaf) cancelAnimationFrame(resizeRaf);
        resizeRaf = 0;
        removeEventListener("resize", onResize);
      },
    };
  }

  function bindDragAndFling(target, cb) {
    let activePid = null, holdTimer = 0;
    let downX = 0, downY = 0, startPosX = 0, startPosY = 0, prevMoveX = 0;
    let samples = [];

    target.addEventListener("touchmove", (e) => { if (e.cancelable) e.preventDefault(); }, { passive: false });

    target.addEventListener("pointerdown", (e) => {
      if (!cb.canStart(e)) return;
      if (e.pointerType === "mouse" && e.button !== 0) return;
      if (!cb.isInsideHit(e.clientX, e.clientY)) return;

      activePid = e.pointerId;
      try { target.setPointerCapture(e.pointerId); } catch {}
      const pos = cb.getPos();
      downX = prevMoveX = e.clientX;
      downY = e.clientY;
      startPosX = pos.x;
      startPosY = pos.y;
      samples = [{ x: e.clientX, y: e.clientY, t: performance.now() }];
      clearTimeout(holdTimer);
      holdTimer = setTimeout(() => {
        clearTimeout(holdTimer);
        holdTimer = 0;
        cb.onStartHold();
      }, HOLD_MS);
    });

    target.addEventListener("pointermove", (e) => {
      if (e.pointerId !== activePid) return;
      const now = performance.now();
      const dx = e.clientX - downX, dy = e.clientY - downY;

      if (!cb.isHeld()) {
        if (Math.hypot(dx, dy) < DRAG_PX) return;
        clearTimeout(holdTimer);
        holdTimer = 0;
        cb.onStartHold();
      }

      const stepDx = e.clientX - prevMoveX;
      prevMoveX = e.clientX;
      samples.push({ x: e.clientX, y: e.clientY, t: now });
      while (samples.length > 10 || (samples.length && now - samples[0].t > 120)) samples.shift();
      cb.onDrag(startPosX + dx, startPosY + dy, stepDx);
    });

    const endPointer = (e, cancelled) => {
      if (e.pointerId !== activePid) return;
      activePid = null;
      clearTimeout(holdTimer);
      holdTimer = 0;
      try { target.releasePointerCapture(e.pointerId); } catch {}

      if (cb.isHeld()) {
        const now = performance.now();
        while (samples.length && now - samples[0].t > 110) samples.shift();
        let rvx = 0, rvy = 0;
        if (samples.length >= 2 && now - samples[samples.length - 1].t <= 90) {
          const first = samples[0], lastSample = samples[samples.length - 1];
          const dtSec = (lastSample.t - first.t) / 1000;
          if (dtSec >= 0.008) {
            rvx = clamp((lastSample.x - first.x) / dtSec, -3600, 3600);
            rvy = clamp((lastSample.y - first.y) / dtSec, -3600, 3600);
          }
        }
        cb.onRelease({ rvx, rvy, speed: Math.hypot(rvx, rvy) });
      } else if (!cancelled) {
        cb.onTap();
      }
      samples = [];
    };

    target.addEventListener("pointerup", (e) => endPointer(e, false));
    target.addEventListener("pointercancel", (e) => endPointer(e, true));

    return {
      stop() {
        activePid = null;
        clearTimeout(holdTimer);
        holdTimer = 0;
        samples = [];
      },
    };
  }

  function mascot(el) {
    const d = el.dataset;
    if (!d.pose) d.pose = "stand";
    const flipGroup = el.querySelector(".m-flip");
    const headGroup = el.querySelector(".m-head-group");
    const irisL = el.querySelector(".m-iris-l");
    const irisR = el.querySelector(".m-iris-r");
    const rig = el.querySelector(".m-rig");
    const hitArea = el.querySelector(".m-hit-area");

    const cs = getComputedStyle(el);
    const nums = (s) => s.trim().split(/\s+/).map(Number);
    const rawHit = cs.getPropertyValue("--hit").split(",").map(nums);
    const rawEyes = nums(cs.getPropertyValue("--eyes"));
    const NECK = nums(cs.getPropertyValue("--neck"));

    let state = "idle"; // "idle" | "held" | "flung" | "dismissed"
    let vx = 0, vy = 0, swingAngle = 0, swingVel = 0, flingRot = 0, flingSpin = 0;
    let ptr = null, near = false, over = false, visible = true, raf = 0, last = 0, ready = false;
    const cur = { px: 0, py: 0, hx: 0, hy: 0, hr: 0 };
    const tgt = { ...cur };
    const wander = { x: 0, y: 0 };
    let lastPtrTime = -Infinity, wanderTimer = 0, greetTimer = 0;
    const isPtrActive = (now) => Boolean(ptr) && (over || now - lastPtrTime < 4000);
    let lastHead = "", lastIris = "";

    const bubble = createBubble(el, () => ready && state !== "dismissed");
    const layout = createLayout(el, {
      flipGroup, bubble, rawHit, rawEyes,
      isIdle: () => state === "idle",
      isDismissed: () => state === "dismissed",
    });
    const expr = createExpressions(el, d, {
      reduce,
      isIdle: () => state === "idle",
      isOver: () => over,
      isDismissed: () => state === "dismissed",
      isVisible: () => visible,
      isReady: () => ready,
    });

    const scheduleWander = (delay) => {
      clearTimeout(wanderTimer);
      if (document.hidden || state === "dismissed" || reduce) return;
      wanderTimer = setTimeout(() => {
        if (ready && visible && !document.hidden && state === "idle" && !isPtrActive(performance.now())) {
          const inward = layout.getGeom().facingRight ? 1 : -1;
          const r = Math.random();
          if (r < 0.25) {
            wander.x = 0;
            wander.y = 0;
          } else if (r < 0.8) {
            wander.x = inward * (0.25 + Math.random() * 0.6);
            wander.y = -0.65 + Math.random() * 0.95;
          } else {
            wander.x = -inward * (0.15 + Math.random() * 0.4);
            wander.y = -0.55 + Math.random() * 0.75;
          }
          wake();
        }
        scheduleWander(1800 + Math.random() * 2700);
      }, delay);
    };

    function aim(r) {
      const wasOver = over;
      const { HIT, EYES } = layout.getGeom();
      if (state !== "idle" || !r.width || !r.height) {
        near = over = false;
        for (const k in tgt) tgt[k] = 0;
      } else if (!isPtrActive(performance.now())) {
        near = over = false;
        if (reduce) {
          for (const k in tgt) tgt[k] = 0;
        } else {
          tgt.px = wander.x;
          tgt.py = wander.y;
          tgt.hx = wander.x * 10;
          tgt.hy = wander.y * 5;
          tgt.hr = wander.x * 1.4;
        }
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
        expr.syncMouth();
        if (over && state === "idle") {
          const now = performance.now();
          if (now - lastHoverBubble > 3500) {
            lastHoverBubble = now;
            bubble.say(bubble.pickOrCount(pageCopy.hover, "h"), { ms: 2800, prio: 1 });
          }
        }
      }
    }
    let lastHoverBubble = -Infinity;

    function applyTransforms() {
      const { sx } = layout.getGeom();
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
      if (state === "dismissed") return;
      const dt = Math.min(64, now - (last || now - 16));
      const dtSec = dt / 1000;
      last = now;

      let keepRunning = false;
      const { sx } = layout.getGeom();

      if (state === "held") {
        if (!reduce) {
          const accel = -65 * swingAngle - 6.5 * swingVel;
          swingVel += accel * dtSec;
          swingAngle = clamp(swingAngle + swingVel * dtSec, -36, 36);
          if (Math.abs(swingAngle) >= 35.9) swingVel *= -0.25;
          rig.setAttribute("transform", `rotate(${(sx * swingAngle).toFixed(2)} 700 260)`);
        }
        layout.applyPos();
        layout.syncBubbleEdge();
        aim(layout.getRect());
        keepRunning = true;
      } else if (state === "flung") {
        vy += GRAVITY_FLING * dtSec;
        const pos = layout.getPos();
        layout.setPos(pos.x + vx * dtSec, pos.y + vy * dtSec);
        flingRot += flingSpin * dtSec;
        layout.applyPos();
        if (!reduce) {
          rig.setAttribute("transform", `rotate(${(sx * flingRot).toFixed(1)} 700 1050)`);
        }
        const rect = layout.getRect();
        if (
          rect.right < -120 || rect.left > innerWidth + 120 ||
          rect.bottom < -120 || rect.top > innerHeight + 120
        ) {
          dismiss();
          return;
        }
        keepRunning = true;
      } else {
        aim(layout.getRect());
        const k = reduce ? 1 : 1 - Math.exp(-dt / 90);
        for (const key in cur) {
          cur[key] += (tgt[key] - cur[key]) * k;
          if (Math.abs(tgt[key] - cur[key]) > 0.002) keepRunning = true;
          else cur[key] = tgt[key];
        }
        applyTransforms();
      }

      if (keepRunning && !document.hidden && (visible || state === "flung")) {
        raf = requestAnimationFrame(frame);
      } else {
        last = 0;
      }
    }

    const wake = () => {
      if (!raf && state !== "dismissed" && !document.hidden && (visible || state === "flung")) {
        raf = requestAnimationFrame(frame);
      }
    };

    const atlasLoader = createAtlasLoader(el, () => {
      if (ready || state === "dismissed") return;
      ready = true;
      syncHits("GET");
      layout.measureBase();
      el.classList.remove("is-loading");
      entranceDone.then(() => {
        if (state === "dismissed") return;
        if (!reduce) el.classList.add("m-idle");
        scheduleWander(2200 + Math.random() * 1400);
        greetTimer = setTimeout(() => {
          if (visible && !document.hidden && state === "idle") {
            expr.playWave(1600, 0);
            bubble.say(bubble.pick(pageCopy.greet, "g"), { ms: 3400, prio: 0 });
          }
        }, 600);
      });
    }, dismiss);

    let secIO = null;
    if ("IntersectionObserver" in window) {
      const seen = new Set();
      secIO = new IntersectionObserver((entries) => {
        if (state !== "idle") return;
        for (const e of entries) {
          if (!e.isIntersecting) continue;
          const match = SECTIONS.find(([sel]) => e.target.matches(sel));
          if (match && !seen.has(match[0])) {
            seen.add(match[0]);
            bubble.say(match[1], { ms: 3000, prio: 0 });
            secIO.unobserve(e.target);
          }
        }
      }, { threshold: 0.35 });
      for (const [sel] of SECTIONS) {
        const target = document.querySelector(sel);
        if (target) secIO.observe(target);
      }
    }

    const onWinPointerMove = (e) => {
      if (e.pointerType === "touch") return;
      lastPtrTime = performance.now();
      ptr = [e.clientX, e.clientY];
      if (state === "idle") wake();
    };
    const onWinMouseOut = (e) => {
      if (!e.relatedTarget) {
        ptr = null;
        scheduleWander(600 + Math.random() * 800);
        if (state === "idle") wake();
      }
    };
    if (finePointer) {
      addEventListener("pointermove", onWinPointerMove, { passive: true });
      addEventListener("mouseout", onWinMouseOut);
    }

    const drag = bindDragAndFling(hitArea || el, {
      canStart: () => ready && state !== "flung" && state !== "dismissed",
      isHeld: () => state === "held",
      getPos: layout.getPos,
      isInsideHit(cx, cy) {
        const r = layout.refreshLiveRect();
        const fx = (cx - r.left) / r.width, fy = (cy - r.top) / r.height;
        return layout.getGeom().HIT.some(([a, b, c, f]) => fx >= a && fx <= c && fy >= b && fy <= f);
      },
      onStartHold() {
        if (state === "held" || state === "flung" || state === "dismissed") return;
        state = "held";
        el.classList.remove("m-bounce", "m-land", "m-wave");
        el.classList.add("is-held");
        expr.onHold();
        for (const k in cur) cur[k] = tgt[k] = 0;
        applyTransforms();
        bubble.say(bubble.pick(GRAB, "grab"), { ms: 2400, prio: 2 });
        wake();
      },
      onDrag(nx, ny, stepDx) {
        layout.setPos(nx, ny);
        if (!reduce) swingVel = clamp(swingVel + clamp(stepDx * 2.4, -220, 220), -420, 420);
        layout.applyPos();
        wake();
      },
      onTap() {
        if (state !== "idle") return;
        addHit();
        expr.onTap();
        bubble.say(bubble.pickOrCount(HURT, "c"), { ms: 2000, prio: 2, hurt: true });
        if (!reduce) {
          el.classList.remove("m-bounce", "m-land");
          void rig.getBoundingClientRect();
          el.classList.add("m-bounce");
        }
      },
      onRelease({ rvx, rvy, speed }) {
        el.classList.remove("is-held");
        const rect = layout.getRect();
        const nearEdgeOut =
          (rect.left < 60 && rvx < -250) ||
          (rect.right > innerWidth - 60 && rvx > 250) ||
          (rect.top < 60 && rvy < -250) ||
          (rect.bottom > innerHeight - 60 && rvy > 250);

        if (speed >= FLING_SPEED || (nearEdgeOut && speed >= EDGE_FLING_SPEED)) {
          clearPos();
          state = "flung";
          el.classList.add("is-flung");
          vx = rvx;
          vy = rvy;
          flingRot = swingAngle;
          flingSpin = reduce ? 0 : clamp(rvx * 0.45, -720, 720);
          expr.onFling();
          bubble.say(bubble.pick(FLING, "fling"), { ms: 1400, prio: 3 });
          wake();
          return;
        }

        state = "idle";
        vx = 0;
        vy = 0;
        swingAngle = 0;
        swingVel = 0;
        rig.removeAttribute("transform");
        layout.clampPos();
        layout.applyPos();
        layout.syncFacing();
        layout.syncBubbleEdge();
        const pos = layout.getPos();
        savePos(pos.x, pos.y, layout.getGeom().facingRight);
        expr.onLand();
        if (!reduce) {
          el.classList.remove("m-land");
          void rig.getBoundingClientRect();
          el.classList.add("m-land");
        }
        bubble.say(bubble.pick(DROP, "drop"), { ms: 2400, prio: 2 });
        wake();
      },
    });

    rig.addEventListener("animationend", (e) => {
      if (e.animationName === "m-jump") el.classList.remove("m-bounce");
      else if (e.animationName === "m-land-rig") el.classList.remove("m-land");
    });

    function onVisibility() {
      const off = !visible || document.hidden;
      if (state !== "flung") el.classList.toggle("m-off", off);
      if (document.hidden) {
        expr.pause();
        clearTimeout(wanderTimer);
      } else {
        if (state === "flung") {
          dismiss();
          return;
        }
        expr.resume();
        scheduleWander(1400 + Math.random() * 1600);
        wake();
      }
    }
    document.addEventListener("visibilitychange", onVisibility);

    const visIO = new IntersectionObserver(([e]) => {
      visible = e.isIntersecting;
      if (state === "idle") el.classList.toggle("m-off", !visible || document.hidden);
      wake();
    });
    visIO.observe(el);

    function dismiss() {
      if (state === "dismissed") return;
      state = "dismissed";
      clearPos();
      if (raf) cancelAnimationFrame(raf);
      raf = 0;
      clearTimeout(wanderTimer);
      clearTimeout(greetTimer);
      atlasLoader.stop();
      bubble.stop();
      expr.stop();
      layout.stop();
      drag.stop();
      if (secIO) secIO.disconnect();
      visIO.disconnect();
      if (finePointer) {
        removeEventListener("pointermove", onWinPointerMove);
        removeEventListener("mouseout", onWinMouseOut);
      }
      document.removeEventListener("visibilitychange", onVisibility);
      el.remove();
    }
  }

  for (const el of document.querySelectorAll(".mascot")) mascot(el);
})();
