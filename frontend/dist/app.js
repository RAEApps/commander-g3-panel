const $ = id => document.getElementById(id);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; };
const LABELS = { disconnected: 'Disconnected', connecting: 'Connecting…', connected: 'Connected (monitor only)', retrying: 'Connection lost, retrying…' };
const LIGHTS = [['Input on', 'on'], ['Cue', 'cue'], ['Hotkeys', 'hotkeys'], ['Softkeys', 'softkeys']];
let active = false;

function setStatus(status, error) {
  $('status').className = status;
  $('statusText').textContent = LABELS[status];
  $('error').textContent = error || '';
  $('panel').classList.toggle('stale', status !== 'connected');
}

function setActive(on) {
  active = on;
  $('go').textContent = on ? 'Disconnect' : 'Connect';
  $('addr').disabled = on;
}

// Build the fixed parts once.
const meters = [0, 1, 2, 3].map(() => {
  const m = el('div', 'meter'), bar = el('div', 'bar'), label = el('div');
  const segs = Array.from({ length: 10 }, () => bar.appendChild(el('b')));
  m.append(bar, label);
  $('meters').append(m);
  return { segs, label };
});
$('leds').append(el('span'), ...['1', '2', '3', '4'].map(n => el('span', '', n)));
const leds = LIGHTS.map(([name]) => {
  const row = [0, 1, 2, 3].map(() => el('i', 'led'));
  $('leds').append(el('span', '', name), ...row);
  return row;
});
const knobs = {};
for (const [key, name, n] of [['inputs', 'Input', 4], ['volume', 'Headphone volume', 2], ['balance', 'Headphone balance', 2]]) {
  knobs[key] = Array.from({ length: n }, (_, i) => {
    const v = el('span', '', '–');
    $('knobs').append(el('span', '', `${name} ${i + 1}`), v);
    return v;
  });
}

function render(s) {
  if (!active) return; // late event after Disconnect
  setStatus(s.status, s.error);
  $('device').textContent = s.deviceId ? `${s.deviceId} · protocol ${s.version}` : '';
  const p = s.panel;
  $('lcd').textContent = p.lcd.join('\n');
  p.meters.forEach((m, i) => {
    meters[i].segs.forEach((b, j) => b.classList.toggle('lit', j < m.segments));
    meters[i].label.textContent = m.label.join('\n').trim() || `${i + 1}`;
  });
  LIGHTS.forEach(([, key], r) => leds[r].forEach((e, i) => e.classList.toggle('lit', p[key][i])));
  for (const key in knobs) knobs[key].forEach((e, i) => { e.textContent = p[key][i] < 0 ? '–' : p[key][i]; });
  $('events').textContent = (s.events || []).map(e => `${e.time}  ${e.text}`).reverse().join('\n');
}

$('form').addEventListener('submit', async e => {
  e.preventDefault();
  $('go').disabled = true;
  try {
    if (active) {
      await window.go.main.App.Disconnect();
      setActive(false);
      setStatus('disconnected');
    } else {
      setActive(true);
      setStatus('connecting');
      await window.go.main.App.Connect($('addr').value);
    }
  } catch (err) {
    setActive(false);
    setStatus('disconnected', String(err));
  } finally {
    $('go').disabled = false;
  }
});

window.runtime.EventsOn('state', render);
window.go.main.App.SavedAddress().then(a => { $('addr').value = a; });
