const $ = id => document.getElementById(id);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; };
const LABELS = { disconnected: 'Disconnected', connecting: 'Connecting…', connected: 'Connected', retrying: 'Connection lost, retrying…' };
const LIGHTS = [['Input on', 'on'], ['Cue', 'cue'], ['Hotkeys', 'hotkeys'], ['Softkeys', 'softkeys']];
let active = false;

// A notice stays up for a few seconds, through display refreshes.
let notice = '', noticeTimer;
function notify(text) {
  notice = $('error').textContent = text;
  clearTimeout(noticeTimer);
  noticeTimer = setTimeout(() => { notice = ''; }, 4000);
}

function setStatus(status, error) {
  $('status').className = status;
  $('statusText').textContent = LABELS[status];
  $('error').textContent = error || notice;
  $('panel').classList.toggle('stale', status !== 'connected');
  if (status !== 'connected') setControl(false);
  $('control').disabled = status !== 'connected';
}

let control = false;
function setControl(on) {
  control = on;
  $('control').checked = on;
  document.body.classList.toggle('control', on);
  document.querySelectorAll('#softkeys button, #wheel button, #keypad button').forEach(b => { b.disabled = !on; });
  if (!on) {
    disarm();
    document.querySelectorAll('#lines button').forEach(b => { b.disabled = true; });
  }
}

// Dialling and hanging up take two clicks, within 3 seconds, on the same button.
let armed, armTimer;
function disarm() {
  clearTimeout(armTimer);
  if (armed) { armed.classList.remove('arm'); armed.textContent = armed.dataset.text; }
  armed = null;
}
function confirmed(b) {
  if (armed === b) { disarm(); return true; }
  disarm();
  armed = b;
  b.dataset.text = b.textContent;
  b.textContent = 'Confirm?';
  b.classList.add('arm');
  armTimer = setTimeout(disarm, 3000);
  return false;
}

async function attempt(call) {
  try {
    await call();
  } catch (err) {
    notify(String(err));
  }
}

function press(key, b) {
  if (control && (key !== 'hangup' || confirmed(b))) attempt(() => window.go.main.App.Press(key));
}

let lineRows = [], lineNames = '';
function renderLines(lines) {
  const names = lines.map(l => l.name).join();
  if (names !== lineNames) {
    lineNames = names;
    disarm();
    $('lines').replaceChildren();
    lineRows = lines.map(l => {
      const row = { state: el('span', 'state'), number: el('input'), dial: el('button', '', 'Dial'), hang: el('button', 'hang', 'Hang up') };
      row.number.value = l.number;
      row.number.placeholder = l.name.startsWith('IP') ? 'IP address' : 'Phone number';
      row.number.setAttribute('aria-label', `${l.name} number`);
      row.number.addEventListener('input', () => { row.edited = true; disarm(); });
      row.dial.type = row.hang.type = 'button';
      row.dial.addEventListener('click', () => {
        if (confirmed(row.dial)) attempt(() => window.go.main.App.Dial(l.name, row.number.value));
      });
      row.hang.addEventListener('click', () => {
        if (confirmed(row.hang)) attempt(() => window.go.main.App.HangUp(l.name));
      });
      $('lines').append(el('b', '', l.name), row.state, row.number, row.dial, row.hang);
      return row;
    });
  }
  lines.forEach((l, i) => {
    const row = lineRows[i];
    row.state.textContent = l.state;
    row.state.className = 'state' + (l.state === 'Connected' ? ' up' : l.canHang ? ' busy' : '');
    if (!row.edited && l.number && row.number.value !== l.number && armed !== row.dial) row.number.value = l.number;
    for (const [b, ok] of [[row.dial, l.canDial], [row.hang, l.canHang]]) {
      b.disabled = !control || !ok;
      if (b.disabled && armed === b) disarm();
    }
  });
}

function addKeys(id, keys) {
  for (const [key, text] of keys) {
    const b = el('button', key === 'hangup' ? 'hang' : '', text);
    b.type = 'button';
    b.disabled = true;
    b.dataset.key = key;
    b.addEventListener('click', () => press(key, b));
    $(id).append(b);
  }
}
addKeys('softkeys', [1, 2, 3, 4].map(n => [`soft${n}`, `Soft ${n}`]));
addKeys('wheel', [['wheel-', '◀ Wheel'], ['wheel', 'Push'], ['wheel+', 'Wheel ▶']]);
addKeys('keypad', [
  ['1', '1'], ['2', '2'], ['3', '3'], ['answer', 'Answer'], ['hangup', 'Hang up'],
  ['4', '4'], ['5', '5'], ['6', '6'], ['f1', 'F1'], ['memory', 'Memory'],
  ['7', '7'], ['8', '8'], ['9', '9'], ['f2', 'F2'], ['store', 'Store'],
  ['*', '*'], ['0', '0'], ['#', '#'], ['clear', 'Clear'], ['enter', 'Enter/Dial'],
]);

$('control').addEventListener('change', async e => {
  const on = e.target.checked;
  try {
    await window.go.main.App.SetControl(on);
    setControl(on);
  } catch (err) {
    setControl(false);
    notify(String(err));
  }
});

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
  if (s.control !== control) setControl(s.control);
  $('device').textContent = s.deviceId ? `${s.deviceId} · protocol ${s.version}` : '';
  renderLines(s.lines || []);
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
