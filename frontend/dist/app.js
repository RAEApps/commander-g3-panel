const $ = id => document.getElementById(id);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; };
const LABELS = { disconnected: 'Disconnected', connecting: 'Connecting…', connected: 'Connected', retrying: 'Connection lost, retrying…' };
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
  document.querySelectorAll('#unit button').forEach(b => { b.disabled = !on; });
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

// The rack unit, laid out as in the original program. x, y, w and h are percentages.
function put(e, x, y, w, h) {
  Object.assign(e.style, { left: `${x}%`, top: `${y}%` });
  if (w) Object.assign(e.style, { width: `${w}%`, height: `${h}%` });
  $('unit').append(e);
  return e;
}
function keyButton(key, cls, text) {
  const b = el('button', cls, text);
  b.type = 'button';
  b.disabled = true;
  b.dataset.key = key;
  b.addEventListener('click', () => press(key, b));
  return b;
}
// light is a button the original had that we only show the state of.
function light(x, y, cls, title) {
  const e = put(el('span', `key ${cls}`), x, y, 3.5, 17.5);
  e.title = `${title} (display only)`;
  return e;
}
const text = (t, x, y) => put(el('span', 'text', t), x, y);

put(el('div', 'plate'), .6, 2, 7.3, 96);
put(el('div', 'disc'), 75, -32, 36, 180);
put(el('div', 'bezel'), 12.8, 11.5, 18.1, 27);
put(el('div', 'bezel'), 34, 18.5, 22.8, 56);
put(el('div', 'shelf'), 12.5, 79.5, 21.6, 20);
text('TALKBACK', 4.2, 8);
text('HEADPHONE', 4.2, 36);
text('SEND   RTRN', 4.2, 63);
text('VOLUME', 4.2, 71);
text('INPUT / OUTPUT CONTROL', 22, 7);
text('PPM\nSELECT', 10.4, 73);
text('Inputs\non', 32.3, 89).style.color = '#fff';
text('HOTKEYS', 60.4, 10);
text('MENU SELECTOR', 69.1, 80);
const brand = text('COMMANDER ', 46, 10);
brand.classList.add('brand');
brand.append(el('b', '', 'G3'));
const device = text('', 69.1, 12);

const lcd = put(el('pre'), 35.15, 25.37, 20.49, 45.15);
lcd.id = 'lcd';
const four = [0, 1, 2, 3];
const meters = four.map(i => {
  const label = put(el('div', 'glass'), 13.95 + 4.35 * i, 15.4, 2.9, 19.5);
  const bar = put(el('div', 'bar'), 14.38 + 4.4 * i, 39.77, 1.78, 39);
  const segs = Array.from({ length: 10 }, (_, j) => bar.appendChild(el('b', j > 8 ? 'r' : j > 4 ? 'y' : '')));
  return { segs, label };
});
const talkback = light(2.45, 12.75, 'yellow', 'Talkback');
light(8.72, 80.6, 'black', 'PPM select');
const lights = {
  on: four.map(i => light(13.67 + 4.4 * i, 80.6, '', `Input ${i + 1} on`)),
  hotkeys: four.map(i => { text(`H${i + 1}`, 63.4, 24.5 + 19.6 * i); return light(58.72, 15.7 + 19.6 * i, '', `Hotkey ${i + 1}`); }),
  softkeys: four.map(i => {
    const x = 35.9 + 5.07 * i;
    text(`${i + 1}`, x + 1.75, 77.6);
    const b = put(keyButton(`soft${i + 1}`, 'key'), x, 80.6, 3.5, 17.5);
    b.setAttribute('aria-label', `Softkey ${i + 1}`);
    return b;
  }),
};
const dials = { balance: 42.4, volume: 77.71 };
for (const key in dials) {
  const y = dials[key];
  dials[key] = put(el('div', 'knob unknown'), 2.45, y, 3.5, 17.5);
  dials[key].append(el('i'));
  dials[key].title = `Headphone ${key} (display only)`;
}

// The menu selector: click its arrows or roll the mouse wheel over it.
const dial = put(el('div'), 65.28, 30.07, 7.65, 38.25);
dial.id = 'dial';
const dot = dial.appendChild(el('div', 'dot'));
let turned = 0, lastTurn = 0;
function turn(by) {
  turned += by;
  dot.style.transform = `rotate(${turned * 18}deg)`;
}
for (const [key, t, left, name, by] of [['wheel-', '◀', '0', 'Turn selector left', -1], ['wheel+', '▶', '77%', 'Turn selector right', 1]]) {
  const b = keyButton(key, '', t);
  Object.assign(b.style, { left, top: '25%', width: '23%', height: '50%' });
  b.setAttribute('aria-label', name);
  b.title = name;
  b.addEventListener('click', () => turn(by));
  dial.append(b);
}
dial.append(keyButton('wheel', 'select', 'Select'));
dial.addEventListener('wheel', e => {
  e.preventDefault();
  // The codec takes one command at a time, so ignore notches that come too fast.
  if (!control || !e.deltaY || Date.now() - lastTurn < 250) return;
  lastTurn = Date.now();
  const up = e.deltaY > 0;
  turn(up ? 1 : -1);
  press(up ? 'wheel+' : 'wheel-');
}, { passive: false });

[
  ['enter', 'ENTER DIAL', 'clear', 'CLEAR', '1', '2', '3'],
  ['answer', 'ANSWER', 'hangup', 'HANG UP', '4', '5', '6'],
  ['f1', 'F1', 'memory', 'MEMORY', '7', '8', '9'],
  ['f2', 'F2', 'store', 'STORE', '*', '0', '#'],
].forEach(([k1, t1, k2, t2, ...digits], i) => {
  const y = 15.6 + 17.02 * i;
  put(keyButton(k1, 'pad', t1), 79.1, y, 5, 15.6);
  put(keyButton(k2, 'pad', t2), 85.1, y, 5, 15.6);
  digits.forEach((d, j) => put(keyButton(d, 'pad', d), 91.1 + 2.9 * j, y, 2.2, 15.6));
});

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

const knobs = {};
for (const [key, name, n] of [['inputs', 'Input level', 4], ['volume', 'Headphone volume', 2], ['balance', 'Headphone balance', 2]]) {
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
  device.textContent = s.deviceId;
  device.title = `Protocol ${s.version}`;
  renderLines(s.lines || []);
  const p = s.panel;
  lcd.textContent = p.lcd.join('\n');
  p.meters.forEach((m, i) => {
    meters[i].segs.forEach((b, j) => b.classList.toggle('lit', j < m.segments));
    meters[i].label.textContent = m.label.join('\n').trim() || `${i + 1}`;
  });
  talkback.classList.toggle('lit', p.cue[0]);
  for (const key in lights) lights[key].forEach((e, i) => e.classList.toggle('lit', p[key][i]));
  for (const key in dials) {
    const v = p[key][0];
    dials[key].classList.toggle('unknown', v < 0);
    dials[key].firstChild.style.transform = `rotate(${v / 255 * 270 - 135}deg)`;
  }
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
