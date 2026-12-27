/*!
 * trailerkit runtime: building blocks for launch videos written as one HTML page.
 * Load after GSAP 3 as classic scripts (they also work from file://):
 *   <link rel="stylesheet" href="trailerkit.css">
 *   <script src="https://cdn.jsdelivr.net/npm/gsap@3.12.5/dist/gsap.min.js"></script>
 *   <script src="trailerkit.js"></script>
 * API reference: docs/components.md. Page contract: docs/page-contract.md.
 *
 * The text-motion helpers (splitChars, blurTween and the enter/exit doors) are adapted from
 * the Bang Motion skill starter, MIT License, Copyright (c) 2026 Bang Tutorial,
 * https://github.com/bangtutorial/bang-motion. See NOTICE.
 */
(function (global) {
  'use strict';
  const NS = 'http://www.w3.org/2000/svg';
  const $ = (s, r = document) => (typeof s === 'string' ? r.querySelector(s) : s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const el = (tag, cls, parent) => { const e = document.createElement(tag); if (cls) e.className = cls; if (parent) parent.appendChild(e); return e; };

  /** Seeded PRNG: the same numbers every run. Never use Math.random in a video. */
  function rng(seed) {
    return () => { seed |= 0; seed = (seed + 0x6d2b79f5) | 0; let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
  }

  /**
   * Styles: a directing preset chosen with create({ style }). Each sets the defaults of the blocks
   * (caption doors, camera ease, appear, wipe, backdrop, sound level) and of the score; anything
   * passed explicitly still wins. The stage gets the class tk-style-<name> for the type treatment.
   * The rules for writing each style (story, pacing, captions) are in the skill's styles.md.
   */
  const STYLES = {
    classic: { caption: { enter: 'up', exit: 'up', pocket: true }, ease: 'power2.inOut', appear: { y: 40, scale: 1, dur: 0.6, ease: 'power3.out' },
      wipe: 'sweep', breathe: 0.006, grain: 0.07, bpm: 96, mood: 'lift', genre: 'pop', fx: 1 },
    keynote: { caption: { enter: 'rise', exit: 'fade', pocket: false }, ease: 'expo.inOut', appear: { y: 70, scale: 0.96, dur: 1.2, ease: 'expo.out' },
      wipe: 'fade', breathe: 0.003, grain: 0.04, bpm: 72, mood: 'air', genre: 'cinematic', fx: 0.55 },
    pitch: { caption: { enter: 'cut', exit: 'cut', pocket: false }, ease: 'power3.inOut', appear: { y: 0, scale: 1, dur: 0.2, ease: 'power2.out' },
      wipe: 'cut', breathe: 0, grain: 0.05, bpm: 100, mood: 'lift', genre: 'lofi', fx: 0.9 },
    hype: { caption: { enter: 'slam', exit: 'cut', pocket: false }, ease: 'expo.inOut', appear: { y: 0, scale: 0.86, dur: 0.35, ease: 'expo.out' },
      wipe: 'slam', breathe: 0.01, grain: 0.09, bpm: 124, mood: 'drive', genre: 'trap', fx: 1 },
    // studio: a motion-designer promo; its blocks (stairs, burst, halftone, orbit, tilt, ...) are in fx.js
    studio: { caption: { enter: 'rise', exit: 'cut', pocket: false }, ease: 'expo.inOut', appear: { y: 0, scale: 0.92, dur: 0.5, ease: 'expo.out' },
      wipe: 'slam', breathe: 0.008, grain: 0.05, bpm: 120, mood: 'drive', genre: 'garage', fx: 1 },
  };

  function create(opts = {}) {
    if (!global.gsap) throw new Error('trailerkit: load GSAP before trailerkit.js');
    const W = opts.width ?? 1920, H = opts.height ?? 1080, DURATION = opts.duration;
    if (!(DURATION > 0)) throw new Error('trailerkit: create({ duration }) needs the length in seconds');
    const STYLE = opts.style ?? 'classic', ST = STYLES[STYLE];
    if (!ST) throw new Error(`trailerkit: unknown style "${STYLE}" (use ${Object.keys(STYLES).join(', ')})`);
    const Q = new URLSearchParams(location.search);
    const RENDER = Q.has('render');

    // ---------------- stage and layers ----------------
    const stage = $('.tk-stage');
    if (!stage) throw new Error('trailerkit: the page needs a <div class="tk-stage">');
    Object.assign(stage.style, { width: W + 'px', height: H + 'px' });
    stage.classList.add('tk-style-' + STYLE);
    const world = $('.tk-world', stage) || el('div', 'tk-world', stage);
    const hud = $('.tk-hud', stage) || el('div', 'tk-hud', stage);
    const filters = document.createElementNS(NS, 'svg'); filters.setAttribute('class', 'tk-filters');
    const defs = document.createElementNS(NS, 'defs'); filters.appendChild(defs); document.body.prepend(filters);
    const fit = () => { const s = Math.min(innerWidth / W, innerHeight / H); stage.style.transform = `translate(-50%,-50%) scale(${s})`; };
    addEventListener('resize', fit); fit();

    const tl = gsap.timeline({ paused: true });
    const SFX = [];
    /** Schedule a sound effect. Types: click key pop marker whoosh swell fly fold shutter fall rise chime. */
    const sfx = (type, at, o = {}) => { SFX.push({ type, at, ...o }); };
    const frameFns = [];
    const onFrame = (fn) => { frameFns.push(fn); };

    // ---------------- camera ----------------
    const CAM = { s: 1, x: W / 2, y: H / 2 };
    const breathe = opts.breathe ?? ST.breathe;
    function render(t) {
      const s = CAM.s * (1 + breathe * Math.sin(t * 0.55));
      world.style.transform = `translate(${(W / 2 - CAM.x * s).toFixed(2)}px,${(H / 2 - CAM.y * s).toFixed(2)}px) scale(${s.toFixed(5)})`;
      for (const fn of frameFns) fn(t);
    }
    /** World-space rect of an element. Measure in build(), where the camera is at rest. */
    function rect(target) {
      const e = $(target); if (!e) throw new Error('trailerkit: no element ' + target);
      const wr = world.getBoundingClientRect(), k = wr.width / world.offsetWidth, r = e.getBoundingClientRect();
      return { x: (r.left - wr.left) / k, y: (r.top - wr.top) / k, w: r.width / k, h: r.height / k,
        get cx() { return this.x + this.w / 2; }, get cy() { return this.y + this.h / 2; } };
    }
    /** A point from an element/selector (its centre) or {x, y}, plus optional dx/dy. */
    function pt(target, { dx = 0, dy = 0 } = {}) {
      if (target && typeof target === 'object' && 'x' in target && !(target instanceof Element)) return { x: target.x + dx, y: target.y + dy };
      const r = rect(target); return { x: r.cx + dx, y: r.cy + dy };
    }
    const camera = {
      /** Frame `target` (element or {x,y}) at zoom `zoom` from the start. */
      set(target, { zoom = 1, dx = 0, dy = 0 } = {}) { const p = pt(target, { dx, dy }); tl.set(CAM, { s: zoom, x: p.x, y: p.y }, 0); },
      /** Move the camera to `target` over `dur` seconds. */
      move(at, dur, target, { zoom = 1, dx = 0, dy = 0, ease = ST.ease } = {}) {
        const p = pt(target, { dx, dy }); tl.to(CAM, { s: zoom, x: p.x, y: p.y, duration: dur, ease }, at); },
      /** Back to the whole stage. */
      reset(at, dur = 0.9, ease = ST.ease) { tl.to(CAM, { s: 1, x: W / 2, y: H / 2, duration: dur, ease }, at); },
      /** A fast punch-in on `target` that lands hard (hype): `dur` 0.35 s, expo.out. */
      punch(at, target, { zoom = 1.3, dur = 0.35, dx = 0, dy = 0, sound = false } = {}) {
        const p = pt(target, { dx, dy }); tl.to(CAM, { s: zoom, x: p.x, y: p.y, duration: dur, ease: 'expo.out' }, at);
        if (sound) sfx('whoosh', at - 0.1, { dur: dur + 0.15 }); },
    };

    // ---------------- text motion (adapted from Bang Motion, MIT) ----------------
    let fc = 0;
    function makeBlur() {
      const id = 'tkmb' + fc++, f = document.createElementNS(NS, 'filter'); f.id = id;
      for (const [k, v] of [['x', '-70%'], ['y', '-70%'], ['width', '240%'], ['height', '240%']]) f.setAttribute(k, v);
      const g = document.createElementNS(NS, 'feGaussianBlur'); g.setAttribute('stdDeviation', '0 0'); f.appendChild(g); defs.appendChild(f);
      return { url: `url(#${id})`, node: g };
    }
    /** Directional motion blur on `el` from `from` to `to` px. */
    function blurTween(target, at, from, to, dur, { ease = 'power3.out', ax = 1, ay = 0.08 } = {}) {
      const b = makeBlur(), o = { v: from }, e = $(target);
      tl.set(e, { filter: b.url }, at);
      tl.to(o, { v: to, duration: dur, ease, onUpdate() { b.node.setAttribute('stdDeviation', `${(o.v * ax).toFixed(2)} ${(o.v * ay).toFixed(2)}`); } }, at);
      tl.set(e, { filter: 'none' }, at + dur);
    }
    const VERT = { ax: 0.1, ay: 1 };
    /** Split an element's text into per-letter spans (grouped by word). Returns the letters. */
    function splitChars(target) {
      const e = $(target), words = (e.textContent || '').split(' '), out = []; e.textContent = '';
      words.forEach((w, i) => {
        const wr = el('span', 'tk-wd', e);
        for (const c of w) { const s = el('span', 'tk-ch', wr); s.textContent = c; out.push(s); }
        if (i < words.length - 1) { const sp = el('span', 'tk-ch', e); sp.innerHTML = '&nbsp;'; out.push(sp); }
      });
      return out;
    }
    const enter = {
      up: (ch, e, at, { dur = 0.8, st = 0.022 } = {}) => { tl.fromTo(ch, { opacity: 0, yPercent: 60, scaleY: 1.4 }, { opacity: 1, yPercent: 0, scaleY: 1, duration: dur, ease: 'power4.out', stagger: st, immediateRender: false }, at); blurTween(e, at, 26, 0, dur, VERT); },
      left: (ch, e, at, { dur = 0.75, st = 0.018 } = {}) => { tl.fromTo(ch, { opacity: 0, xPercent: -45 }, { opacity: 1, xPercent: 0, duration: dur, ease: 'power4.out', stagger: st, immediateRender: false }, at); blurTween(e, at, 46, 0, dur, { ease: 'power4.out' }); },
      right: (ch, e, at, { dur = 0.75, st = 0.018 } = {}) => { tl.fromTo(ch, { opacity: 0, xPercent: 45 }, { opacity: 1, xPercent: 0, duration: dur, ease: 'power4.out', stagger: { each: st, from: 'end' }, immediateRender: false }, at); blurTween(e, at, 46, 0, dur, { ease: 'power4.out' }); },
      words: (ch, e, at, { dur = 0.6, st = 0.12 } = {}) => { tl.set(ch, { opacity: 1 }, at); tl.fromTo($$('.tk-wd', e), { opacity: 0, yPercent: 40, rotateX: -55 }, { opacity: 1, yPercent: 0, rotateX: 0, duration: dur, ease: 'back.out(1.6)', stagger: st, immediateRender: false }, at); },
      fade: (ch, e, at, { dur = 0.6 } = {}) => { tl.fromTo(ch, { opacity: 0 }, { opacity: 1, duration: dur, ease: 'power2.out', immediateRender: false }, at); blurTween(e, at, 8, 0, dur, { ease: 'power2.out', ax: 1, ay: 1 }); },
      /** keynote: the line drifts up into place and sharpens, letters a breath apart. */
      rise: (ch, e, at, { dur = 1.2, st = 0.012 } = {}) => { tl.fromTo(ch, { opacity: 0, yPercent: 35 }, { opacity: 1, yPercent: 0, duration: dur, ease: 'expo.out', stagger: st, immediateRender: false }, at); blurTween(e, at, 10, 0, dur * 0.7, { ease: 'power2.out', ax: 1, ay: 1 }); },
      /** hype: letters land from large and blurred, hard. */
      slam: (ch, e, at, { dur = 0.32, st = 0.012 } = {}) => { tl.fromTo(ch, { opacity: 0, scale: 1.9 }, { opacity: 1, scale: 1, duration: dur, ease: 'expo.out', stagger: st, immediateRender: false }, at); blurTween(e, at, 22, 0, dur + 0.1, { ease: 'expo.out', ax: 1, ay: 1 }); },
      /** pitch: there on the frame, like a cut. */
      cut: (ch, e, at) => { tl.fromTo(ch, { opacity: 0 }, { opacity: 1, duration: 0.001, immediateRender: false }, at); },
    };
    const exit = {
      up: (ch, e, at, { dur = 0.4, st = 0.008 } = {}) => { tl.to(ch, { opacity: 0, yPercent: -70, duration: dur, ease: 'power2.in', stagger: st }, at); blurTween(e, at, 0, 40, dur + 0.1, { ease: 'power2.in', ...VERT }); },
      down: (ch, e, at, { dur = 0.4, st = 0.008 } = {}) => { tl.to(ch, { opacity: 0, yPercent: 70, duration: dur, ease: 'power2.in', stagger: st }, at); blurTween(e, at, 0, 40, dur + 0.1, { ease: 'power2.in', ...VERT }); },
      left: (ch, e, at, { dur = 0.4, st = 0.008 } = {}) => { tl.to(ch, { opacity: 0, xPercent: -60, duration: dur, ease: 'power2.in', stagger: st }, at); blurTween(e, at, 0, 50, dur + 0.1, { ease: 'power2.in' }); },
      fade: (ch, e, at, { dur = 0.4 } = {}) => { tl.to(ch, { opacity: 0, duration: dur, ease: 'power2.in' }, at); blurTween(e, at, 0, 10, dur + 0.1, { ease: 'power2.in', ax: 1, ay: 1 }); },
      cut: (ch, e, at) => { tl.to(ch, { opacity: 0, duration: 0.001 }, at); },
    };
    function letters(e) {
      let parts = $$('.txt', e);
      if (!parts.length) { const s = el('span', 'txt'); while (e.firstChild) s.appendChild(e.firstChild); e.appendChild(s); parts = [s]; }
      return parts.flatMap(splitChars);
    }
    /**
     * A caption on the hud: enters at `at`, leaves at `out` (null keeps it). Text inside `.txt` spans
     * is animated; anything else in the element (icons, key caps) just appears with it.
     */
    function caption(target, at, out, { enter: en = ST.caption.enter, exit: ex = ST.caption.exit, pocket = ST.caption.pocket, dur } = {}) {
      if (!enter[en]) throw new Error(`trailerkit: unknown caption enter "${en}" (use ${Object.keys(enter).join(', ')})`);
      if (!exit[ex]) throw new Error(`trailerkit: unknown caption exit "${ex}" (use ${Object.keys(exit).join(', ')})`);
      const e = $(target), ch = letters(e);
      let pk = $('.tk-pocket', e); if (pocket && !pk) { pk = el('i', 'tk-pocket'); e.prepend(pk); }
      tl.set(e, { autoAlpha: 1 }, at);
      if (pk) tl.fromTo(pk, { opacity: 0 }, { opacity: 1, duration: 0.4, immediateRender: false }, at);
      enter[en](ch, e, at, dur ? { dur } : {});
      if (out != null) {
        exit[ex](ch, e, out);
        if (pk) tl.to(pk, { opacity: 0, duration: 0.35 }, out + 0.05);
        tl.set(e, { autoAlpha: 0 }, out + (ex === 'cut' ? 0.001 : 0.5));
      }
      return { el: e, letters: ch };
    }
    /** Like caption() but for any element, without a pocket, and it stays. */
    const title = (target, at, { enter: en = ST.caption.enter, dur } = {}) => caption(target, at, null, { enter: en, pocket: false, dur });
    /**
     * Kinetic type (hype): the words of `target` land one at a time in the same place, each replacing
     * the last, `every` seconds apart (default: one beat of the score). The last word stays until `out`
     * (null keeps it). Returns the time the last word lands.
     */
    function kinetic(target, at, out, { every = 60 / bpm, enter: en = 'slam', sound = false } = {}) {
      const e = $(target), words = (e.textContent || '').trim().split(/\s+/); e.textContent = ''; e.classList.add('tk-kinetic');
      tl.set(e, { autoAlpha: 1 }, at);
      words.forEach((w, i) => {
        const s = el('span', 'tk-kw', e); s.textContent = w; gsap.set(s, { xPercent: -50 });
        const t = at + i * every, ch = splitChars(s); enter[en](ch, s, t);
        if (i < words.length - 1) tl.set(s, { autoAlpha: 0 }, at + (i + 1) * every);
        else if (out != null) tl.set(s, { autoAlpha: 0 }, out);
        if (sound) sfx(sound, t);
      });
      if (out != null) tl.set(e, { autoAlpha: 0 }, out);
      return at + (words.length - 1) * every;
    }

    // ---------------- cursor ----------------
    const curEl = document.createElementNS(NS, 'svg'); curEl.setAttribute('class', 'tk-cursor'); curEl.setAttribute('viewBox', '0 0 26 30');
    curEl.innerHTML = '<path d="M3 2 L3 24 L9 18.5 L13 27.5 L17 25.8 L13 17 L21 17 Z" fill="#111" stroke="#fff" stroke-width="2" stroke-linejoin="round"/>';
    world.appendChild(curEl);
    // the tip of the arrow is at (4, 3) px inside the element
    const tip = (p) => ({ x: p.x - 4, y: p.y - 3 });
    const cursor = {
      el: curEl,
      place(at, target, o) { const p = tip(pt(target, o)); if (at <= 0) gsap.set(curEl, p); tl.set(curEl, p, at); },
      show(at, dur = 0.2) { tl.to(curEl, { opacity: 1, duration: dur }, at); },
      hide(at, dur = 0.2) { tl.to(curEl, { opacity: 0, duration: dur }, at); },
      /** Glide to `target` over `dur` seconds. */
      move(at, dur, target, { ease = 'power2.inOut', ...o } = {}) { tl.to(curEl, { ...tip(pt(target, o)), duration: dur, ease }, at); },
      /** Click at `target` (or where the cursor is headed): press, ripple and a click sound. */
      click(at, target, o) {
        const p = pt(target, o), r = el('i', 'tk-ripple', world); r.style.left = p.x + 'px'; r.style.top = p.y + 'px';
        tl.fromTo(r, { opacity: 1, scale: 0.3 }, { opacity: 0, scale: 1.5, duration: 0.45, ease: 'power1.out', immediateRender: false }, at);
        tl.fromTo(curEl, { scale: 1 }, { scale: 0.86, duration: 0.08, yoyo: true, repeat: 1, immediateRender: false, transformOrigin: '0 0' }, at);
        sfx('click', at);
      },
    };

    // ---------------- UI motion ----------------
    /** Type `text` into an element. Returns the time typing ends. */
    function type(target, text, at, { dur, cps = 22, sound = true, hide } = {}) {
      const e = $(target); dur ??= text.length / cps; const o = { i: 0 };
      if (hide) tl.set($(hide), { display: 'none' }, at);
      tl.fromTo(o, { i: 0 }, { i: text.length, duration: dur, ease: 'none', immediateRender: false, onUpdate() { e.textContent = text.slice(0, Math.round(o.i)); } }, at);
      if (sound) for (let k = 0; k < text.length; k++) if (text[k] !== ' ') sfx('key', at + (k * dur) / text.length, { k });
      return at + dur;
    }
    /** Change an element's text at `at` (a status, a number, a label). Scrubbing back restores it. */
    function text(target, at, value) {
      const e = $(target), before = e.textContent, o = { p: 0 };
      tl.fromTo(o, { p: 0 }, { p: 1, duration: 0.001, immediateRender: false, onUpdate() { e.textContent = o.p >= 1 ? value : before; } }, at);
    }
    /** Blink an element (a text caret) from `at` until `until`. */
    function blink(target, at, until, { rate = 0.5 } = {}) {
      const n = Math.max(1, Math.floor((until - at) / rate)); tl.to($(target), { opacity: 0, duration: 0.01, repeat: n, yoyo: true, repeatDelay: rate - 0.01 }, at);
    }
    // pop and appear use autoAlpha, so an element hidden with `visibility: hidden` in CSS shows too.
    /** Pop in (menus, toasts, popovers), hidden until `at`. Optional x/y places it first. */
    function pop(target, at, { x, y, from = 0.9, sound = true, soft = false } = {}) {
      const e = $(target); if (x != null || y != null) gsap.set(e, { left: x, top: y });
      gsap.set(e, { autoAlpha: 0 });
      tl.fromTo(e, { autoAlpha: 0, scale: from }, { autoAlpha: 1, scale: 1, duration: 0.22, ease: 'back.out(2)', immediateRender: false }, at);
      if (sound) sfx('pop', at, { soft });
    }
    /** Rise into place (cards, windows). The element is hidden until `at`. */
    function appear(target, at, { y = ST.appear.y, scale = ST.appear.scale, dur = ST.appear.dur, ease = ST.appear.ease, sound } = {}) {
      gsap.set($(target), { autoAlpha: 0 });
      tl.fromTo($(target), { autoAlpha: 0, y, scale }, { autoAlpha: 1, y: 0, scale: 1, duration: dur, ease, immediateRender: false }, at);
      if (sound) sfx(sound, at, { dur });
    }
    /** Fade out (optionally drifting by y). */
    function vanish(target, at, { y = 0, dur = 0.3, ease = 'power2.in' } = {}) { tl.to($(target), { opacity: 0, y, duration: dur, ease }, at); }
    /** A button press: scale down and back, with a click sound. */
    function press(target, at, { sound = true } = {}) {
      tl.fromTo($(target), { scale: 1 }, { scale: 0.92, duration: 0.08, yoyo: true, repeat: 1, immediateRender: false }, at); if (sound) sfx('click', at);
    }
    /** Highlighter sweep across an element with class tk-marker. */
    function marker(target, at, { dur = 0.45, sound = true } = {}) {
      tl.fromTo($(target), { '--p': 0 }, { '--p': 1, duration: dur, ease: 'power2.inOut', immediateRender: false }, at); if (sound) sfx('marker', at, { dur });
    }
    /** Words appear one by one, like a streamed AI answer. */
    function stream(target, at, dur, { sound = false } = {}) {
      const e = $(target), walk = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), nodes = [];
      while (walk.nextNode()) nodes.push(walk.currentNode);
      for (const n of nodes) {
        if (!n.textContent.trim()) continue; const frag = document.createDocumentFragment();
        for (const part of n.textContent.split(/(\s+)/)) { if (!part) continue;
          if (/^\s+$/.test(part)) frag.appendChild(document.createTextNode(part)); else { const s = el('span', 'tk-w'); s.textContent = part; frag.appendChild(s); } }
        n.replaceWith(frag);
      }
      const ws = $$('.tk-w', e); gsap.set(ws, { opacity: 0 });
      tl.fromTo(ws, { opacity: 0 }, { opacity: 1, duration: 0.12, stagger: dur / ws.length, ease: 'none', immediateRender: false }, at);
      if (sound) sfx('swell', at, { dur });
      return ws;
    }
    /** Count a number from `from` to `to`. `format` turns the value into text. */
    function count(target, at, dur, from, to, { format = (v) => Math.round(v).toLocaleString('en-US'), ease = 'power2.out' } = {}) {
      const e = $(target), o = { v: from }; e.textContent = format(from);
      tl.fromTo(o, { v: from }, { v: to, duration: dur, ease, immediateRender: false, onUpdate() { e.textContent = format(o.v); } }, at);
    }
    /** Draw an SVG path or line, like a chart line being plotted. */
    function draw(target, at, dur, { ease = 'power2.out' } = {}) {
      const p = $(target), L = p.getTotalLength(); gsap.set(p, { strokeDasharray: L, strokeDashoffset: L });
      tl.to(p, { strokeDashoffset: 0, duration: dur, ease }, at);
    }
    /** A terminal (.tk-terminal) you can type commands into and print output to. */
    function terminal(target) {
      const t = $(target), body = $('.tk-term-body', t) || t;
      const line = (cls) => el('div', 'tk-line ' + cls, body);
      return {
        /** Clear the screen at `at` (like Ctrl-L): every line printed so far disappears. */
        clear(at) { const ls = [...body.querySelectorAll('.tk-line')]; tl.set(ls, { visibility: 'hidden', position: 'absolute' }, at); },
        cmd(at, text, { dur, prompt = '$', cps = 16 } = {}) {
          const l = line('tk-cmd'); const p = el('span', 'tk-prompt', l); p.textContent = prompt; const ty = el('span', '', l);
          tl.set(l, { display: 'block' }, at); return type(ty, text, at + 0.05, { dur, cps });
        },
        /** Print lines (strings may contain markup such as <span class="tk-ok">✓</span>). */
        out(at, lines, { stagger = 0.12, sound = false } = {}) {
          [].concat(lines).forEach((h, i) => { const l = line('tk-out'); l.innerHTML = h; tl.set(l, { display: 'block' }, at + i * stagger); if (sound) sfx('pop', at + i * stagger, { soft: true }); });
          return at + ([].concat(lines).length - 1) * stagger;
        },
      };
    }

    // ---------------- transitions and backdrop ----------------
    /**
     * Cover the screen, to cut to an end card. Kinds: sweep (the accent sweeps across), fade (fade
     * through the paper colour), cut (paper, instantly), slam (the accent closes in from the middle).
     * The default comes from the style.
     */
    function wipe(at, { kind = ST.wipe, dur, color, sound = true } = {}) {
      if (kind === 'sweep') {
        dur ??= 0.65; const w = el('div', 'tk-wipe', hud); if (color) w.style.background = color;
        tl.fromTo(w, { scaleX: 0 }, { scaleX: 1, duration: dur, ease: 'power3.inOut', immediateRender: false }, at);
        if (sound) sfx('marker', at, { dur: dur - 0.05, big: 1 });
        return w;
      }
      const w = el('div', 'tk-cover', hud); w.style.background = color ?? (kind === 'slam' ? 'var(--tk-accent)' : 'var(--tk-paper)');
      if (kind === 'fade') { dur ??= 0.8; tl.fromTo(w, { opacity: 0 }, { opacity: 1, duration: dur, ease: 'sine.inOut', immediateRender: false }, at); }
      else if (kind === 'cut') tl.fromTo(w, { opacity: 0 }, { opacity: 1, duration: 0.001, immediateRender: false }, at);
      else if (kind === 'slam') {
        dur ??= 0.3; tl.set(w, { opacity: 1 }, at);
        tl.fromTo(w, { clipPath: 'inset(50% 0% 50% 0%)' }, { clipPath: 'inset(0% 0% 0% 0%)', duration: dur, ease: 'expo.in', immediateRender: false }, at);
        if (sound) sfx('whoosh', at - 0.15, { dur: dur + 0.2 });
      } else throw new Error(`trailerkit: unknown wipe kind "${kind}" (use sweep, fade, cut, slam)`);
      return w;
    }
    /** A white flash over a rect (a screenshot or snip). */
    function flash(at, target, { sound = true } = {}) {
      const r = target ? rect(target) : { x: 0, y: 0, w: W, h: H }, f = el('div', 'tk-flash', world);
      Object.assign(f.style, { left: r.x + 'px', top: r.y + 'px', width: r.w + 'px', height: r.h + 'px' });
      tl.fromTo(f, { opacity: 0 }, { opacity: 0.9, duration: 0.06, yoyo: true, repeat: 1, immediateRender: false }, at); if (sound) sfx('shutter', at);
    }
    /** Two slow light pools and living film grain behind everything. */
    function backdrop({ grain = ST.grain } = {}) {
      const bg = el('div', 'tk-bg'); stage.prepend(bg); const l1 = el('i', 'tk-l1', bg), l2 = el('i', 'tk-l2', bg);
      const gr = grain ? el('div', 'tk-grain', stage) : null; if (gr) gr.style.opacity = grain;
      onFrame((t) => {
        l1.style.transform = `translate(${Math.sin(t * 0.11) * 160}px,${Math.cos(t * 0.09) * 110}px)`;
        l2.style.transform = `translate(${Math.cos(t * 0.13) * -180}px,${Math.sin(t * 0.1) * 120}px)`;
        if (gr) { const g = Math.floor(t * 12); gr.style.transform = `translate(${((g * 37) % 64) - 32}px,${((g * 53) % 64) - 32}px)`; }
      });
    }
    /** Add window chrome to .tk-browser (data-url) and .tk-window / .tk-terminal (data-title). */
    function decorate() {
      for (const w of $$('.tk-browser,.tk-window,.tk-terminal', stage)) {
        if ($('.tk-chrome', w)) continue;
        const c = el('div', 'tk-chrome'); for (let i = 0; i < 3; i++) el('i', '', c);
        const label = w.dataset.url ?? w.dataset.title;
        if (label) { const s = el('span', w.classList.contains('tk-browser') ? 'tk-url' : 'tk-title', c); s.textContent = label; }
        w.prepend(c);
      }
    }
    decorate();

    // ---------------- audio ----------------
    const MUSIC = { mode: opts.music?.mode ?? (opts.score === false ? 'none' : 'generate'), src: opts.music?.src ?? null, start: opts.music?.start ?? 0, gain: opts.music?.gain ?? 1 };
    if (Q.has('src')) { MUSIC.mode = 'track'; MUSIC.src = Q.get('src'); }
    if (Q.has('music')) MUSIC.mode = Q.get('music');
    if (Q.has('start')) MUSIC.start = +Q.get('start');
    if (Q.has('gain')) MUSIC.gain = +Q.get('gain');
    // window.__trailerkitScore (set by `render --music-ref`) is merged last, so a reference track can
    // swap the music under an existing page
    const score = opts.score === false ? null : normScore({ bpm: ST.bpm, key: 'F', genre: ST.genre, sections: [{ at: 0, mood: ST.mood }, { at: Math.max(0, DURATION - 5.5), mood: 'resolve' }], ...(opts.score || {}),
      ...(global.__trailerkitScore && typeof global.__trailerkitScore === 'object' ? global.__trailerkitScore : {}) });
    const buildAudio = (stem) => renderAudio({ stem, DURATION, SFX, score, fx: ST.fx });

    // ---------------- video clips ----------------
    const clips = [];
    /**
     * Play a <video> in sync with the timeline: from `at` for `dur` seconds, starting `from` seconds
     * into the file. Renders seek it frame by frame, so it never drifts. Use WebM (VP9) or MP4 (H.264).
     */
    function clip(target, at, { from = 0, dur, rate = 1 } = {}) {
      const v = $(target); v.muted = true; v.playsInline = true; v.preload = 'auto';
      clips.push({ v, at, from, dur, rate });
    }
    const clipTime = (c, t) => c.from + Math.min(Math.max(t - c.at, 0), c.dur) * c.rate;
    function seekClips(t) {
      const waits = [];
      for (const c of clips) {
        const want = clipTime(c, t);
        if (Math.abs(c.v.currentTime - want) > 0.004) { waits.push(new Promise((r) => c.v.addEventListener('seeked', r, { once: true }))); c.v.currentTime = want; }
      }
      return Promise.all(waits);
    }
    function syncClips(t, playing) { // preview: let videos play, correcting drift
      for (const c of clips) {
        const inside = t >= c.at && t < c.at + c.dur;
        if (playing && inside) { c.v.playbackRate = c.rate; if (c.v.paused) { c.v.currentTime = clipTime(c, t); c.v.play().catch(() => {}); } else if (Math.abs(c.v.currentTime - clipTime(c, t)) > 0.2) c.v.currentTime = clipTime(c, t); }
        else { if (!c.v.paused) c.v.pause(); if (Math.abs(c.v.currentTime - clipTime(c, t)) > 0.04) c.v.currentTime = clipTime(c, t); }
      }
    }
    const bpm = score?.bpm ?? 96;
    /** Time of the n-th beat (or bar) after `from`, on the score's tempo. Land cuts on these. */
    const beat = (n, from = 0) => from + (n * 60) / bpm;
    const bar = (n, from = 0) => from + (n * 240) / bpm;

    // ---------------- seek, contract, preview ----------------
    const seek = (t) => { tl.pause(); tl.time(t, false); if (gsap.ticker.tick) gsap.ticker.tick(); render(t); return seekClips(t); };
    let musicBuf = null, sfxBuf = null;
    const api = {
      W, H, DURATION, tl, seek, ready: false, music: MUSIC, style: STYLE,
      stems: {
        music: score ? async () => wavBase64((musicBuf ??= await buildAudio('music'))) : undefined,
        sfx: async () => wavBase64((sfxBuf ??= await buildAudio('sfx'))),
      },
    };
    global.trailerkit = api;

    /** Build the video: `build` schedules everything on the timeline. Call once, last. */
    function start(build) {
      document.fonts.ready.then(async () => {
        world.style.transform = 'none';
        build();
        tl.to({}, { duration: 0.01 }, DURATION - 0.01);
        await Promise.all(clips.map((c) => (c.v.readyState >= 2 ? 0 : new Promise((r) => { c.v.addEventListener('loadeddata', r, { once: true }); c.v.addEventListener('error', r, { once: true }); }))));
        for (const c of clips) { if (c.v.error) throw new Error('trailerkit: cannot load video ' + c.v.currentSrc); if (!(c.dur > 0)) c.dur = Math.max(0, (c.v.duration - c.from) / c.rate); }
        await seek(0); api.ready = true;
        if (RENDER) return;
        preview();
        [sfxBuf, musicBuf] = await Promise.all([buildAudio('sfx'), score && MUSIC.mode === 'generate' ? buildAudio('music') : null]);
        autoplay();
      });
    }

    let actx = null, srcs = [], track = null, ui = null;
    function audioStop() { for (const s of srcs) { try { s.stop(); } catch (e) {} } srcs = []; if (track) track.pause(); }
    function audioStart() {
      if (!actx || actx.state !== 'running') return; audioStop(); const at = Math.min(tl.time(), DURATION - 0.01);
      for (const [buf, gain] of [[sfxBuf, 1], [MUSIC.mode === 'generate' ? musicBuf : null, MUSIC.gain]]) {
        if (!buf) continue; const s = actx.createBufferSource(), g = actx.createGain();
        s.buffer = buf; g.gain.value = gain; s.connect(g); g.connect(actx.destination); s.start(0, at); srcs.push(s);
      }
      // preview only: the level is approximate; renders level-match the track properly
      if (MUSIC.mode === 'track' && MUSIC.src) { track ??= new Audio(MUSIC.src); track.volume = Math.min(1, 0.5 * MUSIC.gain); track.currentTime = MUSIC.start + at; track.play().catch(() => {}); }
    }
    const play = (from) => { if (from != null) tl.time(from); tl.play(); audioStart(); if (ui) ui.btn.textContent = 'Pause'; };
    const pause = () => { tl.pause(); audioStop(); if (ui) ui.btn.textContent = 'Play'; };
    function preview() {
      const bar = el('div', 'tk-ui', document.body); const btn = el('button', '', bar); btn.textContent = 'Play';
      const rs = el('button', '', bar); rs.textContent = 'Restart';
      const scrub = el('input', '', bar); Object.assign(scrub, { type: 'range', min: 0, max: 1000, value: 0 }); const clock = el('span', '', bar);
      ui = { btn }; let scrubbing = false;
      (function frame() { const t = tl.time(); render(t); syncClips(t, !tl.paused()); clock.textContent = t.toFixed(2) + 's'; if (!scrubbing) scrub.value = String((t / DURATION) * 1000); requestAnimationFrame(frame); })();
      const toggle = () => { if (tl.paused()) { if (tl.progress() >= 1) tl.progress(0); play(); } else pause(); };
      btn.onclick = toggle; rs.onclick = () => play(0);
      scrub.addEventListener('pointerdown', () => { scrubbing = true; pause(); }); addEventListener('pointerup', () => (scrubbing = false));
      scrub.addEventListener('input', () => { tl.pause(); tl.time((scrub.value / 1000) * DURATION); });
      addEventListener('keydown', (e) => { if (e.code === 'Space') { e.preventDefault(); toggle(); } if (/^[rR]$/.test(e.key)) play(0); if (/^[hH]$/.test(e.key)) bar.classList.toggle('on'); });
      if (Q.has('debug')) bar.classList.add('on');
      tl.eventCallback('onComplete', () => play(0));
    }
    async function autoplay() {
      // start with sound if allowed; otherwise hold frame 0 and start on the first gesture
      actx = new AudioContext();
      try { await Promise.race([actx.resume(), new Promise((r) => setTimeout(r, 300))]); } catch (e) {}
      if (actx.state === 'running') play(0);
      else { const go = async () => { removeEventListener('pointerdown', go); removeEventListener('keydown', go); await actx.resume(); play(0); };
        addEventListener('pointerdown', go); addEventListener('keydown', go); }
    }

    return {
      W, H, DURATION, tl, stage, world, hud, rng, sfx, onFrame, rect, pt, start, beat, bar, clip, style: STYLE,
      camera, cursor, caption, title, kinetic, splitChars, blurTween,
      type, text, blink, pop, appear, vanish, press, marker, stream, count, draw, terminal,
      wipe, flash, backdrop,
    };
  }

  // =====================================================================
  // Audio: a generated score plus synthesized effects, rendered offline so
  // they are identical on every run. Both come from the same timeline.
  // =====================================================================
  /**
   * Check and normalise a score: bpm 60-180 (a fractional tempo keeps one decimal), key as a note name
   * (C, C#, Db ... B; also "A minor", "Am"), scale 'major' | 'minor', drop (seconds) and snap.
   */
  function normScore(sc) {
    const bpm = Math.round(+sc.bpm * 10) / 10;
    if (!(bpm >= 60 && bpm <= 180)) throw new Error(`trailerkit: score bpm must be 60-180 (got ${sc.bpm})`);
    let key = String(sc.key ?? 'F').trim().replace('\u266f', '#').replace('\u266d', 'b'), scale = sc.scale;
    const m = /^([A-Ga-g])([#b]?)\s*(m|min|minor|maj|major)?$/i.exec(key);
    if (!m) throw new Error(`trailerkit: unknown score key "${sc.key}" (use C, C#, Db ... B)`);
    key = m[1].toUpperCase() + m[2];
    if (m[3] && scale == null) scale = /^(m|min|minor)$/i.test(m[3]) && m[3] !== 'M' ? 'minor' : 'major';
    if (scale != null && scale !== 'major' && scale !== 'minor') throw new Error(`trailerkit: score scale must be "major" or "minor" (got "${scale}")`);
    if (sc.drop != null && !(+sc.drop >= 0)) throw new Error(`trailerkit: score drop must be a time in seconds (got ${sc.drop})`);
    const out = { ...sc, bpm, key }; if (scale != null) out.scale = scale; if (sc.drop != null) out.drop = +sc.drop;
    return out;
  }
  const KEYS = { C: 0, 'C#': 1, Db: 1, D: 2, 'D#': 3, Eb: 3, E: 4, F: 5, 'F#': 6, Gb: 6, G: 7, 'G#': 8, Ab: 8, A: 9, 'A#': 10, Bb: 10, B: 11 };
  // voicings relative to the tonic: r = chord root, iv = voicing, b = bass note
  const CHORDS = {
    I: { r: 0, iv: [0, 4, 7, 11, 14], b: -12 }, iii: { r: 4, iv: [0, 3, 7, 10, 15], b: -8 },
    vi: { r: -3, iv: [0, 3, 7, 10, 14], b: -15 }, ii: { r: 2, iv: [0, 3, 7, 10, 14], b: -10 }, IV: { r: -7, iv: [0, 7, 11, 16, 19], b: -19 }, V: { r: -5, iv: [0, 7, 12, 16, 19], b: -17 },
  };
  // the same functions in a minor key: I -> i, ii and IV -> iv, iii -> III, V -> VII, vi -> VI (so
  // I-vi-IV-V plays i-VI-iv-VII); bass and voicings stay in the natural minor scale
  const MINOR = {
    I: { r: 0, iv: [0, 3, 7, 10, 14], b: -12 }, iii: { r: 3, iv: [0, 4, 7, 11, 14], b: -9 },
    vi: { r: -4, iv: [0, 4, 7, 11, 14], b: -16 }, ii: { r: -7, iv: [0, 3, 7, 10, 14], b: -19 }, IV: { r: -7, iv: [0, 7, 10, 15, 19], b: -19 }, V: { r: -2, iv: [0, 7, 12, 16, 19], b: -14 },
  };
  /**
   * Score moods: tense (dark, two slow chords), lift (I-iii-vi-IV with plucks, kick and hats),
   * build (filtered arpeggio and an accelerating snare roll into a riser), drive (four-on-the-floor,
   * bassline, arpeggio and a pumping pad; a crash when it follows a build), air (soft pads and sparse
   * bell notes, no drums), resolve (bright tonic), none.
   */
  const MOODS = ['tense', 'lift', 'build', 'drive', 'air', 'resolve', 'none'];
  /**
   * Score genres, the band that plays the moods: pop (pad, plucks, four-on-the-floor; the original
   * sound), cinematic (felt piano, string swells, sub drone, low hits), lofi (swung boom-bap, Rhodes
   * ninths with tape wobble, vinyl crackle), trap (half-time snare, gliding 808s, hi-hat rolls, glassy
   * lead), garage (2-step shuffle, organ stabs, hopping sub, chopped vocals). Each style picks one.
   */
  const GENRES = ['pop', 'cinematic', 'lofi', 'trap', 'garage'];

  async function renderAudio({ stem, DURATION, SFX, score, fx = 1 }) {
    const SR = 44100, ctx = new OfflineAudioContext(2, Math.ceil(SR * DURATION), SR), r = rng(42);
    const noise = ctx.createBuffer(1, SR * 2, SR); { const d = noise.getChannelData(0); for (let i = 0; i < d.length; i++) d[i] = r() * 2 - 1; }
    const comp = ctx.createDynamicsCompressor(); comp.threshold.value = -16; comp.ratio.value = 3; comp.connect(ctx.destination);
    const master = ctx.createGain(); master.gain.value = 1.6; master.connect(comp);
    master.gain.setValueAtTime(1.6, Math.max(0, DURATION - 1.4)); master.gain.linearRampToValueAtTime(0, DURATION);
    const ir = ctx.createBuffer(2, SR * 2.4, SR); for (let c = 0; c < 2; c++) { const d = ir.getChannelData(c); for (let i = 0; i < d.length; i++) d[i] = (r() * 2 - 1) * Math.pow(1 - i / d.length, 3); }
    // a drop cuts the score for half a beat before it: score buses and the reverb run through `gate`
    // (when there is no drop the graph is exactly as before)
    const DROP = stem !== 'sfx' && score && score.drop != null && score.drop > 0 && score.drop < DURATION ? score.drop : null;
    let gate = master, RUNUP = null;
    if (DROP != null) {
      // the run-up: for two bars before the drop the low end is cut (kicks and bass lose their weight),
      // the top closes in the genre's way and the level dips; then half a beat of silence, and on the
      // drop everything is back at full. Each genre sets how far its filters move.
      const g0 = Math.max(0, DROP - 30 / score.bpm), r0 = Math.max(0, DROP - 480 / score.bpm);
      const shape = { pop: [600, 9000, 0.4], cinematic: [320, 2600, 0.4], lofi: [380, 650, 0.3], trap: [520, 12000, 0.4], garage: [560, 3200, 0.32] }[score.genre || 'pop'] || [500, 8000, 0.4];
      const r1 = Math.min(g0, r0 + 60 / score.bpm); // the run-up settles within a beat
      const hp = ctx.createBiquadFilter(), lp = ctx.createBiquadFilter(); hp.type = 'highpass'; lp.type = 'lowpass'; hp.Q.value = 0.9; lp.Q.value = 1.6;
      gate = ctx.createGain(); gate.connect(hp); hp.connect(lp); lp.connect(master);
      hp.frequency.setValueAtTime(10, 0); hp.frequency.setValueAtTime(10, r0); hp.frequency.exponentialRampToValueAtTime(shape[0] * 0.45, r1); hp.frequency.exponentialRampToValueAtTime(shape[0], g0); hp.frequency.setValueAtTime(10, DROP);
      lp.frequency.setValueAtTime(20000, 0); lp.frequency.setValueAtTime(20000, r0); lp.frequency.exponentialRampToValueAtTime(shape[1] * 1.6, r1); lp.frequency.exponentialRampToValueAtTime(shape[1], g0); lp.frequency.setValueAtTime(20000, DROP);
      gate.gain.setValueAtTime(1, 0); gate.gain.setValueAtTime(1, r0); gate.gain.linearRampToValueAtTime(shape[2], r1); gate.gain.linearRampToValueAtTime(shape[2] * 1.25, Math.max(r1, g0 - 0.012)); gate.gain.linearRampToValueAtTime(0, g0);
      gate.gain.setValueAtTime(0, DROP - 0.003); gate.gain.linearRampToValueAtTime(1, DROP);
      RUNUP = [r0, g0];
    }
    const verb = ctx.createConvolver(); verb.buffer = ir; const vg = ctx.createGain(); vg.gain.value = 0.32; verb.connect(vg); vg.connect(gate);
    const bus = (g, wet, dest = gate) => { const n = ctx.createGain(); n.gain.value = g; n.connect(dest); if (wet) { const w = ctx.createGain(); w.gain.value = wet; n.connect(w); w.connect(verb); } return n; };
    const musicBus = bus(1, 0.6), beatBus = bus(1, 0), fxBus = bus(fx, 0.25, master);
    const env = (g, t, a, hold, rel, peak) => { g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(peak, t + a); g.gain.setValueAtTime(peak, t + a + hold); g.gain.exponentialRampToValueAtTime(0.0001, t + a + hold + rel); };
    const noiseSrc = (t, dur) => { const s = ctx.createBufferSource(); s.buffer = noise; s.loop = true; s.start(t, r() * 1.5); s.stop(t + dur + 0.05); return s; };
    const N = (m) => 440 * Math.pow(2, (m - 69) / 12);

    if (stem !== 'sfx' && score) {
      let off = KEYS[score.key] ?? 5; if (off > 6) off -= 12; const tonic = 48 + off;
      const TABLE = score.scale === 'minor' ? MINOR : CHORDS;
      const chord = (name) => { const c = TABLE[name]; return { notes: c.iv.map((i) => tonic + c.r + i), bass: tonic + c.b }; };
      const B = 60 / score.bpm;
      function pad(t, dur, name, cut, g, bassG = 0.11) {
        const c = chord(name);
        for (const m of c.notes) for (const det of [-6, 6]) {
          const o = ctx.createOscillator(); o.type = 'sawtooth'; o.frequency.value = N(m); o.detune.value = det;
          const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.value = cut; f.Q.value = 0.3; const gg = ctx.createGain(); env(gg, t, 1.2, Math.max(0.1, dur - 1.2), 1.8, g);
          o.connect(f); f.connect(gg); gg.connect(musicBus); o.start(t); o.stop(t + dur + 2);
        }
        const b = ctx.createOscillator(); b.type = 'sine'; b.frequency.value = N(c.bass); const bg = ctx.createGain(); env(bg, t, 0.4, Math.max(0.1, dur - 0.6), 1.2, bassG); b.connect(bg); bg.connect(musicBus); b.start(t); b.stop(t + dur + 1.4);
      }
      function pluck(t, m, g) {
        const o = ctx.createOscillator(); o.type = 'triangle'; o.frequency.value = N(m); const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.value = 2600;
        const gg = ctx.createGain(); gg.gain.setValueAtTime(0, t); gg.gain.linearRampToValueAtTime(g, t + 0.006); gg.gain.exponentialRampToValueAtTime(0.0001, t + 0.55);
        o.connect(f); f.connect(gg); gg.connect(musicBus); o.start(t); o.stop(t + 0.6);
      }
      function kick(t, g = 0.32) {
        const o = ctx.createOscillator(); o.frequency.setValueAtTime(110, t); o.frequency.exponentialRampToValueAtTime(42, t + 0.18);
        const gg = ctx.createGain(); gg.gain.setValueAtTime(g, t); gg.gain.exponentialRampToValueAtTime(0.0001, t + 0.32); o.connect(gg); gg.connect(beatBus); o.start(t); o.stop(t + 0.35);
      }
      function hat(t, g = 0.035) {
        const s = noiseSrc(t, 0.06), f = ctx.createBiquadFilter(); f.type = 'highpass'; f.frequency.value = 7500; const gg = ctx.createGain();
        gg.gain.setValueAtTime(g, t); gg.gain.exponentialRampToValueAtTime(0.0001, t + 0.05); s.connect(f); f.connect(gg); gg.connect(beatBus);
      }
      function riser(t0, t1, peak = 0.09) {
        const s = noiseSrc(t0, t1 - t0), f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.Q.value = 1.2; f.frequency.setValueAtTime(400, t0); f.frequency.exponentialRampToValueAtTime(5000, t1);
        const g = ctx.createGain(); g.gain.setValueAtTime(0, t0); g.gain.linearRampToValueAtTime(peak, t1 - 0.05); g.gain.linearRampToValueAtTime(0, t1 + 0.15); s.connect(f); f.connect(g); g.connect(musicBus);
      }
      // ---- energetic parts (build, drive)
      function pumpBus(t0, t1) { // level ducks on every beat, like a sidechained pad
        const g = ctx.createGain(); g.connect(musicBus); g.gain.setValueAtTime(1, 0);
        for (let t = t0; t < t1; t += B) { g.gain.setValueAtTime(0.25, t); g.gain.linearRampToValueAtTime(1, t + B * 0.55); }
        return g;
      }
      function padTo(dest, t, dur, name, cut, g, a = 0.05) {
        for (const m of chord(name).notes) for (const det of [-7, 7]) {
          const o = ctx.createOscillator(); o.type = 'sawtooth'; o.frequency.value = N(m); o.detune.value = det;
          const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.value = cut; f.Q.value = 0.4; const gg = ctx.createGain(); env(gg, t, a, Math.max(0.05, dur - a), 0.4, g);
          o.connect(f); f.connect(gg); gg.connect(dest); o.start(t); o.stop(t + dur + 0.5);
        }
      }
      function bassNote(dest, t, m, len, g) {
        const o = ctx.createOscillator(); o.type = 'sawtooth'; o.frequency.value = N(m); const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.value = 420; f.Q.value = 4;
        const gg = ctx.createGain(); gg.gain.setValueAtTime(0, t); gg.gain.linearRampToValueAtTime(g, t + 0.008); gg.gain.exponentialRampToValueAtTime(0.0001, t + len);
        o.connect(f); f.connect(gg); gg.connect(dest); o.start(t); o.stop(t + len + 0.05);
      }
      function arpNote(dest, t, m, g, cut = 2400) {
        const o = ctx.createOscillator(); o.type = 'square'; o.frequency.value = N(m); const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.value = cut;
        const gg = ctx.createGain(); gg.gain.setValueAtTime(0, t); gg.gain.linearRampToValueAtTime(g, t + 0.004); gg.gain.exponentialRampToValueAtTime(0.0001, t + 0.13);
        o.connect(f); f.connect(gg); gg.connect(dest); o.start(t); o.stop(t + 0.16);
      }
      function clap(t, g = 0.12) {
        for (const dt of [0, 0.011, 0.023]) { const s = noiseSrc(t + dt, 0.15), f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.frequency.value = 1300; f.Q.value = 1.4;
          const gg = ctx.createGain(); gg.gain.setValueAtTime(g, t + dt); gg.gain.exponentialRampToValueAtTime(0.0001, t + dt + 0.13); s.connect(f); f.connect(gg); gg.connect(beatBus); }
      }
      function snare(t, g) {
        const s = noiseSrc(t, 0.1), f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.frequency.value = 1900; f.Q.value = 0.9;
        const gg = ctx.createGain(); gg.gain.setValueAtTime(g, t); gg.gain.exponentialRampToValueAtTime(0.0001, t + 0.09); s.connect(f); f.connect(gg); gg.connect(beatBus);
      }
      function bell(t, m, g) {
        for (const [mul, gg0, d] of [[1, 1, 2.8], [2, 0.25, 1.2], [3.01, 0.08, 0.6]]) {
          const o = ctx.createOscillator(); o.type = 'sine'; o.frequency.value = N(m) * mul; const gg = ctx.createGain();
          gg.gain.setValueAtTime(0, t); gg.gain.linearRampToValueAtTime(g * gg0, t + 0.01); gg.gain.exponentialRampToValueAtTime(0.0001, t + d);
          o.connect(gg); gg.connect(musicBus); o.start(t); o.stop(t + d + 0.05);
        }
      }
      function crash(t, g = 0.08) {
        const s = noiseSrc(t, 1.9), f = ctx.createBiquadFilter(); f.type = 'highpass'; f.frequency.value = 4500;
        const gg = ctx.createGain(); gg.gain.setValueAtTime(g, t); gg.gain.exponentialRampToValueAtTime(0.0001, t + 1.9); s.connect(f); f.connect(gg); gg.connect(musicBus);
      }

      // ---- genres: each style plays its own band. 'pop' is the original sound (pad, plucks, kick)
      // and is rendered by the mood code further down; the others are built here from their own
      // instruments. Every genre plays every mood.
      const genre = score.genre || 'pop';
      if (!GENRES.includes(genre)) throw new Error(`trailerkit: unknown score genre "${genre}" (use ${GENRES.join(', ')})`);
      const GEN = genre === 'pop' ? null : (() => {
        const sat = ctx.createWaveShaper(); { const n = 1024, c = new Float32Array(n); for (let i = 0; i < n; i++) { const x = (i / (n - 1)) * 2 - 1; c[i] = Math.tanh(x * 2.4) / Math.tanh(2.4); } sat.curve = c; }
        const satOut = ctx.createGain(); satOut.gain.value = 0.85; sat.connect(satOut); satOut.connect(beatBus);
        const keys = bus(0.9, 0.9), strBus = bus(1, 0.7), lead = bus(1, 0.5), orgBus = bus(1, 0.3), voxBus = bus(1, 0.45);
        // lofi keys: tremolo, a slow tape wobble on the pitch, and a dull top
        const epOut = bus(1, 0.35), epLp = ctx.createBiquadFilter(); epLp.type = 'lowpass'; epLp.frequency.value = 2600; epLp.connect(epOut);
        const epBus = ctx.createGain(); epBus.gain.value = 0.78; epBus.connect(epLp);
        const lfo = (rate, depth, param) => { const o = ctx.createOscillator(); o.frequency.value = rate; const g = ctx.createGain(); g.gain.value = depth; o.connect(g); g.connect(param); o.start(0); o.stop(DURATION + 1); return g; };
        let wow = null;
        if (genre === 'lofi') { lfo(4.2, 0.22, epBus.gain); wow = lfo(0.55, 9, ctx.createGain().gain); }

        // ---- instruments
        function piano(dest, t, m, g, len = 3) { // felt piano: a few decaying partials, the fundamental doubled and detuned
          for (const [mul, gg, d] of [[1, 1, 1], [2, 0.36, 0.55], [3, 0.14, 0.35], [4.02, 0.06, 0.22]]) for (const det of mul === 1 ? [-3, 3] : [0]) {
            const o = ctx.createOscillator(); o.frequency.value = N(m) * mul; o.detune.value = det; const a = ctx.createGain();
            a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g * gg * (mul === 1 ? 0.6 : 1), t + 0.004); a.gain.exponentialRampToValueAtTime(0.0001, t + len * d);
            o.connect(a); a.connect(dest); o.start(t); o.stop(t + len * d + 0.05);
          }
        }
        function strings(dest, t, dur, notes, g, att = 2, cut = 1500) {
          for (const m of notes) for (const det of [-10, 0, 10]) {
            const o = ctx.createOscillator(); o.type = 'sawtooth'; o.frequency.value = N(m); o.detune.value = det + (r() * 4 - 2);
            const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.setValueAtTime(cut * 0.5, t); f.frequency.linearRampToValueAtTime(cut, t + att);
            const a = ctx.createGain(); a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g, t + att); a.gain.setValueAtTime(g, t + Math.max(att, dur - 0.2)); a.gain.linearRampToValueAtTime(0, t + Math.max(att, dur - 0.2) + 1.6);
            o.connect(f); f.connect(a); a.connect(dest); o.start(t); o.stop(t + Math.max(att, dur) + 1.8);
          }
        }
        function ep(t, m, len, g) { // electric piano: FM tine with a bright attack that mellows
          const c = ctx.createOscillator(), mo = ctx.createOscillator(), mg = ctx.createGain(), a = ctx.createGain();
          c.frequency.value = N(m); mo.frequency.value = N(m); if (wow) wow.connect(c.detune);
          mg.gain.setValueAtTime(N(m) * 1.4, t); mg.gain.exponentialRampToValueAtTime(N(m) * 0.12, t + 0.45); mo.connect(mg); mg.connect(c.frequency);
          a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g, t + 0.006); a.gain.exponentialRampToValueAtTime(g * 0.35, t + 0.4); a.gain.exponentialRampToValueAtTime(0.0001, t + len + 0.35);
          c.connect(a); a.connect(epBus); c.start(t); mo.start(t); c.stop(t + len + 0.4); mo.stop(t + len + 0.4);
        }
        function organ(dest, t, notes, len, g) { // house organ stab: stacked sine harmonics, fast decay
          for (const m of notes) for (const [mul, gg] of [[1, 1], [2, 0.55], [3, 0.35], [4, 0.18], [6, 0.1]]) {
            const o = ctx.createOscillator(); o.frequency.value = N(m) * mul; const a = ctx.createGain();
            a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g * gg, t + 0.004); a.gain.exponentialRampToValueAtTime(g * gg * 0.35, t + len * 0.5); a.gain.exponentialRampToValueAtTime(0.0001, t + len);
            o.connect(a); a.connect(dest); o.start(t); o.stop(t + len + 0.02);
          }
        }
        const VOWELS = { oh: [450, 800], ah: [750, 1150], ee: [300, 2250] };
        function vox(t, m, len, g, v = 'oh') { // a chopped vocal: a buzz through two formant filters
          const o = ctx.createOscillator(); o.type = 'sawtooth'; o.frequency.value = N(m); const a = ctx.createGain();
          a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g, t + 0.012); a.gain.setValueAtTime(g, t + len * 0.6); a.gain.exponentialRampToValueAtTime(0.0001, t + len); o.connect(a);
          VOWELS[v].forEach((fq, i) => { const f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.frequency.value = fq; f.Q.value = 7; const fg = ctx.createGain(); fg.gain.value = i ? 0.6 : 1; a.connect(f); f.connect(fg); fg.connect(voxBus); });
          o.start(t); o.stop(t + len + 0.02);
        }
        function glass(t, m, g, d = 0.8) { // dark glassy bell lead (FM)
          const c = ctx.createOscillator(), mo = ctx.createOscillator(), mg = ctx.createGain(), a = ctx.createGain();
          c.frequency.value = N(m); mo.frequency.value = N(m) * 3.5; mg.gain.setValueAtTime(N(m) * 2, t); mg.gain.exponentialRampToValueAtTime(1, t + d); mo.connect(mg); mg.connect(c.frequency);
          a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g, t + 0.003); a.gain.exponentialRampToValueAtTime(0.0001, t + d);
          c.connect(a); a.connect(lead); c.start(t); mo.start(t); c.stop(t + d + 0.02); mo.stop(t + d + 0.02);
        }
        function sub(t, dur, m, g, dest = musicBus) {
          const o = ctx.createOscillator(); o.frequency.value = N(m); const a = ctx.createGain(); env(a, t, 0.3, Math.max(0.1, dur - 0.5), 1, g); o.connect(a); a.connect(dest); o.start(t); o.stop(t + dur + 1.2);
        }
        function bass(t, m, len, g, type = 'triangle', cut = 500, dest = musicBus) {
          const o = ctx.createOscillator(); o.type = type; o.frequency.value = N(m); const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.value = cut; const a = ctx.createGain();
          a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g, t + 0.015); a.gain.exponentialRampToValueAtTime(g * 0.5, t + len * 0.6); a.gain.exponentialRampToValueAtTime(0.0001, t + len);
          o.connect(f); f.connect(a); a.connect(dest); o.start(t); o.stop(t + len + 0.02);
        }
        function n808(t, m, len, g, glideTo) { // an 808: a pitch-punched sine, saturated, with an optional glide
          const o = ctx.createOscillator(); o.frequency.setValueAtTime(N(m) * 2.2, t); o.frequency.exponentialRampToValueAtTime(N(m), t + 0.035);
          if (glideTo != null) { o.frequency.setValueAtTime(N(m), t + len * 0.4); o.frequency.exponentialRampToValueAtTime(N(glideTo), t + len * 0.6); }
          const a = ctx.createGain(); a.gain.setValueAtTime(0, t); a.gain.linearRampToValueAtTime(g, t + 0.004); a.gain.setValueAtTime(g, t + len * 0.55); a.gain.exponentialRampToValueAtTime(0.0001, t + len);
          o.connect(a); a.connect(sat); o.start(t); o.stop(t + len + 0.02);
        }
        function kik(t, g, f0 = 150, f1 = 46, d = 0.3, dest = beatBus) {
          const o = ctx.createOscillator(); o.frequency.setValueAtTime(f0, t); o.frequency.exponentialRampToValueAtTime(f1, t + 0.09);
          const a = ctx.createGain(); a.gain.setValueAtTime(g, t); a.gain.exponentialRampToValueAtTime(0.0001, t + d); o.connect(a); a.connect(dest); o.start(t); o.stop(t + d + 0.02);
        }
        function tick(t, g, fq = 3500, d = 0.012) { const s = noiseSrc(t, d + 0.01), f = ctx.createBiquadFilter(); f.type = 'highpass'; f.frequency.value = fq; const a = ctx.createGain(); a.gain.setValueAtTime(g, t); a.gain.exponentialRampToValueAtTime(0.0001, t + d); s.connect(f); f.connect(a); a.connect(beatBus); }
        function snr(t, g, { tone = 190, fq = 1800, d = 0.16, lp = 6000, body = 0.5 } = {}) {
          const s = noiseSrc(t, d + 0.02), f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.frequency.value = fq; f.Q.value = 0.7; const l = ctx.createBiquadFilter(); l.type = 'lowpass'; l.frequency.value = lp;
          const a = ctx.createGain(); a.gain.setValueAtTime(g, t); a.gain.exponentialRampToValueAtTime(0.0001, t + d); s.connect(f); f.connect(l); l.connect(a); a.connect(beatBus);
          const o = ctx.createOscillator(); o.type = 'triangle'; o.frequency.setValueAtTime(tone * 1.4, t); o.frequency.exponentialRampToValueAtTime(tone, t + 0.03);
          const b = ctx.createGain(); b.gain.setValueAtTime(g * body, t); b.gain.exponentialRampToValueAtTime(0.0001, t + 0.09); o.connect(b); b.connect(beatBus); o.start(t); o.stop(t + 0.1);
        }
        function hh(t, g, open = false, fq = 8000) { const d = open ? 0.26 : 0.045, s = noiseSrc(t, d + 0.02), f = ctx.createBiquadFilter(); f.type = 'highpass'; f.frequency.value = fq; const a = ctx.createGain(); a.gain.setValueAtTime(g, t); a.gain.exponentialRampToValueAtTime(0.0001, t + d); s.connect(f); f.connect(a); a.connect(beatBus); }
        function rim(t, g) { const o = ctx.createOscillator(); o.type = 'triangle'; o.frequency.value = 1650; const a = ctx.createGain(); a.gain.setValueAtTime(g, t); a.gain.exponentialRampToValueAtTime(0.0001, t + 0.035); o.connect(a); a.connect(beatBus); o.start(t); o.stop(t + 0.05); tick(t, g * 0.6, 2000, 0.02); }
        function boom(t, g) { // a low cinematic hit
          kik(t, g, 80, 36, 1.6, musicBus); const s = noiseSrc(t, 0.6), f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.value = 300;
          const a = ctx.createGain(); a.gain.setValueAtTime(g * 0.4, t); a.gain.exponentialRampToValueAtTime(0.0001, t + 0.6); s.connect(f); f.connect(a); a.connect(musicBus);
        }
        function crackle(t0, t1, g = 0.5) { // vinyl: a little hiss and sparse dust pops
          const n = Math.ceil((t1 - t0) * SR), b = ctx.createBuffer(1, n, SR), d = b.getChannelData(0);
          for (let i = 0; i < n; i++) d[i] = (r() * 2 - 1) * 0.01;
          for (let i = 0; i < n; i++) if (r() < 0.00022) { const amp = 0.25 + r() * 0.6; for (let k = 0; k < 40 && i + k < n; k++) d[i + k] += amp * (r() * 2 - 1) * Math.exp(-k / 5); }
          const s = ctx.createBufferSource(); s.buffer = b; const f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.frequency.value = 2500; f.Q.value = 0.5;
          const a = ctx.createGain(); a.gain.value = g; s.connect(f); f.connect(a); a.connect(musicBus); s.start(t0);
        }
        function roll(t0, t1, g0, g1, hit) { // eighths, then sixteenths, then thirty-seconds into t1
          for (let tt = t0; tt < t1 - 0.03;) { const left = t1 - tt, p = (tt - t0) / Math.max(0.01, t1 - t0); hit(tt, g0 + (g1 - g0) * p); tt += left > 4 * B ? B / 2 : left > B ? B / 4 : B / 8; }
        }
        if (genre === 'lofi') crackle(0, DURATION);
        const bar = 4 * B;

        // ---- the bands
        return {
          // the hit on a score drop, in each band's own sound (the crash is skipped when the band
          // already crashes into a drive after a build)
          impact(t, crashed) {
            const lo = chord('I').bass;
            if (genre === 'cinematic') { boom(t, 0.4); sub(t, 4 * B, lo, 0.1); if (!crashed) crash(t, 0.05); }
            else if (genre === 'lofi') { kik(t, 0.42, 100, 48, 0.4); snr(t, 0.2, { tone: 180, fq: 1500, d: 0.24, lp: 4200, body: 0.6 }); bass(t, lo, 2 * B, 0.2); }
            else if (genre === 'trap') { kik(t, 0.42, 165, 50, 0.3); n808(t, lo, 2 * B, 0.34); if (!crashed) crash(t, 0.07); }
            else { kik(t, 0.4, 140, 48, 0.3); clap(t, 0.12); sub(t, 2 * B, lo, 0.14); vox(t + 0.01, chord('I').notes[2] + 12, B * 0.9, 0.3, 'ah'); if (!crashed) crash(t, 0.06); }
          },
          // keynote: felt piano over string swells and a sub drone; no drums, low hits at most
          cinematic(mood, t0, t1, len, prev) {
            if (mood === 'resolve') {
              const c = chord('I'); c.notes.forEach((m, j) => piano(keys, t0 + 0.05 + j * 0.08, m, 0.05, 5));
              piano(keys, t0 + 0.05, c.bass + 12, 0.06, 6); piano(keys, t0 + 1.3, c.notes[0] + 24, 0.03, 4);
              strings(strBus, t0, Math.max(1, len - 1.5), c.notes.slice(0, 4), 0.006, 1.2, 1800); sub(t0, Math.max(1, len - 1), c.bass, 0.08);
              if (prev === 'drive' || prev === 'build') boom(t0, 0.3);
              return;
            }
            const span = 2 * bar, prog = mood === 'tense' ? ['vi', 'IV'] : ['I', 'vi', 'IV', 'V'], n = Math.ceil(len / span);
            for (let k = 0; t0 + k * span < t1 - 0.05; k++) {
              const name = prog[k % prog.length], t = t0 + k * span, c = chord(name), dur = Math.min(span, t1 - t);
              strings(strBus, t, dur, c.notes.slice(0, 4), mood === 'air' ? 0.0045 : 0.006, 2.5, mood === 'build' ? 900 + (2400 * (k + 1)) / n : 1500);
              sub(t, dur, c.bass, 0.07);
              const tones = [c.bass + 12, ...c.notes], pat = [0, 2, 4, 3, 5, 3, 2, 4], step = mood === 'drive' || mood === 'build' ? B / 2 : B;
              for (let q = 0; t + q * step < t + dur - 0.25; q++) {
                if (mood === 'air' && q % 2 && r() < 0.4) continue;
                piano(keys, t + q * step + (r() - 0.5) * 0.02, tones[pat[q % 8]] + (q >= 8 ? 12 : 0), (q % 4 ? 0.024 : 0.034) * (0.85 + r() * 0.3), 3.2);
              }
              if (mood === 'tense') continue;
              if (mood !== 'air') boom(t, 0.26);
              if (mood === 'drive') for (let q = 0; t + (q * B) / 2 < t + dur - 0.1; q++) bassNote(strBus, t + (q * B) / 2, c.bass + 12, B * 0.4, 0.09);
            }
            if (mood === 'build') riser(t0, t1, 0.05);
          },
          // pitch: lo-fi hip-hop. Swung boom-bap, Rhodes ninth chords with a tape wobble, vinyl crackle
          lofi(mood, t0, t1, len) {
            const sw = 0.26, prog = mood === 'tense' ? ['vi', 'ii'] : ['ii', 'V', 'I', 'vi'];
            if (mood === 'resolve') {
              const c = chord('I'); c.notes.forEach((m, j) => ep(t0 + 0.02 + j * 0.035, m, Math.max(1.5, len - 1.6), 0.042));
              ep(t0, c.bass + 12, Math.max(1.5, len - 1.6), 0.06); bass(t0, c.bass, Math.min(3, len), 0.16);
              return;
            }
            for (let k = 0; t0 + k * bar < t1 - 0.05; k++) {
              const t = t0 + k * bar, c = chord(prog[k % prog.length]), end = Math.min(t + bar, t1), at = (beat) => t + beat * B;
              const hit = (beat, l, g) => { if (at(beat) < end - 0.05) c.notes.slice(0, 4).forEach((m, j) => ep(at(beat) + j * 0.018, m, l * B, g)); };
              hit(0, 1.6, 0.036);
              if (mood === 'tense' || mood === 'air') continue;
              hit(2.5 + sw / 2, 1.2, 0.028);
              bass(t, c.bass, 1.4 * B, 0.17); if (at(2.5) < end - 0.05) bass(at(2.5 + sw / 2), c.bass + (k % 2 ? 7 : 0), 1.2 * B, 0.13);
              const drums = mood === 'build' ? t >= t1 - 2 * bar : k >= 1;
              if (!drums) continue;
              for (let q = 0; q < 8; q++) { const tt = t + (q * B) / 2 + (q % 2 ? (sw * B) / 2 : 0); if (tt >= end - 0.03) break; hh(tt, q % 2 ? 0.016 : 0.028, false, 6500); }
              for (const [beat, g] of [[0, 0.36], [1.5 + sw / 2, 0.2], [2.5 + sw / 2, 0.28]]) if (at(beat) < end - 0.05) kik(at(beat), g, 100, 48, 0.3);
              for (const beat of [1, 3]) if (at(beat) < end - 0.05) snr(at(beat), 0.17, { tone: 180, fq: 1500, d: 0.2, lp: 4200, body: 0.6 });
              if (mood === 'drive') for (let q = 0; q < 16; q++) { const tt = t + (q * B) / 4; if (tt < end - 0.03) hh(tt, 0.008, false, 9000); }
            }
          },
          // hype: trap. Half-time snare, kicks doubled by gliding 808s, hi-hat rolls, a dark glassy lead
          trap(mood, t0, t1, len, prev) {
            const prog = ['vi', 'IV', 'I', 'V'];
            if (prev === 'build' && mood === 'drive') crash(t0, 0.07);
            if (mood === 'resolve') {
              const c = chord('vi'); if (prev === 'drive') kik(t0, 0.38, 160, 48, 0.3);
              n808(t0, c.bass, Math.min(3.5, len), 0.3); glass(t0 + 0.05, c.notes[0] + 12, 0.05, 2.4);
              padTo(musicBus, t0, Math.max(1, len - 1.5), 'vi', 800, 0.009, 0.3);
              return;
            }
            if (mood === 'build') {
              padTo(musicBus, t0, len, 'vi', 650, 0.008, Math.min(1, len / 3));
              const end = t1 - B / 2; // a half-beat of silence before the drop
              for (let tt = t0; tt < end - 0.02;) { const p = (tt - t0) / len; hh(tt, 0.014 + 0.02 * p); tt += p < 0.5 ? B / 2 : p < 0.8 ? B / 4 : B / 8; }
              roll(Math.max(t0, end - 4 * B), end, 0.04, 0.16, (tt, g) => snr(tt, g, { tone: 210, fq: 2300, d: 0.1, lp: 9000, body: 0.3 }));
              n808(t0, chord('vi').bass, 2 * B, 0.24); riser(t0, end, 0.06);
              return;
            }
            for (let k = 0; t0 + k * bar < t1 - 0.05; k++) {
              const t = t0 + k * bar, c = chord(prog[k % prog.length]), end = Math.min(t + bar, t1), at = (beat) => t + beat * B;
              padTo(musicBus, t, Math.min(bar, end - t) + 0.05, prog[k % prog.length], 900, 0.007, 0.2);
              if (mood === 'tense' || mood === 'air') { n808(t, c.bass, 2 * B, 0.22); continue; }
              const kicks = k % 2 ? [0, 0.75, 2.5] : [0, 1.5, 2.75];
              kicks.forEach((b, j) => {
                if (at(b) >= end - 0.05) return; const next = j + 1 < kicks.length ? kicks[j + 1] : 4;
                kik(at(b), 0.36, 165, 50, 0.2); tick(at(b), 0.05);
                n808(at(b), c.bass, (next - b) * B, 0.3, mood === 'drive' && k % 4 === 3 && j === kicks.length - 1 ? c.bass + 12 : null);
              });
              if (at(2) < end - 0.05) { snr(at(2), 0.2, { tone: 200, fq: 2200, d: 0.18, lp: 9000, body: 0.4 }); clap(at(2), 0.12); }
              for (let q = 0; q < 8; q++) {
                const tt = t + (q * B) / 2; if (tt >= end - 0.03) break;
                if (q >= 6 && k % 2) { const div = k % 4 === 3 ? 8 : 6; for (let z = 0; z < div / 2; z++) hh(tt + (z * B) / div, 0.02 + z * 0.003); }
                else hh(tt, q % 2 ? 0.018 : 0.03);
              }
              if (!(k % 2) && at(3.5) < end - 0.05) hh(at(3.5), 0.022, true);
              if (mood === 'drive') { const tones = c.notes.map((m) => m + 12); [0, null, 2, null, 1, 3, null, 2].forEach((p, q) => { if (p !== null && t + (q * B) / 2 < end - 0.05) glass(t + (q * B) / 2, tones[p], 0.032, 0.7); }); }
            }
          },
          // studio: UK garage. A shuffled 2-step beat, organ stabs, a hopping sub bass and chopped vocals
          garage(mood, t0, t1, len, prev) {
            const prog = ['vi', 'IV', 'I', 'iii'], sw = 0.3;
            if (prev === 'build' && mood === 'drive') crash(t0, 0.07);
            if (mood === 'resolve') {
              const c = chord('I'); if (prev === 'drive') kik(t0, 0.36, 140, 48, 0.3);
              organ(orgBus, t0, c.notes.slice(0, 4), 2.6, 0.02); vox(t0 + 0.02, c.notes[2] + 12, 1.6, 0.3, 'oh'); sub(t0, Math.min(3, len), c.bass, 0.12);
              return;
            }
            if (mood === 'build') { // organ eighths through an opening filter, a snare roll and a riser
              const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.Q.value = 3; f.frequency.setValueAtTime(400, t0); f.frequency.exponentialRampToValueAtTime(5000, t1); f.connect(orgBus);
              for (let q = 0; t0 + (q * B) / 2 < t1 - B / 2; q++) organ(f, t0 + (q * B) / 2, chord(prog[Math.floor(q / 8) % 4]).notes.slice(1, 4), B * 0.3, 0.02);
              roll(Math.max(t0, t1 - 4 * B), t1, 0.03, 0.12, (tt, g) => snr(tt, g, { tone: 220, fq: 2000, d: 0.09, lp: 8000, body: 0.3 }));
              riser(t0, t1, 0.05);
              return;
            }
            for (let k = 0; t0 + k * bar < t1 - 0.05; k++) {
              const t = t0 + k * bar, c = chord(prog[k % prog.length]), end = Math.min(t + bar, t1);
              const s16 = (q) => t + (q * B) / 4 + (q % 2 ? (sw * B) / 4 : 0), ok = (q) => s16(q) < end - 0.04;
              if (mood === 'tense' || mood === 'air') { const f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.frequency.value = 900; f.connect(orgBus); organ(f, t, c.notes.slice(1, 4), Math.min(bar, end - t), 0.02); sub(t, Math.min(bar, end - t), c.bass, 0.07); continue; }
              for (const q of [0, 10]) if (ok(q)) kik(s16(q), 0.38, 140, 48, 0.28);
              for (const q of [4, 12]) if (ok(q)) { snr(s16(q), 0.15, { tone: 230, fq: 2100, d: 0.13, lp: 9000, body: 0.35 }); clap(s16(q), 0.09); }
              for (const q of [7, 15]) if (ok(q)) rim(s16(q), 0.05);
              for (let q = 1; q < 16; q += 2) if (ok(q)) hh(s16(q), 0.022);
              for (const q of [2, 6, 10, 14]) if (ok(q)) hh(s16(q), 0.012, true);
              for (const [q, dm, l] of [[0, 0, 0.75], [3, 12, 0.5], [6, 0, 0.5], [10, 0, 0.75], [14, 7, 0.5]]) if (ok(q)) bass(s16(q), c.bass + dm, l * B, 0.26, 'sine', 900, sat);
              for (const q of [2, 7, 10, 13]) if (ok(q)) organ(orgBus, s16(q), c.notes.slice(1, 4), B * 0.35, 0.016);
              if (mood === 'drive') for (const [j, q] of [[0, 5], [1, 11]]) if (ok(q)) vox(s16(q), c.notes[(k + j) % 4] + 12, B * 0.45, 0.28, (k + j) % 2 ? 'ah' : 'oh');
            }
          },
        };
      })();

      let secs = [...score.sections].sort((a, b) => a.at - b.at).map((s) => ({ ...s }));
      // many short sections (a reference track's structure) change on bar lines, counted from the drop
      const snap = score.snap ?? (DROP != null || secs.length > 3 ? 'bar' : false);
      if (snap && snap !== 'bar' && snap !== 'beat') throw new Error(`trailerkit: score snap must be "bar", "beat" or false (got "${snap}")`);
      if (snap) {
        const g = (snap === 'beat' ? 60 : 240) / score.bpm, o = DROP ?? 0;
        for (const s of secs) s.at = s.at <= 0 ? 0 : Math.max(0, o + Math.round((s.at - o) / g) * g);
        secs = secs.filter((s, i) => i + 1 >= secs.length || secs[i + 1].at > s.at + 1e-6); // the later of two on one bar wins
      }
      if (DROP != null) { // the arrangement comes in at full on the drop
        const near = secs.find((s) => Math.abs(s.at - DROP) < 60 / score.bpm);
        if (near) near.at = DROP; else secs.push({ at: DROP, mood: 'drive' });
        secs.sort((a, b) => a.at - b.at);
        const di = secs.findIndex((s) => s.at === DROP), crashed = secs[di].mood === 'drive' && secs[di - 1]?.mood === 'build' && genre !== 'cinematic' && genre !== 'lofi';
        if (RUNUP && RUNUP[1] - RUNUP[0] > 0.3) { // the genre's own sweep into the gap
          if (genre === 'lofi') { const o = ctx.createOscillator(); o.type = 'triangle'; o.frequency.setValueAtTime(N(chord('I').bass + 24), RUNUP[0]); o.frequency.exponentialRampToValueAtTime(N(chord('I').bass), RUNUP[1]);
            const g = ctx.createGain(); g.gain.setValueAtTime(0, RUNUP[0]); g.gain.linearRampToValueAtTime(0.03, RUNUP[1] - 0.1); g.gain.linearRampToValueAtTime(0, RUNUP[1]); o.connect(g); g.connect(musicBus); o.start(RUNUP[0]); o.stop(RUNUP[1] + 0.05); }
          else riser(RUNUP[0], RUNUP[1], genre === 'cinematic' ? 0.05 : 0.08);
        }
        if (GEN) GEN.impact(DROP, crashed);
        else { kick(DROP, 0.46); if (!crashed) crash(DROP, 0.09); const o = ctx.createOscillator(); o.frequency.value = N(chord('I').bass); const g = ctx.createGain(); env(g, DROP, 0.005, 0.05, 1.2, 0.22); o.connect(g); g.connect(musicBus); o.start(DROP); o.stop(DROP + 1.4); }
      }
      secs.forEach((s, i) => {
        if (!MOODS.includes(s.mood)) throw new Error(`trailerkit: unknown score mood "${s.mood}" (use ${MOODS.join(', ')})`);
        const t0 = s.at, t1 = i + 1 < secs.length ? secs[i + 1].at : DURATION, len = t1 - t0;
        if (len <= 0) return;
        if (GEN) { if (s.mood !== 'none') GEN[genre](s.mood, t0, t1, len, secs[i - 1]?.mood); return; }
        if (s.mood === 'tense') { const h = len / 2; pad(t0, h, 'vi', 700, 0.018); pad(t0 + h, len - h, 'IV', 800, 0.018); }
        else if (s.mood === 'lift') {
          const prog = ['I', 'iii', 'vi', 'IV'], bar8 = 8 * B;
          for (let k = 0; t0 + k * bar8 < t1; k++) {
            const name = prog[k % 4], t = t0 + k * bar8, dur = Math.min(bar8, t1 - t) + 0.2;
            pad(t, dur, name, 1400 + k * 120, 0.016);
            const tones = chord(name).notes.map((m) => m + 12), pat = [0, 2, 4, 3, 1, 3, 2, 4];
            for (let q = 0; q < 16; q++) { const tt = t + (q * B) / 2; if (tt >= t1 - 0.1) break; pluck(tt, tones[pat[q % 8]], 0.045 * (q % 2 ? 0.7 : 1)); }
            for (let q = 0; q < 8; q++) { const tt = t + q * B; if (tt >= t1 - 0.2 || tt < t0 + 2.8) continue; if (q % 2 === 0) kick(tt, 0.22); if (tt > t0 + 5.3) hat(tt + B / 2); }
          }
        } else if (s.mood === 'build') {
          padTo(musicBus, t0, len, 'vi', 900, 0.008, Math.min(1, len / 3));
          const tones = chord('vi').notes.map((m) => m + 12), pat = [0, 1, 2, 3, 4, 3, 2, 1];
          for (let q = 0; t0 + (q * B) / 4 < t1 - 0.05; q++) { const tt = t0 + (q * B) / 4, p = (tt - t0) / len; arpNote(musicBus, tt, tones[pat[q % 8]], 0.015 + 0.017 * p, 500 + 3500 * p * p); }
          // snare roll: eighths, then sixteenths, then thirty-seconds in the last beat
          for (let tt = Math.max(t0, t1 - 8 * B); tt < t1 - 0.03;) { const left = t1 - tt, p = 1 - left / Math.min(len, 8 * B);
            snare(tt, 0.02 + 0.05 * p); tt += left > 4 * B ? B / 2 : left > B ? B / 4 : B / 8; }
          riser(t0, t1, 0.05);
        } else if (s.mood === 'drive') {
          if (secs[i - 1]?.mood === 'build') crash(t0);
          const pump = pumpBus(t0, t1), bar = 4 * B, prog = ['vi', 'IV', 'I', 'V'];
          for (let k = 0; t0 + k * bar < t1 - 0.05; k++) {
            const t = t0 + k * bar, name = prog[k % 4], c = chord(name), dur = Math.min(bar, t1 - t);
            padTo(pump, t, dur + 0.05, name, 2600, 0.014);
            for (let q = 0; q < 8; q++) { const tt = t + (q * B) / 2; if (tt >= t1 - 0.05) break; bassNote(pump, tt, c.bass + 12, B * 0.45, q % 2 ? 0.2 : 0.15); }
            const tones = c.notes.map((m) => m + 12), pat = [0, 1, 2, 3, 4, 3, 2, 1];
            for (let q = 0; q < 16; q++) { const tt = t + (q * B) / 4; if (tt >= t1 - 0.05) break; arpNote(pump, tt, tones[pat[q % 8]], 0.03); }
            for (let q = 0; q < 4; q++) { const tt = t + q * B; if (tt >= t1 - 0.05) break; kick(tt, 0.42); if (q % 2) clap(tt, 0.15); hat(tt + B / 2, 0.06); }
          }
        } else if (s.mood === 'air') {
          const prog = ['I', 'vi', 'IV', 'V'], span = 8 * B, pat = [4, 2, 3, 1];
          for (let k = 0; t0 + k * span < t1 - 0.05; k++) {
            const name = prog[k % 4], t = t0 + k * span, dur = Math.min(span, t1 - t) + 0.3;
            pad(t, dur, name, 900, 0.011, 0.07);
            const tones = chord(name).notes.map((m) => m + 12);
            for (let q = 0; q < 4; q++) { const tt = t + q * 2 * B + (q ? 0 : 0.05); if (tt >= t1 - 0.3) break; bell(tt, tones[pat[q]], 0.04 - q * 0.004); }
          }
        } else if (s.mood === 'resolve') {
          const afterDrive = secs[i - 1]?.mood === 'drive';
          if (afterDrive) { crash(t0, 0.045); kick(t0, 0.36); }
          pad(t0, Math.max(1, len - 1.5), 'I', 2200, afterDrive ? 0.009 : 0.022, afterDrive ? 0.045 : 0.11);
          if (t0 >= 2 && !['drive', 'air'].includes(secs[i - 1]?.mood)) riser(t0 - 2, t0);
          if (secs[i - 1]?.mood === 'air') bell(t0 + 0.1, chord('I').notes[0] + 24, 0.045);
        }
      });
    }

    if (stem !== 'music') for (const e of SFX) {
      const t = e.at; if (t < 0 || t >= DURATION) continue;
      if (e.type === 'click') { const o = ctx.createOscillator(); o.frequency.value = 2100; const g = ctx.createGain(); g.gain.setValueAtTime(0.12, t); g.gain.exponentialRampToValueAtTime(0.0001, t + 0.035); o.connect(g); g.connect(fxBus); o.start(t); o.stop(t + 0.05);
        const s = noiseSrc(t, 0.03), f = ctx.createBiquadFilter(); f.type = 'highpass'; f.frequency.value = 3000; const g2 = ctx.createGain(); g2.gain.setValueAtTime(0.12, t); g2.gain.exponentialRampToValueAtTime(0.0001, t + 0.025); s.connect(f); f.connect(g2); g2.connect(fxBus); }
      else if (e.type === 'key') { const s = noiseSrc(t, 0.04), f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.frequency.value = 1800 + (((e.k || 0) * 137) % 900); f.Q.value = 2;
        const g = ctx.createGain(); g.gain.setValueAtTime(0.16, t); g.gain.exponentialRampToValueAtTime(0.0001, t + 0.03); s.connect(f); f.connect(g); g.connect(fxBus); }
      else if (e.type === 'marker') { const d = e.dur || 0.45, s = noiseSrc(t, d + 0.1), f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.Q.value = e.big ? 1.5 : 3;
        f.frequency.setValueAtTime(e.big ? 500 : 1200, t); f.frequency.exponentialRampToValueAtTime(e.big ? 3200 : 4200, t + d);
        const g = ctx.createGain(); g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(e.big ? 0.16 : 0.11, t + 0.05); g.gain.linearRampToValueAtTime(0, t + d + 0.05); s.connect(f); f.connect(g); g.connect(fxBus); }
      else if (e.type === 'whoosh' || e.type === 'swell') { const d = e.dur || 1, s = noiseSrc(t, d), f = ctx.createBiquadFilter(); f.type = 'lowpass'; f.Q.value = 0.7;
        f.frequency.setValueAtTime(250, t); f.frequency.exponentialRampToValueAtTime(e.type === 'swell' ? 900 : 2200, t + d * 0.55); f.frequency.exponentialRampToValueAtTime(250, t + d);
        const g = ctx.createGain(), pk = e.type === 'swell' ? 0.05 : 0.07; g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(pk, t + d * 0.5); g.gain.linearRampToValueAtTime(0, t + d); s.connect(f); f.connect(g); g.connect(fxBus); }
      else if (e.type === 'pop') { const o = ctx.createOscillator(); o.type = 'sine'; o.frequency.setValueAtTime(e.soft ? 500 : 700, t); o.frequency.exponentialRampToValueAtTime(e.soft ? 300 : 1100, t + 0.08);
        const g = ctx.createGain(); g.gain.setValueAtTime(e.soft ? 0.05 : 0.08, t); g.gain.exponentialRampToValueAtTime(0.0001, t + 0.14); o.connect(g); g.connect(fxBus); o.start(t); o.stop(t + 0.16); }
      else if (e.type === 'fly' || e.type === 'fold') { const s = noiseSrc(t, 0.4), f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.Q.value = 1; f.frequency.setValueAtTime(e.type === 'fold' ? 2500 : 900, t);
        f.frequency.exponentialRampToValueAtTime(e.type === 'fold' ? 600 : 2600, t + 0.35); const g = ctx.createGain(); g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(0.06, t + 0.12); g.gain.linearRampToValueAtTime(0, t + 0.4); s.connect(f); f.connect(g); g.connect(fxBus); }
      else if (e.type === 'shutter') { for (const dt of [0, 0.07]) { const s = noiseSrc(t + dt, 0.05), f = ctx.createBiquadFilter(); f.type = 'bandpass'; f.frequency.value = 2200; f.Q.value = 0.8;
        const g = ctx.createGain(); g.gain.setValueAtTime(0.2, t + dt); g.gain.exponentialRampToValueAtTime(0.0001, t + dt + 0.045); s.connect(f); f.connect(g); g.connect(fxBus); } }
      else if (e.type === 'fall') { const o = ctx.createOscillator(); o.type = 'sine'; o.frequency.setValueAtTime(N(69), t); o.frequency.exponentialRampToValueAtTime(N(45), t + 1.4);
        const g = ctx.createGain(); g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(0.05, t + 0.1); g.gain.exponentialRampToValueAtTime(0.0001, t + 1.5); o.connect(g); g.connect(fxBus); o.start(t); o.stop(t + 1.6); }
      else if (e.type === 'rise') { for (const [m, dt] of e.up ? [[76, 0], [81, 0.08]] : [[72, 0], [76, 0.08]]) { const o = ctx.createOscillator(); o.type = 'sine'; o.frequency.value = N(m);
        const g = ctx.createGain(); g.gain.setValueAtTime(0, t + dt); g.gain.linearRampToValueAtTime(0.07, t + dt + 0.01); g.gain.exponentialRampToValueAtTime(0.0001, t + dt + 0.9); o.connect(g); g.connect(fxBus); o.start(t + dt); o.stop(t + dt + 1); } }
      else if (e.type === 'chime') { for (const [m, dt, gn] of [[77, 0, 0.07], [84, 0.09, 0.05], [89, 0.18, 0.035]]) { const o = ctx.createOscillator(); o.type = 'sine'; o.frequency.value = N(m);
        const g = ctx.createGain(); g.gain.setValueAtTime(0, t + dt); g.gain.linearRampToValueAtTime(gn, t + dt + 0.01); g.gain.exponentialRampToValueAtTime(0.0001, t + dt + 2.6); o.connect(g); g.connect(fxBus); o.start(t + dt); o.stop(t + dt + 2.7); } }
      else console.warn('trailerkit: unknown sound effect', e.type);
    }
    return ctx.startRendering();
  }

  function wavBase64(buf) {
    if (!buf) return null;
    const ch = buf.numberOfChannels, len = buf.length, data = new DataView(new ArrayBuffer(44 + len * ch * 2));
    const ws = (o, s) => { for (let i = 0; i < s.length; i++) data.setUint8(o + i, s.charCodeAt(i)); };
    ws(0, 'RIFF'); data.setUint32(4, 36 + len * ch * 2, true); ws(8, 'WAVE'); ws(12, 'fmt '); data.setUint32(16, 16, true); data.setUint16(20, 1, true); data.setUint16(22, ch, true);
    data.setUint32(24, buf.sampleRate, true); data.setUint32(28, buf.sampleRate * ch * 2, true); data.setUint16(32, ch * 2, true); data.setUint16(34, 16, true); ws(36, 'data'); data.setUint32(40, len * ch * 2, true);
    const cs = [...Array(ch)].map((_, c) => buf.getChannelData(c)); let o = 44;
    for (let i = 0; i < len; i++) for (let c = 0; c < ch; c++) { const v = Math.max(-1, Math.min(1, cs[c][i])); data.setInt16(o, v < 0 ? v * 0x8000 : v * 0x7fff, true); o += 2; }
    const bytes = new Uint8Array(data.buffer); let s = '';
    for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    return btoa(s);
  }

  global.Trailerkit = { create, rng, MOODS, GENRES, STYLES: Object.keys(STYLES), version: '0.7.0' };
})(window);
