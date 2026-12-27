/*!
 * trailerkit fx: motion-design blocks for the studio style. Load after trailerkit.js and install
 * on a reel:
 *   <link rel="stylesheet" href="fx.css">
 *   <script src="fx.js"></script>
 *   const fx = TrailerkitFX.install(reel);
 * Every block schedules on reel.tl, so it scrubs and renders frame by frame like the core blocks.
 * API reference: docs/components.md ("Studio effects").
 */
(function (global) {
  'use strict';
  const NS = 'http://www.w3.org/2000/svg';
  const $ = (s, r = document) => (typeof s === 'string' ? r.querySelector(s) : s);
  const el = (tag, cls, parent) => { const e = document.createElement(tag); if (cls) e.className = cls; if (parent) parent.appendChild(e); return e; };
  const svg = (tag, attrs, parent) => { const e = document.createElementNS(NS, tag); for (const k in attrs) e.setAttribute(k, attrs[k]); if (parent) parent.appendChild(e); return e; };
  const css = (name, fallback) => (getComputedStyle(document.querySelector('.tk-stage')).getPropertyValue(name).trim() || fallback);
  let uid = 0;

  function install(reel) {
    const { tl, hud, world, stage, rect, sfx, onFrame, W, H, rng } = reel;

    /**
     * Staircase wipe: bands with stepped edges cross the screen, one colour after another, like
     * blocks of pixels. Swap the scene underneath at the returned `mid`, when the screen is covered.
     * dir 1 moves right to left, -1 left to right. colors default to accent, white, then the second
     * brand colour (--tk-second).
     */
    function stairs(at, { dur = 0.9, steps = 7, dir = 1, colors, sound = true } = {}) {
      colors ??= [css('--tk-accent', '#c6f36b'), '#ffffff', css('--tk-second', '#1d3fd6')];
      const sh = H / steps, sw = sh * 1.1, run = steps * sw, body = W + run + W * 0.6, span = body + run;
      const pts = [];
      for (let k = 0; k < steps; k++) pts.push([k * sw, k * sh], [k * sw, (k + 1) * sh]);
      const right = pts.map(([x, y]) => [x + body, y]).reverse();
      const poly = [...pts, ...right].map(([x, y]) => `${x.toFixed(1)}px ${y.toFixed(1)}px`).join(',');
      const lag = dur * 0.12;
      colors.forEach((c, i) => {
        const b = el('div', 'tkfx-stairs', hud);
        Object.assign(b.style, { width: span + 'px', background: c, clipPath: `polygon(${poly})`, zIndex: 52 + i });
        const x0 = dir > 0 ? W : -span, x1 = dir > 0 ? -span : W;
        gsap.set(b, { x: x0, scaleX: dir > 0 ? 1 : -1 });
        tl.fromTo(b, { x: x0 }, { x: x1, duration: dur, ease: 'power2.inOut', immediateRender: false }, at + i * lag);
      });
      if (sound) sfx('whoosh', at - 0.05, { dur: dur + 0.2 });
      // the last band covers the screen while its stepped left edge is past x = 0 and its right edge
      // past x = W; aim at the middle of that window (power2.inOut inverted)
      const xc = -run - (body - W - run) / 2, f = (W - xc) / (W + span);
      const p = f < 0.5 ? Math.sqrt(f / 2) : 1 - Math.sqrt((1 - f) / 2), last = at + (colors.length - 1) * lag;
      return { mid: last + p * dur, end: last + dur };
    }

    /**
     * Speedline burst: thin rays fly out from a point and fade, over a flash of colour. Use it to
     * open a scene or to land a word.
     */
    function burst(at, { x = W / 2, y = H / 2, rays = 56, color, bg, dur = 0.7, seed = 7, sound = true } = {}) {
      color ??= 'rgba(255,255,255,.9)';
      const box = el('div', 'tkfx-burst', hud);
      if (bg) box.style.background = bg;
      const s = svg('svg', { viewBox: `0 0 ${W} ${H}`, width: W, height: H }, box), r = rng(seed), R = Math.hypot(W, H);
      for (let i = 0; i < rays; i++) {
        const a = (i / rays) * Math.PI * 2 + r() * 0.08, w = 0.004 + r() * 0.012, r0 = R * (0.18 + r() * 0.2);
        const p = (ang, rad) => `${x + Math.cos(ang) * rad},${y + Math.sin(ang) * rad}`;
        svg('polygon', { points: `${p(a - w, R)} ${p(a + w, R)} ${p(a, r0)}`, fill: color }, s);
      }
      tl.set(box, { opacity: 0 }, 0);
      tl.fromTo(box, { opacity: 1 }, { opacity: 0, duration: dur * 0.6, ease: 'power2.in', immediateRender: false }, at + dur * 0.4);
      tl.fromTo(s, { scale: 0.7, transformOrigin: `${x}px ${y}px` }, { scale: 1.35, duration: dur, ease: 'expo.out', immediateRender: false }, at);
      if (sound) sfx('swell', at - 0.1, { dur: 0.5 });
      return box;
    }

    /**
     * Halftone transition: a grid of dots grows from a point until it covers the screen, then
     * shrinks away from the same point to reveal the next scene. Swap the scene at the returned
     * `mid`, when the screen is covered.
     */
    function dots(at, { x = W / 2, y = H / 2, size = 54, color, dur = 1.1, sound = true } = {}) {
      color ??= css('--tk-second', '#1d3fd6');
      const box = el('div', 'tkfx-dots', hud), s = svg('svg', { viewBox: `0 0 ${W} ${H}`, width: W, height: H }, box), cs = [];
      const far = Math.hypot(Math.max(x, W - x), Math.max(y, H - y)), full = size * 0.75;
      for (let gy = size / 2; gy < H + size; gy += size) for (let gx = size / 2; gx < W + size; gx += size)
        cs.push([svg('circle', { cx: gx, cy: gy, r: 0, fill: color }, s), Math.hypot(gx - x, gy - y) / far]);
      // p runs 0 -> 1 (cover) -> 0 (reveal); a dot is full once p * 1.6 - d * 0.6 reaches 1
      const o = { p: 0 }, half = dur / 2;
      const paint = () => { for (const [c, d] of cs) { const k = Math.max(0, Math.min(1, o.p * 1.6 - d * 0.6)); c.setAttribute('r', (k * full).toFixed(1)); } };
      gsap.set(box, { opacity: 0 });
      tl.set(box, { opacity: 1 }, at);
      tl.fromTo(o, { p: 0 }, { p: 1, duration: half, ease: 'power2.out', immediateRender: false, onUpdate: paint }, at);
      tl.fromTo(o, { p: 1 }, { p: 0, duration: half, ease: 'power2.in', immediateRender: false, onUpdate: paint }, at + half + 0.02);
      tl.set(box, { opacity: 0 }, at + dur + 0.03);
      if (sound) { sfx('fly', at); sfx('fold', at + half); }
      return { mid: at + half + 0.01, end: at + dur };
    }

    /**
     * Light ring: two glowing streaks orbit a window on a tilted ellipse, for `dur` seconds. By default
     * the ring passes behind the window, so it frames it and never crosses its text; behind: false
     * draws a flat ring in front instead (only over windows with nothing to read). The ring sits in
     * the window's parent, so the camera moves with it.
     */
    function orbit(target, at, dur, { color, turns = 1.2, tilt = -10, pad = 1.22, width = 7, behind = true, sound = true } = {}) {
      color ??= css('--tk-glow', '#8fe9ff');
      const t = $(target), host = t.parentNode, r = rect(t), h = host === world ? { x: 0, y: 0 } : rect(host), id = 'tkfxo' + uid++;
      const rx = (r.w / 2) * pad, ry = behind ? r.h * 0.66 : Math.max(70, r.h * 0.16);
      const box = el('div', 'tkfx-orbit');
      if (behind) host.insertBefore(box, t); else host.appendChild(box);
      Object.assign(box.style, { left: r.cx - h.x - rx - 40 + 'px', top: r.cy - h.y - ry - 40 + 'px', width: rx * 2 + 80 + 'px', height: ry * 2 + 80 + 'px', transform: `rotate(${tilt}deg)` });
      const s = svg('svg', { width: rx * 2 + 80, height: ry * 2 + 80 }, box), d = svg('defs', {}, s);
      const f = svg('filter', { id, x: '-20%', y: '-50%', width: '140%', height: '200%' }, d);
      svg('feGaussianBlur', { stdDeviation: width * 1.3, result: 'b' }, f);
      const m = svg('feMerge', {}, f); svg('feMergeNode', { in: 'b' }, m); svg('feMergeNode', { in: 'SourceGraphic' }, m);
      const L = Math.PI * (3 * (rx + ry) - Math.sqrt((3 * rx + ry) * (rx + 3 * ry)));
      const rings = [0, 0.5].map((off, i) => {
        const e = svg('ellipse', { cx: rx + 40, cy: ry + 40, rx, ry, fill: 'none', stroke: i ? '#fff' : color, 'stroke-width': i ? width * 0.45 : width,
          'stroke-linecap': 'round', 'stroke-dasharray': `${L * 0.28} ${L * 0.72}`, filter: `url(#${id})` }, s);
        return [e, off];
      });
      const o = { p: 0 };
      tl.set(box, { opacity: 0 }, 0);
      tl.fromTo(box, { opacity: 0 }, { opacity: 1, duration: 0.25, immediateRender: false }, at);
      tl.fromTo(o, { p: 0 }, { p: 1, duration: dur, ease: 'none', immediateRender: false,
        onUpdate() { for (const [e, off] of rings) e.setAttribute('stroke-dashoffset', (-(o.p * turns + off) * L).toFixed(1)); } }, at);
      tl.to(box, { opacity: 0, duration: 0.3 }, at + dur - 0.3);
      if (sound) sfx('swell', at, { dur: Math.min(1.2, dur) });
      return box;
    }

    /**
     * Perspective tilt: the element turns in 3D from one pose to another. A pose is
     * { rx, ry, rz, z, x, y, scale } in degrees and pixels. Hold a tilted pose by passing from = to.
     */
    function tilt(target, at, dur, from = {}, to = {}, { ease = 'expo.out', persp = 1800 } = {}) {
      const e = $(target), pose = (p) => ({ rotationX: p.rx ?? 0, rotationY: p.ry ?? 0, rotationZ: p.rz ?? 0, z: p.z ?? 0, x: p.x ?? 0, y: p.y ?? 0, scale: p.scale ?? 1, transformPerspective: persp });
      tl.fromTo(e, pose(from), { ...pose(to), duration: dur, ease, immediateRender: false }, at);
    }

    /**
     * Extruded title: stacks offset copies of the text behind it so it reads as a solid 3D block,
     * lit from the top. Call once per element; animate it with tilt() or swing().
     */
    function extrude(target, { depth = 16, dx = 0.9, dy = 1.4, side, edge, glow } = {}) {
      const e = $(target); side ??= css('--tk-second', '#1d3fd6'); edge ??= 'rgba(0,0,0,.35)';
      const sh = []; for (let i = 1; i <= depth; i++) sh.push(`${(i * dx).toFixed(1)}px ${(i * dy).toFixed(1)}px 0 ${side}`);
      sh.push(`${(depth * dx + 2).toFixed(1)}px ${(depth * dy + 3).toFixed(1)}px 0 ${edge}`);
      if (glow) sh.push(`0 0 60px ${glow}`);
      e.style.textShadow = sh.join(',');
      e.classList.add('tkfx-extrude');
      return e;
    }
    /** The title swings in from a 3D angle and settles, with a slow push after. */
    function swing(target, at, { dur = 1.1, ry = -55, rx = 18, z = -600, sound = true } = {}) {
      const e = $(target);
      tl.set(e, { visibility: 'visible' }, at);
      tl.fromTo(e, { rotationY: ry, rotationX: rx, z, opacity: 0, transformPerspective: 1400 },
        { rotationY: 0, rotationX: 0, z: 0, opacity: 1, duration: dur, ease: 'expo.out', immediateRender: false }, at);
      if (sound) sfx('whoosh', at - 0.2, { dur: 0.6 });
    }

    /**
     * Floating cubes: small 3D blocks in the brand colours drift and turn around a scene.
     * container: an element (positioned) to put them in. Returns the cubes' wrapper.
     */
    function cubes(container, { n = 9, seed = 3, colors, size = [50, 130], area } = {}) {
      colors ??= [css('--tk-accent', '#c6f36b'), css('--tk-second', '#1d3fd6'), '#ffffff'];
      const box = el('div', 'tkfx-cubes', $(container)), r = rng(seed), list = [];
      area ??= { x: 0, y: 0, w: W, h: H };
      for (let i = 0; i < n; i++) {
        const s = size[0] + r() * (size[1] - size[0]), c = el('div', 'tkfx-cube', box), col = colors[i % colors.length];
        c.style.width = c.style.height = s + 'px';
        // keep cubes near the edges so the middle stays clear for the title
        const side = i % 2 ? r() * 0.28 : 0.72 + r() * 0.28;
        const x = area.x + side * area.w, y = area.y + r() * area.h;
        for (const [k, tf] of [['f', `translateZ(${s / 2}px)`], ['b', `rotateY(180deg) translateZ(${s / 2}px)`], ['l', `rotateY(-90deg) translateZ(${s / 2}px)`],
          ['r', `rotateY(90deg) translateZ(${s / 2}px)`], ['t', `rotateX(90deg) translateZ(${s / 2}px)`], ['d', `rotateX(-90deg) translateZ(${s / 2}px)`]]) {
          const f = el('i', 'tkfx-face ' + k, c); f.style.transform = tf; f.style.background = col;
        }
        list.push({ c, x, y, s, a: r() * 360, b: r() * 360, sp: 8 + r() * 16, fl: 10 + r() * 22, ph: r() * 6 });
      }
      onFrame((t) => { for (const q of list) q.c.style.transform =
        `translate3d(${q.x - q.s / 2}px,${q.y - q.s / 2 + Math.sin(t * 0.8 + q.ph) * q.fl}px,0) rotateX(${q.a + t * q.sp}deg) rotateY(${q.b + t * q.sp * 0.7}deg)`; });
      return box;
    }

    /**
     * Character tiles: each character of the text sits in its own box and the boxes snap in one by
     * one, like a decoded string. The element's text is replaced by the tiles.
     */
    function tiles(target, at, { stagger = 0.06, sound = true } = {}) {
      const e = $(target), text = e.textContent; e.textContent = '';
      const ts = [...text].map((ch) => { const t = el('span', 'tkfx-tile', e); t.textContent = ch; return t; });
      tl.set(e, { visibility: 'visible' }, at);
      ts.forEach((t, i) => {
        tl.fromTo(t, { opacity: 0, scale: 0.4, y: 30 }, { opacity: 1, scale: 1, y: 0, duration: 0.28, ease: 'back.out(2.4)', immediateRender: false }, at + i * stagger);
        if (sound && i % 2 === 0) sfx('key', at + i * stagger, { k: i });
      });
      return at + ts.length * stagger;
    }

    /**
     * Typed headline: types the text with a thick bar cursor that blinks before and after. The
     * element should hold an empty .txt span; the cursor is added after it.
     */
    function typeline(target, text, at, out, { cps = 16, lead = 0.6, sound = true } = {}) {
      const e = $(target), txt = $('.txt', e) || e, bar = el('i', 'tkfx-bar', e);
      txt.textContent = '';
      tl.set(e, { visibility: 'visible' }, Math.max(0, at - lead));
      const blinkUntil = (a, b) => { for (let t = a; t < b - 0.05; t += 0.5) { tl.set(bar, { opacity: 0 }, t + 0.25); tl.set(bar, { opacity: 1 }, Math.min(b, t + 0.5)); } };
      tl.set(bar, { opacity: 1 }, Math.max(0, at - lead));
      blinkUntil(Math.max(0, at - lead), at);
      const done = reel.type(txt, text, at, { cps, sound });
      blinkUntil(done, out);
      tl.set(e, { visibility: 'hidden' }, out);
      return done;
    }

    /** A pill label: a rounded chip that grows out from its centre, for a URL or a tagline. */
    function pill(target, at, { dur = 0.45, sound = true } = {}) {
      const e = $(target);
      tl.fromTo(e, { visibility: 'visible', clipPath: 'inset(0% 50% 0% 50% round 999px)', opacity: 1 },
        { clipPath: 'inset(0% 0% 0% 0% round 999px)', duration: dur, ease: 'expo.out', immediateRender: false }, at);
      if (sound) sfx('pop', at, { soft: true });
    }

    /** Halftone backdrop: a dotted gradient field in the second brand colour behind everything. */
    function halftone({ fade = 'radial', opacity = 1 } = {}) {
      const bg = el('div', 'tkfx-halftone ' + fade);
      stage.prepend(bg); bg.style.opacity = opacity;
      onFrame((t) => { bg.style.backgroundPosition = `${(t * 6) % 22}px ${(t * 3) % 22}px, 0 0`; });
      return bg;
    }

    return { stairs, burst, dots, orbit, tilt, extrude, swing, cubes, tiles, typeline, pill, halftone };
  }

  global.TrailerkitFX = { install, version: '0.1.0' };
})(window);
