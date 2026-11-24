import * as THREE from 'three';
import { createView } from './view.js';
import { createInput } from './input.js';
import { connect } from './net.js';

const $ = (id) => document.getElementById(id);
const canvas = $('c');
const view = createView(canvas);
const input = createInput(canvas, { stick: $('stick'), knob: $('knob'), jump: $('jump'), kick: $('kick') });

const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

// Cached HUD nodes + last written values: idle frames must not touch the DOM,
// because every write costs a style recalc on the main thread.
const hud = {
  score: $('score'),
  roster: $('roster'),
  charge: $('charge'),
  fill: $('chargeFill'),
  toast: $('toast'),
  conn: $('conn'),
};
let hudChargeOn = null;
let hudChargeW = '';
let hudScore = '';
let hudRoster = '';

const S = {
  me: 0,
  ready: false,
  camPitch: 0.9,
  camDist: 20, // user preference; the flight camera pulls back on top of it
  follow: null,
  charge: 0,
  players: new Map(), // id -> { name, pos, tgt, yaw, st, air, score }
};

// shortcut: no client-side prediction, own player is server state smoothed.
// At LAN latency this is invisible; add prediction + reconciliation for WAN.
const net = connect({
  onStatus(text) {
    hud.conn.textContent = text === 'live' ? '' : text;
    hud.conn.classList.toggle('hide', text === 'live');
  },
  onWelcome(w) {
    const { you } = view.world(w);
    S.me = you;
    S.players.clear();
    S.ready = false;
  },
  onSnapshot(s) {
    S.ready = true;
    const seen = new Set();
    for (const p of s.p) {
      seen.add(p.i);
      let e = S.players.get(p.i);
      if (!e) {
        const v = new THREE.Vector3().fromArray(p.p);
        e = { name: p.n, pos: v.clone(), tgt: v, yaw: p.y, st: p.s, air: p.a, score: p.sc, tg: p.tg, tp: p.tp };
        S.players.set(p.i, e);
        view.addPlayer(p.i);
        // spawn straight onto the reported position so nobody flies in
        const pe = view.players.get(p.i);
        pe.pos.copy(v);
        pe.tgt.copy(v);
      }
      e.name = p.n;
      e.tgt.fromArray(p.p);
      e.yaw = p.y;
      e.st = p.s;
      e.air = p.a;
      e.score = p.sc;
      e.tg = p.tg;
      e.tp = p.tp;
      if (p.i !== S.me) view.setName(p.i, p.n);
      if (p.i === S.me) S.charge = p.c;
    }
    for (const id of [...S.players.keys()]) {
      if (!seen.has(id)) {
        S.players.delete(id);
        view.removePlayer(id);
      }
    }
    for (const o of s.o || []) {
      const e = view.props.get(o.i);
      if (!e) continue;
      e.tgt.fromArray(o.p);
      e.air = o.a;
      e.grounded = o.g;
    }
    for (const ev of s.e || []) handleEvent(ev);
    updateRoster();
  },
});

function handleEvent(ev) {
  const at = new THREE.Vector3().fromArray(ev.p);
  if (ev.k === 'perfect' || ev.k === 'kick') {
    // watch your own kicks fly: the camera pulls back while they are up there
    if (ev.id === S.me) S.follow = { o: ev.o, player: !!ev.pl, until: performance.now() + 20000 };
  }
  if (ev.k === 'perfect') view.popup(at, 'PERFECT!', '#6cf27a');
  else if (ev.k === 'kick') view.popup(at, 'POW!', '#ffd93d');
  else if (ev.k === 'score') {
    view.popup(at, `+${ev.v}`, '#ffd93d');
    if (ev.id === S.me) toast(`+${ev.v} points!`);
  } else if (ev.k === 'whiff') view.popup(at, 'swish', '#c8d2ff');
}

let toastTimer = 0;
function toast(text) {
  hud.toast.textContent = text;
  hud.toast.classList.add('on');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => hud.toast.classList.remove('on'), 1600);
}

let rosterAt = 0;
function updateRoster() {
  const now = performance.now();
  if (now - rosterAt < 500) return;
  rosterAt = now;
  const me = S.players.get(S.me);
  if (me && String(me.score) !== hudScore) {
    hudScore = String(me.score);
    hud.score.textContent = hudScore;
  }
  const rows = [...S.players.entries()]
    .sort((a, b) => b[1].score - a[1].score)
    .slice(0, 6)
    .map(([id, p]) => `<div class="${id === S.me ? 'me' : ''}">${escapeHtml(p.name)} · ${p.score}</div>`)
    .join('');
  if (rows !== hudRoster) {
    hudRoster = rows;
    hud.roster.innerHTML = rows;
  }
}

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

// --- boot ---------------------------------------------------------------
$('intro').addEventListener('click', () => $('intro').classList.add('hide'));
if (location.hash === '#go') $('intro').classList.add('hide');
addEventListener('keydown', () => $('intro').classList.add('hide'));

addEventListener('resize', () => view.resize(innerWidth, innerHeight));
view.resize(innerWidth, innerHeight);

const _f = new THREE.Vector3();
const _r = new THREE.Vector3();
const _mv = new THREE.Vector3();
const _up = new THREE.Vector3(0, 1, 0);
// ?stats prints fps / resolution / draw calls so a slow device can be checked
// without a profiler.
const stats = location.search.includes('stats')
  ? Object.assign(document.createElement('div'), { id: 'stats' })
  : null;
if (stats) document.body.append(stats);

let lastRender = 0;
let sendAcc = 0;
let statFrames = 0;
let statMs = 0;
let statJs = 0;
let statWorst = 0;

window.PK = { S, view, input, feed: handleEvent };

function frame(now) {
  requestAnimationFrame(frame);
  // Render every callback the compositor gives us. Skipping frames to hit a
  // fixed rate halves the rate on 90Hz panels instead of pacing it.
  const since = now - lastRender;
  lastRender = now;
  const t0 = stats ? performance.now() : 0;
  const dt = Math.min(since / 1000, 0.05);
  const st = input.state;

  // camera
  const cam = input.takeCam();
  const yawDelta = cam.yaw + st.camKey * dt * 1.9;
  S.camPitch = clamp(S.camPitch + cam.pitch, -0.35, 1.3);
  S.camDist = clamp(S.camDist + input.takeZoom(), 12, 120);

  const me = S.players.get(S.me);
  const focus = me ? me.pos : new THREE.Vector3(0, view.radius + 2, 0);

  // flight camera: blend towards a wide shot while the thing you kicked is up
  let viewPitch = S.camPitch;
  let viewDist = S.camDist;
  if (S.follow) {
    const f = S.follow;
    const body = f.player ? S.players.get(f.o) : view.props.get(f.o);
    if (!body || performance.now() > f.until) S.follow = null;
    else {
      const alt = body.tgt.length() - view.radius;
      const k = clamp((alt - 4) / 12, 0, 1);
      viewDist += (clamp(28 + alt * 1.7, 28, 115) - viewDist) * k;
      viewPitch += (0.5 - viewPitch) * k;
    }
  }
  if (S.ready) view.updateCamera(focus, yawDelta, viewPitch, viewDist);

  // camera-relative run direction, flattened onto the surface tangent
  _up.copy(focus).normalize();
  _f.subVectors(focus, view.camera.position).normalize().projectOnPlane(_up);
  if (_f.lengthSq() < 1e-6) _f.set(0, 0, -1).projectOnPlane(_up);
  _f.normalize();
  _r.crossVectors(_f, _up).normalize();
  _mv.copy(_f).multiplyScalar(st.ay).addScaledVector(_r, st.ax);
  if (_mv.lengthSq() > 1) _mv.normalize();

  sendAcc += dt;
  if (sendAcc >= 1 / 30) {
    sendAcc = 0;
    net.send({ t: 'i', m: [_mv.x, _mv.y, _mv.z], j: input.takeJump(), k: input.kick });
  }

  // smooth server state, then push it into the scene
  for (const [id, e] of S.players) {
    const k = 1 - Math.exp(-dt * (id === S.me ? 26 : 16));
    e.pos.lerp(e.tgt, k);
    view.placePlayer(view.players.get(id), e.pos, e.yaw, e.air, e.st, dt);
  }

  // what this player's kick would hit, plus the ground cursors
  if (me) {
    let target = null;
    const hit = me.tp ? S.players.get(me.tg) : view.props.get(me.tg);
    if (hit) {
      const up = hit.pos.clone().normalize();
      target = {
        pos: hit.pos.clone().addScaledVector(up, me.tp ? -0.85 : -0.3),
        r: me.tp ? 1.0 : Math.min(1.5, Math.max(0.6, hit.h * 0.55)),
      };
    }
    view.setAim(me.pos, me.yaw, target, S.charge >= 0.85, S.charge);
  }

  const chargeOn = S.charge > 0.02;
  if (chargeOn !== hudChargeOn) {
    hudChargeOn = chargeOn;
    hud.charge.classList.toggle('on', chargeOn);
  }
  const chargeW = `${(S.charge * 100).toFixed(1)}%`;
  if (chargeW !== hudChargeW) {
    hudChargeW = chargeW;
    hud.fill.style.width = chargeW;
  }

  view.update(dt);
  view.render();
  view.adapt(since, now);

  if (stats) {
    statFrames++;
    statMs += since;
    statJs += performance.now() - t0;
    statWorst = Math.max(statWorst, since);
    if (statMs > 500) {
      const info = view.renderer.info.render;
      const gl = view.renderer.getContext();
      stats.textContent = `${Math.round((statFrames * 1000) / statMs)} fps · `
        + `${(statMs / statFrames).toFixed(1)}ms · js ${statJs.toFixed(1)}ms · `
        + `${gl.drawingBufferWidth}x${gl.drawingBufferHeight} · `
        + `${info.calls} calls · ${Math.round(info.triangles / 1000)}k tris`;
      statFrames = 0;
      statMs = 0;
      statWorst = 0;
      statJs = 0;
    }
  }
}

requestAnimationFrame(frame);
