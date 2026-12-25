// Mascot controller: one per .mascot (templates/mascot.html).
// Drawn in one SVG from a sprite atlas (static/mascot/atlas-hd.avif or atlas.webp) that loads after the page.
(() => {
  const root = document.documentElement;
  if (root.classList.contains("lite") || root.classList.contains("save-data")) return;

  type Rect = Pick<DOMRect, "left" | "right" | "top" | "bottom" | "width" | "height">;
  type Frame = [eyes: string, ms?: number];
  type Bubble = ReturnType<typeof createBubble>;
  interface ExpressionContext {
    isIdle(): boolean;
    isNeutral(): boolean;
    isOver(): boolean;
    isDismissed(): boolean;
    isVisible(): boolean;
    isReady(): boolean;
  }
  interface LayoutOptions {
    flipGroup: Element | null;
    bubble: Bubble;
    rawHit: number[][];
    rawEyes: number[];
    isIdle(): boolean;
    isDismissed(): boolean;
  }
  interface DragCallbacks {
    canStart(e: PointerEvent): boolean;
    isHeld(): boolean;
    getPos(): { x: number; y: number };
    isInsideHit(x: number, y: number): boolean;
    onStartHold(): void;
    onDrag(x: number, y: number, stepDx: number): void;
    onTap(): void;
    onRelease(v: { rvx: number; rvy: number; speed: number }): void;
  }

  const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const finePointer = matchMedia("(hover: hover) and (pointer: fine)").matches;
  const clamp = (v: number, a: number, b: number) => Math.min(b, Math.max(a, v));

  // Reveal waits only for the heading entrance (0.8s desktop, 0.45s touch, 0s reduced-motion);
  // continuous mascot animations wait for the full page entrance to settle.
  const animsFinished = (list: Animation[]) => Promise.allSettled(list.map((a) => a.finished));
  const entranceDone = animsFinished(
    document.getAnimations().filter((a) => /^(enter|enter-nav|fade-in)$/.test((a as CSSAnimation).animationName)));
  const h1 = document.querySelector("h1");
  const heroDone = animsFinished(
    h1 ? h1.getAnimations().filter((a) => /^(enter|enter-nav)$/.test((a as CSSAnimation).animationName)) : []);

  const PAGES: Record<string, { greet: string[]; hover: string[] }> = {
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
  const pageCopy = () => PAGES[location.pathname.slice(1)] || PAGES.home;
  const HURT = ["Ow!! Hey!", "Watch the glasses! > <", "Bonk! That hurt!", "Ouch, easy there!", "Oof! > <"];
  const DIZZY = [
    "Whoa... the room is spinning...",
    "Too many bonks... @_@",
    "Everything's blurry... my glasses...",
    "Okay okay, I see stars!!",
    "Mercy... I'm dizzy~",
  ];
  const PAT = [
    "Hehe, thanks~",
    "Ooh, nice head pats!",
    "Don't mess up the hair~",
    "Okay, that's actually nice~",
    "*happy dev noises*",
  ];
  const HIT_COUNT = [
    (n: string) => `Hits from everyone: ${n}!`,
    (n: string) => `Global bonk counter: ${n} > <`,
    (n: string) => `Total bonks so far: ${n}. I'm counting!`,
  ];
  const HIT_COUNT_CHANCE = 0.4;
  const GRAB = ["Whoa!! Put me down!", "Hey, watch the glasses!", "I'm not a plushie!!", "Waaah, too high!"];
  const DROP = ["Oof, soft landing!", "Ooh, nice view here~", "New spot, I like it!", "Safe and sound!"];
  const FLING = ["Waaaaah!! See ya-", "Okay okay, I'll leave!!", "Wheeeeee-!", "Team Rocket blasting off-"];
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
  const DIZZY_HITS = 5;
  const DIZZY_WINDOW_MS = 3500;
  const DIZZY_MS = 4200;
  const DIZZY_EXTEND_MS = 2200;
  const PAT_HEAD_FRAC = 0.68;
  const PAT_REVERSALS = 2;
  const PAT_MIN_TRAVEL = 0.45;
  const PAT_CIRCULAR_TRAVEL = 1.1;
  const PAT_STEP_MIN = 0.06;
  const PAT_IDLE_END_MS = 450;
  const PAT_LEAVE_END_MS = 220;
  const PAT_DECAY_MS = 500;
  const PAT_BUBBLE_COOLDOWN_MS = 4000;
  const POS_KEY = "mascot-pos";

  const loadPos = (): { x: number; y: number } | null => {
    try {
      const raw = sessionStorage.getItem(POS_KEY);
      if (!raw) return null;
      const p = JSON.parse(raw);
      return p && Number.isFinite(p.x) && Number.isFinite(p.y) ? p : null;
    } catch { return null; }
  };
  const savePos = (x: number, y: number, facingRight: boolean) => {
    try { sessionStorage.setItem(POS_KEY, JSON.stringify({ x: Math.round(x), y: Math.round(y), f: facingRight ? 1 : 0 })); } catch {}
  };
  const clearPos = () => {
    try { sessionStorage.removeItem(POS_KEY); } catch {}
  };

  // Total from all visitors; 0 until the server answers, and the mascot stays quiet about it until then.
  let hits = 0;
  const syncHits = async (method: "GET" | "POST") => {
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

  function createBubble(el: HTMLElement, canSpeak: () => boolean) {
    const bubble = el.querySelector<HTMLElement>(".m-bubble");
    const bubbleText = el.querySelector(".m-bubble-text");
    const lastPick: Record<string, number> = {};
    let tok = 0, curPrio = 0, timer = 0;

    const pick = <T>(list: T[], key: string): T => {
      if (list.length <= 1) return list[0];
      let idx: number;
      do { idx = Math.floor(Math.random() * list.length); } while (idx === lastPick[key]);
      lastPick[key] = idx;
      return list[idx];
    };

    // A random line from the list, or sometimes the hit count once there is one.
    const pickOrCount = (list: string[], key: string) =>
      hits && Math.random() < HIT_COUNT_CHANCE ? pick(HIT_COUNT, "count")(hits.toLocaleString("en-US")) : pick(list, key);

    const say = (text: string, { ms = 3000, prio = 0, hurt = false } = {}) => {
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
      setLeft: (left: boolean) => { if (bubble) bubble.classList.toggle("is-left", left); },
      setBelow: (below: boolean) => { if (bubble) bubble.classList.toggle("is-below", below); },
      stop: () => { clearTimeout(timer); timer = 0; },
    };
  }

  function createExpressions(el: HTMLElement, d: DOMStringMap, ctx: ExpressionContext) {
    let poseTok = 0, posePrio = 0, poseTimer = 0;
    let eyeTok = 0, eyePrio = 0, eyeTimer = 0;
    let mouthTok = 0, mouthLocked = false, mouthTimer = 0;
    let blinkTimer = 0, fidgetTimer = 0;

    function setPose(pose: string, { ms = 0, prio = 0, wave = false } = {}) {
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
          if (ctx.isNeutral()) {
            d.pose = "stand";
            el.classList.remove("m-wave");
          }
        }, ms);
      } else if (pose === "stand") {
        posePrio = 0;
      }
    }

    function eyes(frames: Frame[], prio: number) {
      if (prio < eyePrio) return;
      const tok = ++eyeTok;
      eyePrio = prio;
      clearTimeout(eyeTimer);
      const step = (i: number) => {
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

    function lockMouth(shape: string, ms: number) {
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
      if (!ctx.isNeutral()) return;
      setPose("wave", { ms, prio, wave: true });
      eyes([["happy", ms], ["open"]], 1);
      if (!mouthLocked) lockMouth("open", Math.min(ms, 900));
    }

    function scheduleBlink(delay: number) {
      clearTimeout(blinkTimer);
      if (document.hidden || ctx.isDismissed()) return;
      blinkTimer = setTimeout(() => {
        if (ctx.isReady() && ctx.isVisible() && !document.hidden && ctx.isNeutral()) {
          eyes([["half", 50], ["closed", 70], ["half", 50], ["open"]], 1);
        }
        scheduleBlink(2500 + Math.random() * 3500);
      }, delay);
    }

    function scheduleFidget(delay: number) {
      clearTimeout(fidgetTimer);
      if (document.hidden || ctx.isDismissed() || reduce) return;
      fidgetTimer = setTimeout(() => {
        if (ctx.isReady() && ctx.isVisible() && !document.hidden && ctx.isNeutral() && !ctx.isOver()) {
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
        setPose("startled", { ms: 600, prio: 2 });
        eyes([["hurt", 650], ["open"]], 2);
        lockMouth("hurt", 650);
      },
      onDizzy() {
        posePrio = 3;
        eyePrio = 3;
        clearTimeout(poseTimer);
        clearTimeout(eyeTimer);
        el.classList.remove("m-wave");
        d.pose = "startled";
        d.eyes = "dizzy";
        lockMouth("dizzy", 0);
      },
      onDizzyEnd() {
        posePrio = 0;
        eyePrio = 0;
        mouthLocked = false;
        clearTimeout(poseTimer);
        clearTimeout(eyeTimer);
        clearTimeout(mouthTimer);
        d.pose = "stand";
        syncMouth();
        eyes([["closed", 120], ["half", 120], ["open"]], 1);
      },
      onPatStart() {
        posePrio = 2;
        eyePrio = 2;
        clearTimeout(poseTimer);
        clearTimeout(eyeTimer);
        el.classList.remove("m-wave");
        d.pose = "stand";
        d.eyes = "happy";
        lockMouth("pat", 0);
      },
      onPatEnd() {
        posePrio = 0;
        eyePrio = 0;
        mouthLocked = false;
        clearTimeout(poseTimer);
        clearTimeout(eyeTimer);
        clearTimeout(mouthTimer);
        if (ctx.isIdle()) {
          d.pose = "stand";
          d.eyes = "open";
          syncMouth();
        }
      },
      onHold() {
        posePrio = 3;
        eyePrio = 3;
        clearTimeout(poseTimer);
        clearTimeout(eyeTimer);
        el.classList.remove("m-wave");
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

  function createAtlasLoader(el: HTMLElement, onReady: () => void, onError: () => void) {
    const atlas = el.querySelector<SVGImageElement>("#m-atlas");
    let stopped = false, rafId = 0;

    const finishReady = () => {
      if (stopped) return;
      rafId = 0;
      onReady();
    };
    const finishError = () => {
      if (stopped) return;
      stopped = true;
      if (rafId) cancelAnimationFrame(rafId);
      rafId = 0;
      onError();
    };

    if (atlas && atlas.dataset.src) {
      if (atlas.dataset.hydrated === "1") {
        atlas.addEventListener("error", finishError, { once: true });
        onReady();
      } else {
        // The 1024px atlas is already sharp up to 2x screens and decodes 4x faster. Keep in step with templates/mascot.html.
        const small = root.classList.contains("low-net") || matchMedia("(max-width: 768px), (max-resolution: 2dppx)").matches;
        const low = atlas.dataset.srcLow;
        let src = (small && low) ? low : atlas.dataset.src;

        const preload = (url: string) => {
          const img = new Image();
          img.decoding = "async";
          return new Promise<void>((resolve, reject) => {
            img.addEventListener("load", () => resolve(), { once: true });
            img.addEventListener("error", reject, { once: true });
            img.src = url;
            if (img.complete) {
              if (img.naturalWidth) resolve();
              else reject();
            }
          }).then(() => (img.decode ? img.decode().catch(() => {}) : undefined));
        };
        // Browsers without AVIF fall back to the WebP atlas.
        const imgReady = preload(src).catch((err) => {
          if (!low || src === low) throw err;
          src = low;
          return preload(low);
        });

        Promise.all([imgReady, heroDone]).then(() => {
          if (stopped) return;
          atlas.addEventListener("error", finishError, { once: true });
          atlas.setAttribute("href", src);
          atlas.setAttributeNS("http://www.w3.org/1999/xlink", "href", src);
          rafId = requestAnimationFrame(finishReady);
        }, finishError);
      }
    } else {
      onReady();
    }

    return {
      stop() {
        stopped = true;
        if (rafId) cancelAnimationFrame(rafId);
        rafId = 0;
      },
    };
  }

  function createLayout(el: HTMLElement, { flipGroup, bubble, rawHit, rawEyes, isIdle, isDismissed }: LayoutOptions) {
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
    let rect: Rect = baseRect;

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
      setPos: (x: number, y: number) => { posX = x; posY = y; },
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

  function bindDragAndFling(target: HTMLElement, cb: DragCallbacks) {
    let activePid: number | null = null, holdTimer = 0;
    let downX = 0, downY = 0, startPosX = 0, startPosY = 0, prevMoveX = 0;
    let samples: { x: number; y: number; t: number }[] = [];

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

    const endPointer = (e: PointerEvent, cancelled: boolean) => {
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

  function mascot(el: HTMLElement) {
    const d = el.dataset;
    if (!d.pose) d.pose = "stand";
    const flipGroup = el.querySelector(".m-flip");
    const headGroup = el.querySelector(".m-head-group")!;
    const irisL = el.querySelector(".m-iris-l")!;
    const irisR = el.querySelector(".m-iris-r")!;
    const rig = el.querySelector<HTMLElement>(".m-rig")!;
    const hitArea = el.querySelector<HTMLElement>(".m-hit-area");

    const cs = getComputedStyle(el);
    const nums = (s: string) => s.trim().split(/\s+/).map(Number);
    const rawHit = cs.getPropertyValue("--hit").split(",").map(nums);
    const rawEyes = nums(cs.getPropertyValue("--eyes"));
    const NECK = nums(cs.getPropertyValue("--neck"));

    let state: "idle" | "held" | "flung" | "dismissed" = "idle";
    let vx = 0, vy = 0, swingAngle = 0, swingVel = 0, flingRot = 0, flingSpin = 0;
    let ptr: [number, number] | null = null, near = false, over = false, visible = true, raf = 0, last = 0, ready = false;
    let dizzy = false, dizzyTimer = 0, hitTimes: number[] = [];
    let patting = false, patTravel = 0, patReversals = 0, patDir = 0, patLastX: number | null = null, patLastY: number | null = null;
    let patSegDist = 0, patRubBias = 0, patEndTimer = 0, patDecayTimer = 0, lastPatBubble = -Infinity;
    const cur = { px: 0, py: 0, hx: 0, hy: 0, hr: 0 };
    const tgt = { ...cur };
    const aimKeys = Object.keys(cur) as (keyof typeof cur)[];
    const wander = { x: 0, y: 0 };
    let lastPtrTime = -Infinity, wanderTimer = 0, greetTimer = 0;
    const isPtrActive = (now: number) => Boolean(ptr) && (over || now - lastPtrTime < 4000);
    let lastHead = "", lastIris = "";

    const bubble = createBubble(el, () => ready && state !== "dismissed");
    const layout = createLayout(el, {
      flipGroup, bubble, rawHit, rawEyes,
      isIdle: () => state === "idle",
      isDismissed: () => state === "dismissed",
    });
    const expr = createExpressions(el, d, {
      isIdle: () => state === "idle",
      isNeutral: () => state === "idle" && !dizzy && !patting,
      isOver: () => over,
      isDismissed: () => state === "dismissed",
      isVisible: () => visible,
      isReady: () => ready,
    });

    const resetPatTrack = () => {
      patTravel = 0;
      patReversals = 0;
      patDir = 0;
      patLastX = null;
      patLastY = null;
      patSegDist = 0;
      clearTimeout(patDecayTimer);
      patDecayTimer = 0;
    };

    const endPat = (restore = true) => {
      clearTimeout(patEndTimer);
      patEndTimer = 0;
      resetPatTrack();
      patRubBias = 0;
      if (!patting) return;
      patting = false;
      el.classList.remove("m-pat");
      if (restore) expr.onPatEnd();
      wake();
    };

    const startPat = () => {
      if (patting || dizzy || state !== "idle") return;
      patting = true;
      el.classList.add("m-pat");
      expr.onPatStart();
      const now = performance.now();
      if (now - lastPatBubble > PAT_BUBBLE_COOLDOWN_MS) {
        lastPatBubble = now;
        bubble.say(bubble.pick(PAT, "pat"), { ms: 2800, prio: 2 });
      }
      wake();
    };

    const clearDizzy = (recover = true) => {
      clearTimeout(dizzyTimer);
      dizzyTimer = 0;
      if (!dizzy) return;
      dizzy = false;
      el.classList.remove("m-dizzy");
      if (recover && state === "idle") {
        expr.onDizzyEnd();
        wake();
      }
    };

    const startDizzy = () => {
      endPat(false);
      hitTimes.length = 0;
      dizzy = true;
      el.classList.add("m-dizzy");
      expr.onDizzy();
      bubble.say(bubble.pick(DIZZY, "dizzy"), { ms: 3400, prio: 3, hurt: true });
      clearTimeout(dizzyTimer);
      dizzyTimer = setTimeout(() => clearDizzy(true), DIZZY_MS);
      wake();
    };

    const inPatZone = (x: number, y: number, r: Rect) => {
      const fx = (x - r.left) / r.width, fy = (y - r.top) / r.height;
      const [hx0, hy0, hx1, hy1] = layout.getGeom().HIT[0];
      return fx >= hx0 && fx <= hx1 && fy >= hy0 && fy <= hy0 + (hy1 - hy0) * PAT_HEAD_FRAC;
    };

    const scheduleWander = (delay: number) => {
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

    function aim(r: Rect) {
      const wasOver = over;
      const { HIT, EYES } = layout.getGeom();
      if (state !== "idle" || !r.width || !r.height) {
        near = over = false;
        for (const k of aimKeys) tgt[k] = 0;
      } else if (patting) {
        near = over = true;
        tgt.px = 0;
        tgt.py = 0;
        if (reduce) {
          tgt.hx = tgt.hy = tgt.hr = 0;
        } else {
          tgt.hx = patRubBias * 14;
          tgt.hy = 18 + Math.abs(patRubBias) * 6;
          tgt.hr = patRubBias * 5.5;
        }
      } else if (dizzy) {
        near = over = false;
        for (const k of aimKeys) tgt[k] = 0;
      } else if (!isPtrActive(performance.now())) {
        near = over = false;
        if (reduce) {
          for (const k of aimKeys) tgt[k] = 0;
        } else {
          tgt.px = wander.x;
          tgt.py = wander.y;
          tgt.hx = wander.x * 10;
          tgt.hy = wander.y * 5;
          tgt.hr = wander.x * 1.4;
        }
      } else {
        const [x, y] = ptr!;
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
        if (over && state === "idle" && !dizzy && !patting) {
          const now = performance.now();
          if (now - lastHoverBubble > 3500) {
            lastHoverBubble = now;
            bubble.say(bubble.pickOrCount(pageCopy().hover, "h"), { ms: 2800, prio: 1 });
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

    function frame(now: number) {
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
        for (const key of aimKeys) {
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
          if (visible && !document.hidden && state === "idle" && !dizzy && !patting) {
            expr.playWave(1600, 0);
            bubble.say(bubble.pick(pageCopy().greet, "g"), { ms: 3400, prio: 0 });
          }
        }, 600);
      });
    }, dismiss);

    let secIO: IntersectionObserver | null = null;
    if ("IntersectionObserver" in window) {
      const seen = new Set<string>();
      const io = secIO = new IntersectionObserver((entries) => {
        if (state !== "idle") return;
        for (const e of entries) {
          if (!e.isIntersecting) continue;
          const match = SECTIONS.find(([sel]) => e.target.matches(sel));
          if (match && !seen.has(match[0])) {
            seen.add(match[0]);
            bubble.say(match[1], { ms: 3000, prio: 0 });
            io.unobserve(e.target);
          }
        }
      }, { threshold: 0.35 });
      const watchSections = () => {
        io.disconnect();
        for (const [sel] of SECTIONS) {
          const target = !seen.has(sel) && document.querySelector(sel);
          if (target) io.observe(target);
        }
      };
      watchSections();
      addEventListener("pagechange", () => { if (state !== "dismissed") watchSections(); });
    }

    const onWinPointerMove = (e: PointerEvent) => {
      if (e.pointerType === "touch") return;
      lastPtrTime = performance.now();
      ptr = [e.clientX, e.clientY];
      if (ready && state === "idle" && !dizzy) {
        const r = layout.getRect();
        if (e.buttons !== 0 || el.classList.contains("m-bounce")) {
          if (patting) endPat(true);
          else resetPatTrack();
        } else if (r.width > 0 && inPatZone(e.clientX, e.clientY, r)) {
          const [hx0, , hx1] = layout.getGeom().HIT[0];
          const headCx = r.left + ((hx0 + hx1) * 0.5) * r.width;
          const headW = Math.max(1, (hx1 - hx0) * r.width);
          patRubBias = clamp((e.clientX - headCx) / (headW * 0.45), -1, 1);

          if (patLastX !== null) {
            const dx = e.clientX - patLastX, dy = e.clientY - patLastY!;
            const dist = Math.hypot(dx, dy);
            if (dist > 0.5 && dist < r.width * 1.5) {
              patTravel += dist;
              if (Math.abs(dx) >= 1.5) {
                const dir = dx > 0 ? 1 : -1;
                if (patDir === 0 || dir === patDir) {
                  patDir = dir;
                  patSegDist += Math.abs(dx);
                } else if (patSegDist >= r.width * PAT_STEP_MIN) {
                  patReversals++;
                  patDir = dir;
                  patSegDist = Math.abs(dx);
                }
              }
            }
          }
          patLastX = e.clientX;
          patLastY = e.clientY;
          clearTimeout(patDecayTimer);
          patDecayTimer = setTimeout(resetPatTrack, PAT_DECAY_MS);

          if (!patting && ((patReversals >= PAT_REVERSALS && patTravel >= r.width * PAT_MIN_TRAVEL) || patTravel >= r.width * PAT_CIRCULAR_TRAVEL)) {
            startPat();
          }
          if (patting) {
            clearTimeout(patEndTimer);
            patEndTimer = setTimeout(() => endPat(true), PAT_IDLE_END_MS);
          }
        } else {
          resetPatTrack();
          if (patting) {
            clearTimeout(patEndTimer);
            patEndTimer = setTimeout(() => endPat(true), PAT_LEAVE_END_MS);
          }
        }
      }
      if (state === "idle") wake();
    };
    const onWinMouseOut = (e: MouseEvent) => {
      if (!e.relatedTarget) {
        ptr = null;
        endPat(true);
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
        endPat(false);
        clearDizzy(false);
        hitTimes.length = 0;
        state = "held";
        el.classList.remove("m-bounce", "m-land", "m-wave");
        el.classList.add("is-held");
        expr.onHold();
        for (const k of aimKeys) cur[k] = tgt[k] = 0;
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
        endPat(false);
        if (!reduce) {
          el.classList.remove("m-bounce", "m-land");
          void rig.getBoundingClientRect();
          el.classList.add("m-bounce");
        }
        if (dizzy) {
          clearTimeout(dizzyTimer);
          dizzyTimer = setTimeout(() => clearDizzy(true), DIZZY_EXTEND_MS);
          d.pose = "startled";
          d.eyes = "dizzy";
          d.mouth = "dizzy";
          if (Math.random() < 0.5) {
            bubble.say(bubble.pick(DIZZY, "dizzy"), { ms: 3000, prio: 3, hurt: true });
          }
          return;
        }
        const now = performance.now();
        hitTimes.push(now);
        while (hitTimes.length && now - hitTimes[0] > DIZZY_WINDOW_MS) hitTimes.shift();
        if (hitTimes.length >= DIZZY_HITS) {
          startDizzy();
          return;
        }
        expr.onTap();
        bubble.say(bubble.pickOrCount(HURT, "c"), { ms: 2000, prio: 2, hurt: true });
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
      clearTimeout(dizzyTimer);
      clearTimeout(patEndTimer);
      clearTimeout(patDecayTimer);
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

  for (const el of document.querySelectorAll<HTMLElement>(".mascot")) mascot(el);
})();
