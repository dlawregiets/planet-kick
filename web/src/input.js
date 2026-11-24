// Keyboard + touch intent. Camera deltas are accumulated and drained once per
// frame; jump is a one-shot edge.
export function createInput(canvas, ui) {
  const st = {
    ax: 0, // strafe, -1..1
    ay: 0, // forward, -1..1
    kick: false,
    jump: false,
    camYaw: 0,
    camPitch: 0,
    camKey: 0, // -1 / 0 / +1 from Q/E
    zoom: 0,
  };

  const down = new Set();
  const KEYS = {
    KeyW: 'up', ArrowUp: 'up',
    KeyS: 'down', ArrowDown: 'down',
    KeyA: 'left', ArrowLeft: 'left',
    KeyD: 'right', ArrowRight: 'right',
    KeyK: 'kick', KeyJ: 'kick', ShiftLeft: 'kick', ShiftRight: 'kick',
    KeyQ: 'camL', KeyE: 'camR',
    KeyZ: 'zoomIn', KeyX: 'zoomOut',
    Space: 'jump',
  };

  addEventListener('keydown', (e) => {
    const k = KEYS[e.code];
    if (!k) return;
    if (e.code === 'Space') e.preventDefault();
    if (k === 'jump' && !e.repeat) st.jump = true;
    down.add(k);
    sync();
  });
  addEventListener('keyup', (e) => {
    const k = KEYS[e.code];
    if (!k) return;
    down.delete(k);
    sync();
  });
  addEventListener('blur', () => {
    down.clear();
    sync();
  });

  function sync() {
    st.ax = (down.has('right') ? 1 : 0) - (down.has('left') ? 1 : 0);
    st.ay = (down.has('up') ? 1 : 0) - (down.has('down') ? 1 : 0);
    st.kick = down.has('kick');
    st.camKey = (down.has('camR') ? 1 : 0) - (down.has('camL') ? 1 : 0);
  }

  // --- pointer: drag to spin the world, wheel to zoom ---
  let drag = null;
  canvas.addEventListener('pointerdown', (e) => {
    drag = { id: e.pointerId, x: e.clientX, y: e.clientY };
    canvas.setPointerCapture(e.pointerId);
    if (e.pointerType === 'touch') document.body.classList.add('touch');
  });
  canvas.addEventListener('pointermove', (e) => {
    if (!drag || e.pointerId !== drag.id) return;
    st.camYaw += (e.clientX - drag.x) * 0.006;
    st.camPitch += (e.clientY - drag.y) * 0.004;
    drag.x = e.clientX;
    drag.y = e.clientY;
  });
  const endDrag = (e) => {
    if (drag && e.pointerId === drag.id) drag = null;
  };
  canvas.addEventListener('pointerup', endDrag);
  canvas.addEventListener('pointercancel', endDrag);
  canvas.addEventListener('wheel', (e) => {
    e.preventDefault();
    st.zoom += Math.sign(e.deltaY) * 4;
  }, { passive: false });

  // --- touch joystick ---
  let stick = null;
  const knob = ui.knob;
  ui.stick.addEventListener('pointerdown', (e) => {
    e.preventDefault();
    stick = { id: e.pointerId, x: e.clientX, y: e.clientY };
    ui.stick.setPointerCapture(e.pointerId);
  });
  ui.stick.addEventListener('pointermove', (e) => {
    if (!stick || e.pointerId !== stick.id) return;
    const dx = e.clientX - stick.x;
    const dy = e.clientY - stick.y;
    const max = 46;
    const len = Math.hypot(dx, dy);
    const k = len > max ? max / len : 1;
    knob.style.transform = `translate(${dx * k}px, ${dy * k}px)`;
    const norm = Math.min(len, max) / max;
    if (len > 6) {
      st.ax = (dx / len) * norm;
      st.ay = (-dy / len) * norm;
    } else {
      st.ax = 0;
      st.ay = 0;
    }
  });
  const endStick = (e) => {
    if (!stick || e.pointerId !== stick.id) return;
    stick = null;
    st.ax = 0;
    st.ay = 0;
    knob.style.transform = '';
  };
  ui.stick.addEventListener('pointerup', endStick);
  ui.stick.addEventListener('pointercancel', endStick);

  // --- touch buttons ---
  ui.jump.addEventListener('pointerdown', (e) => {
    e.preventDefault();
    st.jump = true;
  });
  const kickOn = (e) => { e.preventDefault(); st.kickBtn = true; };
  const kickOff = (e) => { e.preventDefault(); st.kickBtn = false; };
  ui.kick.addEventListener('pointerdown', kickOn);
  ui.kick.addEventListener('pointerup', kickOff);
  ui.kick.addEventListener('pointercancel', kickOff);
  ui.kick.addEventListener('pointerleave', kickOff);

  if (matchMedia('(pointer: coarse)').matches) document.body.classList.add('touch');

  return {
    state: st,
    // Touch kick button OR keyboard.
    get kick() { return st.kick || !!st.kickBtn; },
    takeJump() {
      const j = st.jump;
      st.jump = false;
      return j;
    },
    takeCam() {
      const c = { yaw: st.camYaw, pitch: st.camPitch };
      st.camYaw = 0;
      st.camPitch = 0;
      return c;
    },
    takeZoom() {
      const z = st.zoom;
      st.zoom = 0;
      return z;
    },
  };
}
