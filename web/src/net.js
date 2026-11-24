// One websocket, JSON messages, auto reconnect. The server is authoritative:
// we only ever send intent and render what comes back.

// A random token kept in localStorage is the player's identity: the server
// uses it to find the remembered name and score after a refresh or restart.
const TOKEN_KEY = 'planetkick.token';

function token() {
  try {
    const t = localStorage.getItem(TOKEN_KEY);
    if (t && /^[0-9a-f]{16,64}$/.test(t)) return t;
  } catch {
    // private mode with storage disabled: just be a new player each time
  }
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  const t = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  try {
    localStorage.setItem(TOKEN_KEY, t);
  } catch {
    // ignore
  }
  return t;
}

export function connect({ onWelcome, onSnapshot, onStatus }) {
  let ws = null;
  let retry = 0;
  let full = false;

  function open() {
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    ws = new WebSocket(`${proto}://${location.host}/ws?p=${token()}`);
    ws.onopen = () => {
      retry = 0;
      full = false;
      onStatus('live');
    };
    ws.onmessage = (e) => {
      const m = JSON.parse(e.data);
      if (m.t === 'w') onWelcome(m);
      else if (m.t === 's') onSnapshot(m);
      else if (m.t === 'full') full = true;
    };
    ws.onclose = () => {
      // a full server is worth retrying, just not every half second
      onStatus(full ? 'server full' : 'reconnecting…');
      setTimeout(open, full ? 5000 : Math.min(400 * ++retry, 4000));
    };
    ws.onerror = () => ws.close();
  }

  open();

  return {
    send(msg) {
      if (ws && ws.readyState === 1) ws.send(JSON.stringify(msg));
    },
  };
}
