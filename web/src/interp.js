// Snapshot interpolation.
//
// The server sends state at 30Hz. Rendering the newest sample directly (or
// easing toward it) makes the visible speed of everything beat against the
// display refresh: at 45fps the render gets 1.5 snapshots per frame, so some
// frames move twice as far as others. Instead we keep a short history of
// samples and render slightly in the past, positioned between two real ones,
// which advances the same distance every frame regardless of either rate.

const MAX_SAMPLES = 8;
const TELEPORT = 5; // world units; beyond this we snap instead of sliding

export function pushSample(buf, t, pos) {
  const last = buf[buf.length - 1];
  // respawn/teleport, or a sample from a different clock (a reconnect): start
  // the history over rather than gliding across the planet
  if (last && (t < last.t - 1e-6 || last.p.distanceToSquared(pos) > TELEPORT * TELEPORT)) {
    buf.length = 0;
  }
  buf.push({ t, p: pos.clone() });
  while (buf.length > MAX_SAMPLES) buf.shift();
}

// sampleBuf writes the position at time t into out. Times are seconds on the
// same clock that pushSample was called with.
export function sampleBuf(buf, t, out) {
  if (buf.length === 0) return false;
  if (buf.length === 1 || t <= buf[0].t) {
    out.copy(buf[0].p);
    return true;
  }
  const last = buf[buf.length - 1];
  if (t >= last.t) {
    out.copy(last.p);
    return true;
  }
  for (let i = buf.length - 1; i > 0; i--) {
    const a = buf[i - 1];
    const b = buf[i];
    if (t >= a.t && t <= b.t) {
      const span = b.t - a.t;
      out.lerpVectors(a.p, b.p, span > 1e-5 ? (t - a.t) / span : 1);
      return true;
    }
  }
  out.copy(last.p);
  return true;
}
