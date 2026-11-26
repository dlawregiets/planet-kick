import * as THREE from 'three';
import { sampleBuf } from './interp.js';

// ---- cartoon shading ------------------------------------------------------
// Three flat brightness steps is the whole "comic" trick.
const GRAD = (() => {
  const d = new Uint8Array([110, 110, 110, 255, 200, 200, 200, 255, 255, 255, 255, 255]);
  const t = new THREE.DataTexture(d, 3, 1, THREE.RGBAFormat);
  t.minFilter = THREE.NearestFilter;
  t.magFilter = THREE.NearestFilter;
  t.needsUpdate = true;
  return t;
})();

// Mirrors game.terrainH in internal/game/game.go: flat ground (0) everywhere
// except shallow bowls that hold the lakes. Both sides must agree or players
// sink into or hover over the ground.
export function terrainH(d) {
  const n = Math.sin(d.x * 3.9 + 0.7) * Math.cos(d.y * 3.3 - 0.3)
    + 0.55 * Math.sin(d.z * 5.4 + 1.9) * Math.cos(d.x * 6.1 + 0.4)
    + 0.3 * Math.sin(d.y * 8.3 + 2.2) * Math.sin(d.z * 7.1 - 1.1);
  // only the deepest noise areas dip, so lakes are compact bowls
  return -Math.min(1.4, Math.max(0, (-n - 0.6) * 1.7));
}

const PAL = {
  grass: [0x7ec850, 0x63b23c, 0x93dd63, 0x6fc246, 0x5aa838],
  sand: 0xd8c07a,
  water: 0x3f9dff,
  trunk: 0x8a5a35,
  leaf: [0x3fa650, 0x59c463],
  rock: 0x9aa3ad,
  sheep: 0xf4f2ea,
  pig: 0xf59aa8,
  mushroom: 0xf2555f,
  flower: [0xffd93d, 0xff7eb6, 0xff6b4a, 0xb98cff],
  ball: 0xff8a3d,
  sky: 0x0a0e22,
};

// One shared material per colour: 300 unique materials is 300 state changes
// per frame, and on mobile GPUs that is most of the draw cost.
const toonCache = new Map();
function toon(color) {
  let m = toonCache.get(color);
  if (!m) {
    m = new THREE.MeshToonMaterial({ color, gradientMap: GRAD });
    toonCache.set(color, m);
  }
  return m;
}

function flat(geo) {
  const g = geo.index ? geo.toNonIndexed() : geo;
  g.computeVertexNormals();
  return g;
}

// Resolution ladder. Starting at 2 keeps desktops crisp; a slow device walks
// down this list until the frame budget fits. The last two steps also help
// budget tablets that only have a 1x screen.
const DPR_STEPS = [2, 1.75, 1.5, 1.25, 1, 0.85, 0.75, 0.6, 0.5];

const UP = new THREE.Vector3(0, 1, 0);
const _upv = new THREE.Vector3();
const _pup = new THREE.Vector3();
const _poff = new THREE.Vector3();
const _xAxis = new THREE.Vector3(1, 0, 0);
const _lean = new THREE.Quaternion();

// Player coats: deliberately no greens, the planet is made of green.
const PLAYER_COLS = [0xff5d8f, 0x4db8ff, 0xffd93d, 0xb98cff, 0xff8a3d, 0x5cf2e0];

// Same tangent frame the server uses, so facing and prop yaw always agree.
export function frame(up) {
  const ref = Math.abs(up.y) > 0.99 ? new THREE.Vector3(1, 0, 0) : new THREE.Vector3(0, 1, 0);
  const east = new THREE.Vector3().crossVectors(ref, up).normalize();
  const north = new THREE.Vector3().crossVectors(up, east).normalize();
  return { east, north };
}

const _fwd = new THREE.Vector3();
const _right = new THREE.Vector3();
const _m4 = new THREE.Matrix4();

// Quaternion that stands a model upright on the sphere and turns it to yaw.
function stance(up, yaw) {
  const { east, north } = frame(up);
  _fwd.copy(north).multiplyScalar(Math.cos(yaw)).addScaledVector(east, Math.sin(yaw)).normalize();
  _right.crossVectors(_fwd, up).normalize();
  _m4.makeBasis(_right, up, _fwd.clone().negate());
  return new THREE.Quaternion().setFromRotationMatrix(_m4);
}

// ---- prop models ---------------------------------------------------------
// Every builder sits on y = 0 so the caller can centre it inside a group.

function mkTree(s) {
  const g = new THREE.Group();
  const trunk = new THREE.Mesh(new THREE.CylinderGeometry(0.13 * s, 0.2 * s, 1.0 * s, 6), toon(PAL.trunk));
  trunk.position.y = 0.5 * s;
  const c1 = new THREE.Mesh(flat(new THREE.ConeGeometry(0.8 * s, 1.3 * s, 7)), toon(PAL.leaf[0]));
  c1.position.y = 1.3 * s;
  const c2 = new THREE.Mesh(flat(new THREE.ConeGeometry(0.6 * s, 1.1 * s, 7)), toon(PAL.leaf[1]));
  c2.position.y = 2.0 * s;
  g.add(trunk, c1, c2);
  return g;
}

function mkBush(s) {
  const g = new THREE.Group();
  const b = new THREE.Mesh(flat(new THREE.IcosahedronGeometry(0.55 * s, 0)), toon(PAL.leaf[0]));
  b.position.y = 0.5 * s;
  b.scale.y = 0.8;
  const b2 = new THREE.Mesh(flat(new THREE.IcosahedronGeometry(0.34 * s, 0)), toon(PAL.leaf[1]));
  b2.position.set(0.38 * s, 0.35 * s, 0.1 * s);
  g.add(b, b2);
  return g;
}

function mkRock(s) {
  const r = new THREE.Mesh(flat(new THREE.DodecahedronGeometry(0.5 * s, 0)), toon(PAL.rock));
  r.position.y = 0.45 * s;
  r.rotation.set(0.4, 0.8, 0.2);
  r.scale.set(1.1, 0.8, 1);
  return r;
}

function mkMushroom(s) {
  const g = new THREE.Group();
  const stem = new THREE.Mesh(new THREE.CylinderGeometry(0.1 * s, 0.14 * s, 0.5 * s, 8), toon(0xfff3dd));
  stem.position.y = 0.25 * s;
  const cap = new THREE.Mesh(new THREE.SphereGeometry(0.34 * s, 12, 8, 0, Math.PI * 2, 0, Math.PI / 2), toon(PAL.mushroom));
  cap.position.y = 0.5 * s;
  cap.scale.y = 0.85;
  g.add(stem, cap);
  return g;
}

function mkFlower(s, i) {
  const g = new THREE.Group();
  const stem = new THREE.Mesh(new THREE.CylinderGeometry(0.03 * s, 0.03 * s, 0.4 * s, 5), toon(PAL.leaf[0]));
  stem.position.y = 0.2 * s;
  const head = new THREE.Mesh(flat(new THREE.IcosahedronGeometry(0.16 * s, 0)), toon(PAL.flower[i % PAL.flower.length]));
  head.position.y = 0.44 * s;
  g.add(stem, head);
  return g;
}

function mkBall(s) {
  const b = new THREE.Mesh(new THREE.SphereGeometry(0.36 * s, 16, 12), toon(PAL.ball));
  b.position.y = 0.37 * s;
  const belt = new THREE.Mesh(new THREE.TorusGeometry(0.365 * s, 0.055 * s, 6, 18), toon(0xfff3dd));
  belt.position.y = 0.37 * s;
  belt.rotation.x = Math.PI / 2;
  const g = new THREE.Group();
  g.add(b, belt);
  return g;
}

function quadruped(s, bodyCol, headCol, snout) {
  const g = new THREE.Group();
  const body = new THREE.Mesh(flat(new THREE.BoxGeometry(0.9 * s, 0.55 * s, 0.55 * s)), toon(bodyCol));
  body.position.y = 0.5 * s;
  const head = new THREE.Mesh(flat(new THREE.BoxGeometry(0.38 * s, 0.38 * s, 0.4 * s)), toon(headCol));
  head.position.set(0, 0.68 * s, -0.42 * s);
  g.add(body, head);
  if (snout) {
    const sn = new THREE.Mesh(new THREE.CylinderGeometry(0.11 * s, 0.11 * s, 0.12 * s, 8), toon(snout));
    sn.rotation.x = Math.PI / 2;
    sn.position.set(0, 0.66 * s, -0.64 * s);
    g.add(sn);
  }
  const legs = [];
  for (const [x, z] of [[-0.3, -0.16], [0.3, -0.16], [-0.3, 0.16], [0.3, 0.16]]) {
    const geo = new THREE.BoxGeometry(0.12 * s, 0.3 * s, 0.12 * s);
    geo.translate(0, -0.15 * s, 0); // pivot at the hip so it can swing
    const leg = new THREE.Mesh(geo, toon(headCol));
    leg.position.set(x * s, 0.3 * s, z * s);
    g.add(leg);
    legs.push(leg);
  }
  g.userData.legs = legs;
  return g;
}

const KIND = {
  tree: { h: 2.65, build: mkTree },
  bush: { h: 0.95, build: mkBush },
  rock: { h: 0.85, build: mkRock },
  mushroom: { h: 0.8, build: mkMushroom },
  flower: { h: 0.5, build: mkFlower },
  ball: { h: 0.75, build: mkBall },
  sheep: { h: 1.0, build: (s) => quadruped(s, PAL.sheep, 0x3a3a44, 0) },
  pig: { h: 0.95, build: (s) => quadruped(s, PAL.pig, 0xf7b3bd, 0xd96c7f) },
};

// ---- the view ------------------------------------------------------------

export function createView(canvas) {
  // No MSAA on touch devices: tile-based mobile GPUs pay for the extra samples
  // in bandwidth, and the resolution ladder already supersamples on fast ones.
  const coarse = matchMedia('(pointer: coarse)').matches;
  const renderer = new THREE.WebGLRenderer({
    canvas, antialias: !coarse, alpha: true, powerPreference: 'high-performance',
  });
  renderer.setPixelRatio(Math.min(devicePixelRatio, DPR_STEPS[0]));
  // the sky is a CSS gradient behind the canvas, so it costs no fill at all
  renderer.setClearColor(PAL.sky, 0);

  const scene = new THREE.Scene();

  const camera = new THREE.PerspectiveCamera(55, 1, 0.4, 3000);

  const hemi = new THREE.HemisphereLight(0xbfe8ff, 0x2f4a22, 1.15);
  const sun = new THREE.DirectionalLight(0xfff2cf, 2.1);
  const fill = new THREE.DirectionalLight(0x8fa8ff, 0.55);
  scene.add(hemi, sun, sun.target, fill, fill.target);

  // stars
  {
    const n = 500;
    const pos = new Float32Array(n * 3);
    for (let i = 0; i < n; i++) {
      const v = new THREE.Vector3(Math.random() * 2 - 1, Math.random() * 2 - 1, Math.random() * 2 - 1).normalize();
      v.multiplyScalar(700 + Math.random() * 500);
      pos.set([v.x, v.y, v.z], i * 3);
    }
    const geo = new THREE.BufferGeometry();
    geo.setAttribute('position', new THREE.BufferAttribute(pos, 3));
    scene.add(new THREE.Points(geo, new THREE.PointsMaterial({ color: 0xdfe8ff, size: 3.2, sizeAttenuation: false, fog: false })));
  }

  const planet = new THREE.Group();
  scene.add(planet);

  const props = new Map(); // idx -> { mesh, h, pos, tgt, air, grounded }
  const players = new Map(); // id -> { mesh, pos, tgt }
  const pops = [];
  let radius = 30;
  let propR = 0.4; // how far a prop's physics centre sits above its base
  let waterLevel = -0.55; // sea level, from the server (below flat ground)

  function makePlanet(r) {
    planet.clear();
    const geo = new THREE.IcosahedronGeometry(r, 6);
    const p = geo.attributes.position;
    const colors = new Float32Array(p.count * 3);
    const v = new THREE.Vector3();
    const c = new THREE.Color();
    for (let f = 0; f < p.count; f += 3) {
      // one grass tone per face for a dappled look, sand and rock by height
      const tone = PAL.grass[(f / 3) % PAL.grass.length];
      const shade = Math.sin(f * 1.7) * 0.02;
      for (let k = 0; k < 3; k++) {
        v.fromBufferAttribute(p, f + k).normalize();
        const h = terrainH(v);
        c.setHex(h < waterLevel + 0.12 ? PAL.sand : tone);
        c.offsetHSL(0, 0, shade);
        v.multiplyScalar(r + h);
        p.setXYZ(f + k, v.x, v.y, v.z);
        colors.set([c.r, c.g, c.b], (f + k) * 3);
      }
    }
    geo.setAttribute('color', new THREE.BufferAttribute(colors, 3));
    geo.computeVertexNormals();
    const mat = new THREE.MeshToonMaterial({ vertexColors: true, gradientMap: GRAD });
    planet.add(new THREE.Mesh(geo, mat));

    // the sea: a translucent shell the land pokes through
    const water = new THREE.Mesh(
      new THREE.IcosahedronGeometry(r + waterLevel, 4),
      new THREE.MeshToonMaterial({
        color: PAL.water, gradientMap: GRAD, transparent: true, opacity: 0.74, depthWrite: false,
      }),
    );
    planet.add(water);
  }

  function makePlayer(id) {
    const hex = PLAYER_COLS[(Math.max(id, 1) - 1) % PLAYER_COLS.length];
    const col = new THREE.Color(hex);
    const g = new THREE.Group();
    const dark = new THREE.MeshBasicMaterial({ color: 0x14131f, side: THREE.BackSide });

    const body = new THREE.Mesh(new THREE.CapsuleGeometry(0.34, 0.34, 4, 12), toon(hex));
    body.position.y = -0.12;
    const bodyOut = new THREE.Mesh(new THREE.CapsuleGeometry(0.37, 0.34, 4, 12), dark);
    bodyOut.position.y = -0.12;

    const head = new THREE.Mesh(new THREE.SphereGeometry(0.33, 16, 12), toon(hex));
    head.position.y = 0.44;
    const headOut = new THREE.Mesh(new THREE.SphereGeometry(0.36, 16, 12), dark);
    headOut.position.y = 0.44;

    g.add(body, bodyOut, head, headOut);

    for (const x of [-0.12, 0.12]) {
      const eye = new THREE.Mesh(new THREE.SphereGeometry(0.065, 8, 6), new THREE.MeshBasicMaterial({ color: 0x14131f }));
      eye.position.set(x, 0.47, -0.28);
      g.add(eye);
    }
    for (const x of [-0.17, 0.17]) {
      const foot = new THREE.Mesh(new THREE.SphereGeometry(0.13, 8, 6), toon(hex));
      foot.position.set(x, -0.78, 0);
      g.add(foot);
    }
    for (const x of [-0.19, 0.19]) {
      const ear = new THREE.Mesh(new THREE.ConeGeometry(0.1, 0.24, 5), toon(hex));
      ear.position.set(x, 0.75, 0);
      ear.rotation.z = x > 0 ? -0.35 : 0.35;
      g.add(ear);
    }
    const tail = new THREE.Mesh(new THREE.SphereGeometry(0.13, 8, 6), toon(hex));
    tail.position.set(0, -0.18, 0.34);
    g.add(tail);
    scene.add(g);
    return { mesh: g, pos: new THREE.Vector3(), tgt: new THREE.Vector3(), label: null, name: '' };
  }

  function nameTag(text) {
    const cv = document.createElement('canvas');
    cv.width = 256;
    cv.height = 64;
    const ctx = cv.getContext('2d');
    ctx.font = 'bold 34px "Comic Sans MS", "Chalkboard SE", system-ui, sans-serif';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.lineWidth = 8;
    ctx.strokeStyle = '#14131f';
    ctx.strokeText(text, 128, 34);
    ctx.fillStyle = '#ffffff';
    ctx.fillText(text, 128, 34);
    const tex = new THREE.CanvasTexture(cv);
    tex.colorSpace = THREE.SRGBColorSpace;
    const sp = new THREE.Sprite(new THREE.SpriteMaterial({ map: tex, transparent: true, depthWrite: false }));
    sp.scale.set(2.8, 0.7, 1);
    scene.add(sp);
    return sp;
  }

  function setName(id, text) {
    const e = players.get(id);
    if (!e || e.name === text) return;
    e.name = text;
    if (e.label) {
      scene.remove(e.label);
      e.label.material.map.dispose();
      e.label.material.dispose();
    }
    e.label = nameTag(text);
  }

  function world(w) {
    radius = w.r;
    propR = w.pr || 0.4;
    waterLevel = w.water ?? -0.55;
    makePlanet(w.r);
    for (const e of props.values()) scene.remove(e.mesh);
    for (const e of players.values()) {
      scene.remove(e.mesh);
      if (e.label) scene.remove(e.label); // a reconnect must not leak name tags
    }
    props.clear();
    players.clear();
    for (const d of w.props) addProp(d);
    return { you: w.you };
  }

  function addProp(d) {
    const kind = KIND[d.k] || KIND.bush;
    const h = kind.h * d.s;
    const inner = kind.build(d.s, d.i);
    inner.position.y = -h / 2;
    const g = new THREE.Group();
    g.add(inner);
    scene.add(g);
    const pos = new THREE.Vector3().fromArray(d.p);
    // no sample yet: the buffer fills from the first snapshot, on its clock
    const e = {
      mesh: g, h, yaw: d.y, pos, tgt: pos.clone(), placed: pos.clone(),
      buf: [], air: 0, grounded: true, legs: inner.userData.legs || null,
    };
    props.set(d.i, e);
    placeProp(e);
    return e;
  }

  function placeProp(e) {
    // animals are re-placed every frame, so no fresh vectors in here
    const up = _pup.copy(e.pos).normalize();
    const q = stance(up, e.yaw);
    if (!e.grounded) {
      q.multiply(new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(1, 0, 0), e.air * 4.2));
    }
    e.mesh.quaternion.copy(q);
    // the body centre is propR above the ground; the model's base must be
    // exactly on the surface, not floating at the centre
    e.mesh.position.copy(e.pos).addScaledVector(up, -propR)
      .add(_poff.set(0, e.h / 2, 0).applyQuaternion(q));

    // wandering animals get a walk cycle: diagonal pairs, swinging from the hip
    if (e.legs) {
      const moving = e.pos.distanceToSquared(e.placed) > 1e-8;
      const t = performance.now() * 0.009;
      const swing = moving ? 0.55 : 0;
      for (let i = 0; i < e.legs.length; i++) {
        const leg = e.legs[i];
        const target = swing ? Math.sin(t + (i === 0 || i === 3 ? 0 : Math.PI)) * swing : 0;
        leg.rotation.x += (target - leg.rotation.x) * 0.4;
      }
    }
  }

  function addPlayer(id) {
    const e = makePlayer(id);
    players.set(id, e);
    return e;
  }

  function removePlayer(id) {
    const e = players.get(id);
    if (!e) return;
    scene.remove(e.mesh);
    if (e.label) scene.remove(e.label);
    players.delete(id);
  }

  function placePlayer(e, pos, yaw, air, st, dt = 0) {
    const up = _upv.copy(pos).normalize();
    if (e.label) e.label.position.copy(pos).addScaledVector(up, 1.5);
    const q = stance(up, yaw);
    if (st === 1) q.multiply(new THREE.Quaternion().setFromAxisAngle(_xAxis, air * 5.5));
    if (st === 2) q.multiply(new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(0, 0, 1), 0.5));

    // run cycle: bob + a forward lean, straight from how far the body moved
    if (!e.prev) e.prev = new THREE.Vector3().copy(pos);
    const speed = dt > 0 ? e.prev.distanceTo(pos) / dt : 0;
    e.prev.copy(pos);
    const gait = st === 0 ? Math.min(speed / 9, 1) : 0;
    e.phase = (e.phase || 0) + Math.min(speed, 12) * dt * 3.4;
    if (gait > 0.05) q.multiply(_lean.setFromAxisAngle(_xAxis, gait * 0.16));

    e.mesh.quaternion.slerp(q, 0.35);
    e.mesh.position.copy(pos).addScaledVector(up, Math.abs(Math.sin(e.phase)) * 0.14 * gait);
  }

  // ---- aim cursor ----
  // A ring under your feet, a chevron where the kick goes, and a ring around
  // whatever that kick would hit right now.
  const ringGeo = new THREE.TorusGeometry(1, 0.075, 6, 26);
  ringGeo.rotateX(Math.PI / 2);
  const selfRing = new THREE.Mesh(ringGeo, new THREE.MeshBasicMaterial({
    color: 0xffffff, transparent: true, opacity: 0.45, depthWrite: false,
  }));
  const targetRing = new THREE.Mesh(ringGeo, new THREE.MeshBasicMaterial({
    color: 0xffd93d, transparent: true, opacity: 0.95, depthWrite: false,
  }));
  targetRing.visible = false;
  const chevGeo = new THREE.ConeGeometry(0.5, 1.5, 3);
  chevGeo.rotateX(-Math.PI / 2);
  const chevron = new THREE.Mesh(chevGeo, new THREE.MeshBasicMaterial({
    color: 0xffd93d, transparent: true, opacity: 0.55, depthWrite: false,
  }));
  scene.add(selfRing, targetRing, chevron);

  const _aimUp = new THREE.Vector3();
  const _aimF = new THREE.Vector3();
  const HOT = 0xffd93d;
  const SWEET = 0x6cf27a;

  function setAim(mePos, yaw, target, perfect, charge) {
    const up = _aimUp.copy(mePos).normalize();
    const f = _aimF.copy(facingDown(yaw, up));
    const q = stance(up, yaw);

    selfRing.position.copy(mePos).addScaledVector(up, -0.84);
    selfRing.quaternion.copy(q);
    selfRing.scale.setScalar(0.95 + Math.sin(performance.now() * 0.004) * 0.03);

    const charged = charge > 0.05;
    chevron.position.copy(mePos).addScaledVector(f, 1.9).addScaledVector(up, -0.8);
    chevron.quaternion.copy(q);
    chevron.material.opacity = charged ? 0.95 : 0.5;
    chevron.material.color.setHex(perfect ? SWEET : HOT);

    if (target) {
      targetRing.visible = true;
      targetRing.position.copy(target.pos);
      targetRing.quaternion.copy(q);
      targetRing.scale.setScalar(target.r * (1 + Math.sin(performance.now() * 0.008) * 0.07));
      targetRing.material.color.setHex(perfect ? SWEET : HOT);
    } else {
      targetRing.visible = false;
    }
  }

  function facingDown(yaw, up) {
    const { east, north } = frame(up);
    return north.multiplyScalar(Math.cos(yaw)).addScaledVector(east, Math.sin(yaw)).normalize();
  }

  // ---- camera ----
  // The heading is a world-space tangent that is parallel transported as the
  // player walks around the planet. Without that, "forward" would slowly spiral
  // instead of following a great circle.
  const cam = {
    up: new THREE.Vector3(0, 1, 0),
    tan: new THREE.Vector3(0, 0, -1),
    ready: false,
  };
  const camTarget = new THREE.Vector3();
  const viewDir = new THREE.Vector3();
  const camUp = new THREE.Vector3(0, 1, 0);
  const _nup = new THREE.Vector3();
  const _camDir = new THREE.Vector3();
  const _axis = new THREE.Vector3();
  const _side = new THREE.Vector3();

  function updateCamera(focus, yawDelta, pitch, dist) {
    _nup.copy(focus).normalize();
    if (!cam.ready) {
      cam.tan.copy(frame(_nup).north);
      cam.up.copy(_nup);
      cam.ready = true;
    }
    const w = _axis.crossVectors(cam.up, _nup);
    const s = w.length();
    if (s > 1e-7) {
      cam.tan.applyAxisAngle(w.multiplyScalar(1 / s), Math.atan2(s, cam.up.dot(_nup)));
    }
    cam.up.copy(_nup);
    if (yawDelta) cam.tan.applyAxisAngle(_nup, -yawDelta);
    cam.tan.addScaledVector(_nup, -cam.tan.dot(_nup));
    if (cam.tan.lengthSq() < 1e-6) cam.tan.copy(frame(_nup).north);
    cam.tan.normalize();

    const cp = Math.cos(pitch);
    const sp = Math.sin(pitch);
    viewDir.copy(cam.tan).multiplyScalar(cp).addScaledVector(_nup, -sp);
    camTarget.copy(focus);
    camera.position.copy(camTarget).addScaledVector(viewDir, -dist);
    const r = camera.position.length();
    const floor = radius + terrainH(_camDir.copy(camera.position).multiplyScalar(1 / r)) + 1.5;
    if (r < floor) camera.position.multiplyScalar(floor / r);
    camUp.lerp(_nup, 0.25).normalize();
    camera.up.copy(camUp);
    camera.lookAt(camTarget);

    // sun follows the local frame so every spot on the planet is lit
    _side.crossVectors(_nup, cam.tan);
    sun.position.copy(camTarget).addScaledVector(_nup, 90).addScaledVector(cam.tan, -40).addScaledVector(_side, 25);
    sun.target.position.copy(camTarget);
    fill.position.copy(camTarget).addScaledVector(_nup, -40).addScaledVector(cam.tan, 60);
    fill.target.position.copy(camTarget);
  }

  // ---- comic popups ----
  const POPUP_FONT = 'bold 72px "Comic Sans MS", "Chalkboard SE", system-ui, sans-serif';
  const measure = document.createElement('canvas').getContext('2d');

  function popup(pos, text, color = '#ffd93d') {
    // size the canvas to the text so long strings ("BONK +120") are not clipped
    measure.font = POPUP_FONT;
    const w = Math.ceil(measure.measureText(text).width) + 56;
    const cv = document.createElement('canvas');
    cv.width = w;
    cv.height = 128;
    const ctx = cv.getContext('2d');
    ctx.font = POPUP_FONT;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.lineWidth = 12;
    ctx.strokeStyle = '#14131f';
    ctx.strokeText(text, w / 2, 66);
    ctx.fillStyle = color;
    ctx.fillText(text, w / 2, 66);

    const tex = new THREE.CanvasTexture(cv);
    tex.colorSpace = THREE.SRGBColorSpace;
    const sp = new THREE.Sprite(new THREE.SpriteMaterial({ map: tex, transparent: true, depthTest: false }));
    sp.position.copy(pos);
    // 2 world units tall, width follows the canvas aspect
    sp.userData.base = new THREE.Vector2(2 * (w / 128), 2);
    sp.userData.life = 0;
    sp.scale.set(sp.userData.base.x, sp.userData.base.y, 1);
    scene.add(sp);
    pops.push(sp);
  }

  function update(dt, rt) {
    for (const e of props.values()) {
      sampleBuf(e.buf, rt, e.pos);
      // planted props need no work; anything flying, tumbling or walking is
      // re-placed (animals need it every frame to keep the walk cycle going)
      if (!e.legs && e.grounded && e.pos.distanceToSquared(e.placed) < 1e-8) continue;
      placeProp(e);
      e.placed.copy(e.pos);
    }
    for (let i = pops.length - 1; i >= 0; i--) {
      const s = pops[i];
      s.userData.life += dt;
      s.position.y += dt * 1.6;
      const k = 1 + Math.min(1, s.userData.life * 6) * 0.25;
      s.scale.set(s.userData.base.x * k, s.userData.base.y * k, 1);
      s.material.opacity = 1 - Math.max(0, (s.userData.life - 0.7) / 0.6);
      if (s.userData.life > 1.3) {
        scene.remove(s);
        s.material.map.dispose();
        s.material.dispose();
        pops.splice(i, 1);
      }
    }
  }

  function resize(w, h) {
    lastW = w;
    lastH = h;
    renderer.setSize(w, h, false);
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
  }

  // Adaptive resolution: never steps up, so it cannot oscillate. The budget is
  // an absolute 20ms per frame, which means "under 50fps" on any refresh rate.
  let dprStep = 0;
  let lastW = 1;
  let lastH = 1;
  let badWindows = 0;
  let samples = [];
  let windowAt = 0;

  function adapt(dtMs, now) {
    if (dprStep >= DPR_STEPS.length - 1) return;
    // ignore the first 1.5s: shader compile and buffer uploads are not a
    // steady state, and a one-way ladder must not be tripped by startup
    if (now < 1500) return;
    samples.push(dtMs);
    if (now - windowAt < 400) return;
    windowAt = now;
    samples.sort((a, b) => a - b);
    const median = samples[samples.length >> 1];
    samples = [];
    // >20ms means the device is under 50fps, whatever its refresh rate is
    badWindows = median > 20 ? badWindows + 1 : 0;
    if (badWindows < 2) return;
    badWindows = 0;
    // a hopeless first window skips a step so slow devices settle fast
    dprStep = Math.min(DPR_STEPS.length - 1, dprStep + (median > 45 ? 2 : 1));
    renderer.setPixelRatio(Math.min(devicePixelRatio, DPR_STEPS[dprStep]));
    resize(lastW, lastH);
  }

  return {
    renderer, scene, camera,
    world, addPlayer, removePlayer, placePlayer, setName, setAim, adapt, cam, popup, update, resize, updateCamera,
    props, players,
    get radius() { return radius; },
    render: () => renderer.render(scene, camera),
  };
}
