import * as THREE from 'three';
import { createView } from './view.js';
import { createInput } from './input.js';
import { connect } from './net.js';

const $ = (id) => document.getElementById(id);
const canvas = $('c');
const view = createView(canvas);
const input = createInput(canvas, { stick: $('stick'), knob: $('knob'), jump: $('jump'), kick: $('kick') });

const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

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
    $('conn').textContent = text === 'live' ? '' : text;
    $('conn').classList.toggle('hide', text === 'live');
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
  const el = $('toast');
  el.textContent = text;
  el.classList.add('on');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove('on'), 1600);
}

let rosterAt = 0;
function updateRoster() {
  const now = performance.now();
  if (now - rosterAt < 250) return;
  rosterAt = now;
  const me = S.players.get(S.me);
  if (me) $('score').textContent = me.score;
  const rows = [...S.players.entries()]
    .sort((a, b) => b[1].score - a[1].score)
    .slice(0, 6)
    .map(([id, p]) => `<div class="${id === S.me ? 'me' : ''}">${escapeHtml(p.name)} · ${p.score}</div>`);
  $('roster').innerHTML = rows.join('');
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
let last = performance.now();
let sendAcc = 0;

window.PK = { S, view, input };

function frame(now) {
  const dt = Math.min((now - last) / 1000, 0.05);
  last = now;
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
  $('charge').classList.toggle('on', chargeOn);
  $('chargeFill').style.width = `${(S.charge * 100).toFixed(1)}%`;

  view.update(dt);
  view.render();
  requestAnimationFrame(frame);
}

requestAnimationFrame(frame);
