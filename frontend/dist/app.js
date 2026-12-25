const $ = id => document.getElementById(id);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; };
const App = window.go.main.App;
const LABELS = { disconnected: 'Disconnected', connecting: 'Connecting…', connected: 'Connected', retrying: 'Connection lost, retrying…' };

function action(text, onClick, cls) {
  const b = el('button', cls, text);
  b.type = 'button';
  b.addEventListener('click', () => onClick(b));
  return b;
}

// Hang Up and Delete take two clicks within 3 seconds.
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

// codecPanel builds the panel of one codec in the stack.
function codecPanel(address) {
  const root = el('section', 'codec'), bar = el('div', 'codecbar');
  const status = el('span', 'status'), statusText = el('span');
  const name = el('b', 'name'), place = el('span', 'dim'), error = el('span', 'error');
  const controlLabel = el('label', 'controlLabel'), controlBox = el('input');
  const wrap = el('div', 'wrap'), unit = el('div', 'unit');
  const details = el('details'), detail = el('div', 'detail'), knobList = el('div', 'knobs'), events = el('pre', 'events');
  const history = el('pre', 'events history');
  error.setAttribute('role', 'alert');
  controlBox.type = 'checkbox';
  controlLabel.append(controlBox, 'Enable control');
  status.append(el('i'), statusText);
  const go = action('Connect', async () => {
    if (!active) connect(); else if (await sureToDisconnect([address])) disconnect();
  });
  const hide = action('✕', async () => {
    if (await sureToDisconnect([address])) setStacked(address, false);
  });
  hide.title = 'Disconnect and take off the window';
  hide.setAttribute('aria-label', hide.title);
  const calls = el('span', 'calls');
  bar.append(name, calls, place, status, go, controlLabel, error, hide);
  wrap.append(unit);
  wrap.tabIndex = -1; // so that clicking the panel lets you type on its keypad
  detail.append(knobList, history, events);
  details.append(el('summary', '', 'Levels, calls and codec messages'), detail);
  root.append(bar, wrap, details);

  let active = false, control = false;

  // A notice stays up for a few seconds, through display refreshes.
  let notice = '', noticeTimer;
  function notify(text) {
    notice = error.textContent = text;
    clearTimeout(noticeTimer);
    noticeTimer = setTimeout(() => { notice = ''; if (error.textContent === text) error.textContent = ''; }, 4000);
  }

  function setControl(on) {
    control = controlBox.checked = on;
    root.classList.toggle('control', on);
    unit.querySelectorAll('button').forEach(b => { b.disabled = !on; });
    if (on) return;
    holds.forEach(h => h.reset()); // the backend releases them
    if (armed && root.contains(armed)) disarm();
  }

  function setStatus(s, err) {
    status.className = `status ${s}`;
    statusText.textContent = LABELS[s];
    error.textContent = err || notice;
    wrap.classList.toggle('stale', s !== 'connected');
    if (s !== 'connected') {
      setControl(false);
      showHints();
    }
    controlBox.disabled = s !== 'connected';
  }

  // Calls in progress show as badges by the name.
  let lines = [], shown = '[]', alerts = '[]';
  function setLines(all) {
    lines = all.filter(l => l.active);
    const key = JSON.stringify(lines);
    if (key === shown) return;
    shown = key;
    calls.replaceChildren(...lines.map(l => el('span', `call ${l.ringing ? 'ringing' : l.poor ? 'poor' : l.state === 'Connected' ? 'up' : ''}`, `${l.name}: ${l.state}${l.bitrate ? ` · ${l.bitrate / 1000} kbps` : ''}${l.quality && ` · ${l.quality}`}`)));
    // Leave the banner alone when only the readings change, so that it can be clicked.
    const now = JSON.stringify(lines.map(l => [l.name, l.ringing, l.poor]));
    if (now === alerts) return;
    alerts = now;
    const bad = lines.filter(l => l.poor).map(l => l.name);
    const more = bad.some(n => !poorLines.includes(n));
    poorLines = bad;
    quiet = quiet.filter(n => bad.includes(n));
    updateRing();
    if (more) attention();
    if (more && $('ringSound').checked) tones([[0, 520], [.3, 520]]);
  }
  // Poor calls stay in the banner until they improve or end, or it's clicked.
  let poorLines = [], quiet = [];
  const poor = () => poorLines.filter(n => !quiet.includes(n));
  const dismissPoor = () => { quiet = poorLines; updateRing(); };

  // Dropped and failed calls stay in the banner until it's clicked.
  let drops = [];
  function setDrops(all) {
    const key = JSON.stringify(all);
    if (key === JSON.stringify(drops)) return;
    const more = all.some(d => !drops.some(x => x.name === d.name && x.time === d.time));
    drops = all;
    updateRing();
    if (more) attention();
    if (more && $('ringSound').checked) tones([[0, 440], [.3, 330], [.6, 440], [.9, 330]]);
  }
  const dropped = () => drops.map(d => `${d.name} at ${d.time}${d.reason ? `: ${d.reason}` : ''}`);
  const dropTitle = () => drops.every(d => d.failed) ? 'Call failed' : drops.some(d => d.failed) ? 'Call dropped or failed' : 'Call dropped';

  // The codec's buzzer, which the far end can sound to page us, stays until it's clicked.
  let buzz = { time: '' };
  function setBuzz(b) {
    if (b.time === buzz.time) return;
    buzz = b;
    updateRing();
    if (b.time) attention();
    if (b.time && $('ringSound').checked) tones([[0, 1047], [.3, 1047], [.6, 1047]]);
  }

  const inCall = () => lines.map(l => `${l.name}: ${l.state}`);
  const ringing = () => lines.filter(l => l.ringing).map(l => l.name);

  function setActive(on) {
    active = on;
    if (!on) {
      setLines([]);
      setDrops([]);
      setBuzz({ time: '' });
    }
    go.textContent = on ? 'Disconnect' : 'Connect';
    setStatus(on ? 'connecting' : 'disconnected');
  }

  async function connect() {
    if (active) return;
    setActive(true);
    try {
      await App.Connect(address);
    } catch (err) {
      setActive(false);
      notify(String(err));
    }
  }

  async function disconnect() {
    if (!active) return;
    setActive(false);
    go.disabled = true;
    try { await App.Disconnect(address); } finally { go.disabled = false; }
  }

  // Commands go one at a time, so they reach the codec in order.
  let queue = Promise.resolve();
  function send(call) {
    queue = queue.then(call).catch(err => notify(String(err)));
    return queue;
  }

  function press(key, b) {
    if (!control || (key === 'hangup' && !confirmed(b))) return;
    send(() => App.Press(address, key));
  }

  const holds = [];
  function holdButton(key, cls, title, latchAfter) {
    const b = el('button', cls);
    b.type = 'button';
    b.disabled = true;
    b.title = title;
    b.setAttribute('aria-label', title);
    b.dataset.key = key;
    holds.push(holdControl(b, latchAfter, {
      usable: () => control,
      hold: () => send(() => App.Hold(address, key)),
      release: () => send(() => App.Release(address, key)),
      press: () => press(key),
    }));
    return b;
  }
  // Typing presses the keypad of the panel last clicked.
  wrap.addEventListener('keydown', e => {
    const key = padKey(e);
    if (!key || !control) return;
    e.preventDefault();
    press(key);
    const b = unit.querySelector(`button[data-key="${key}"]`);
    b.classList.add('typed');
    setTimeout(() => b.classList.remove('typed'), 150);
  });

  const onBlur = () => holds.forEach(h => h.up());
  window.addEventListener('blur', onBlur);

  controlBox.addEventListener('change', async () => {
    const on = controlBox.checked;
    try {
      await App.SetControl(address, on);
      setControl(on);
    } catch (err) {
      setControl(false);
      notify(String(err));
    }
  });

  // The rack unit, laid out as in the original program. x, y, w and h are percentages.
  function put(e, x, y, w, h) {
    Object.assign(e.style, { left: `${x}%`, top: `${y}%` });
    if (w) Object.assign(e.style, { width: `${w}%`, height: `${h}%` });
    unit.append(e);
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
  const hold = (x, y, key, cls, title, latchAfter = Infinity) => put(holdButton(key, `key ${cls}`, title, latchAfter), x, y, 3.5, 17.5);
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
  text('Press\nto set\nlevels', 32.3, 89).style.color = '#fff';
  text('HOTKEYS', 60.4, 10);
  text('MENU SELECTOR', 69.1, 80);
  const brand = text('COMMANDER ', 46, 10);
  brand.classList.add('brand');
  brand.append(el('b', '', 'G3'));
  const device = text('', 69.1, 12);

  const lcd = put(el('pre'), 35.15, 25.37, 20.49, 45.15);
  lcd.className = 'lcd';
  const four = [0, 1, 2, 3];
  const meters = four.map(i => {
    const label = put(el('div', 'glass'), 13.95 + 4.35 * i, 15.4, 2.9, 19.5);
    const bar = put(el('div', 'bar'), 14.38 + 4.4 * i, 39.77, 1.78, 39);
    const segs = Array.from({ length: 10 }, (_, j) => bar.appendChild(el('b', j > 8 ? 'r' : j > 4 ? 'y' : '')));
    return { segs, label };
  });
  const talkback = hold(2.45, 12.75, 'talkback', 'yellow', 'Talkback (hold to talk)');
  hold(8.72, 80.6, 'ppm', 'black', 'PPM select (click on, click off)', 0);
  const lights = {
    on: four.map(i => hold(13.67 + 4.4 * i, 80.6, `input${i + 1}`, '', `Input ${i + 1} (click for on/off, hold to set its level)`, 2000)),
    hotkeys: four.map(i => { text(`H${i + 1}`, 63.4, 24.5 + 19.6 * i); return hold(58.72, 15.7 + 19.6 * i, `hot${i + 1}`, '', `Hotkey ${i + 1}`); }),
    softkeys: four.map(i => {
      const x = 35.9 + 5.07 * i;
      text(`${i + 1}`, x + 1.75, 77.6);
      const b = put(keyButton(`soft${i + 1}`, 'key'), x, 80.6, 3.5, 17.5);
      b.setAttribute('aria-label', `Softkey ${i + 1}`);
      return b;
    }),
  };
  const settings = {};
  function showKnob(key, v) {
    settings[key] = v;
    dials[key].classList.toggle('unknown', v < 0);
    dials[key].setAttribute('aria-valuenow', Math.max(v, 0));
    dials[key].firstChild.style.transform = `rotate(${v / 255 * 270 - 135}deg)`;
  }
  const dials = { balance: 42.4, volume: 77.71 };
  for (const key in dials) {
    const y = dials[key];
    dials[key] = put(el('div', 'knob unknown'), 2.45, y, 3.5, 17.5);
    dials[key].append(el('i'));
    dials[key].title = `Headphone ${key}: drag up or down`;
    dials[key].tabIndex = 0;
    dials[key].setAttribute('role', 'slider');
    dials[key].setAttribute('aria-label', `Headphone ${key}`);
    dials[key].setAttribute('aria-valuemin', 0);
    dials[key].setAttribute('aria-valuemax', 255);
    knobControl(dials[key], {
      now: () => settings[key] ?? -1,
      usable: () => control && settings[key] >= 0,
      show: v => showKnob(key, v),
      set: v => send(() => App.SetKnob(address, key, v)),
    });
  }

  // The menu selector: click its arrows, or roll the mouse wheel over it or the screen.
  const dial = put(el('div'), 65.28, 30.07, 7.65, 38.25);
  dial.className = 'dial';
  const dot = dial.appendChild(el('div', 'dot'));
  let turned = 0;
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
  wheelControl([dial, lcd], {
    usable: () => control,
    step: by => {
      turn(by);
      press(by > 0 ? 'wheel+' : 'wheel-');
    },
  });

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

  const knobs = {};
  for (const [key, name, n] of [['inputs', 'Input level', 4], ['volume', 'Headphone volume', 2], ['balance', 'Headphone balance', 2]]) {
    knobs[key] = Array.from({ length: n }, (_, i) => {
      const v = el('span', '', '–');
      knobList.append(el('span', '', `${name} ${i + 1}`), v);
      return v;
    });
  }

  // Hotkeys' mouse hints can be customized. Their lights mean nothing unless connected.
  let hints = [];
  function showHints(lit) {
    lights.hotkeys.forEach((b, i) => {
      const hint = lit && hints[i]?.[lit[i] ? 'lit' : 'unlit'];
      const title = `Hotkey ${i + 1}${hint ? `: ${hint}` : ''}`;
      if (b.title === title) return;
      b.title = title;
      b.setAttribute('aria-label', title);
    });
  }

  // hotkeysLit returns which hotkeys are lit. The codec doesn't say which already are
  // when we connect, so those set to light during calls go by the lines too.
  function hotkeysLit(s) {
    const call = (s.lines || []).some(l => l.state === 'Connected');
    return s.panel.hotkeys.map((on, i) => on || (call && !!hints[i]?.calls));
  }

  let last;
  function render(s) {
    if (!active) return; // late event after Disconnect
    last = s;
    setStatus(s.status, s.error);
    if (s.control !== control) setControl(s.control);
    setLines(s.status === 'connected' ? s.lines || [] : []);
    setDrops(s.drops || []);
    setBuzz(s.buzz);
    device.textContent = s.deviceId;
    device.title = `Protocol ${s.version}`;
    const p = s.panel;
    lcd.textContent = p.lcd.join('\n');
    p.meters.forEach((m, i) => {
      meters[i].segs.forEach((b, j) => b.classList.toggle('lit', j < m.segments));
      meters[i].label.textContent = m.label.join('\n').trim() || `${i + 1}`;
    });
    talkback.classList.toggle('lit', p.cue[0]);
    const lit = { ...p, hotkeys: hotkeysLit(s) };
    for (const key in lights) lights[key].forEach((e, i) => e.classList.toggle('lit', lit[key][i]));
    if (s.status === 'connected') showHints(lit.hotkeys);
    for (const key in dials) if (!dials[key].busy() || p[key][0] < 0) showKnob(key, p[key][0]);
    for (const key in knobs) knobs[key].forEach((e, i) => { e.textContent = p[key][i] < 0 ? '–' : p[key][i]; });
    renderEvents();
  }
  function renderEvents() {
    if (!details.open || !last) return;
    events.textContent = (last.events || []).map(e => `${e.time}  ${e.text}`).reverse().join('\n');
    const calls = (last.calls || []).map(callText).reverse();
    history.textContent = calls.length ? calls.join('\n') : 'No calls since connecting.';
  }
  details.addEventListener('toggle', renderEvents);

  function setEntry(e) {
    hints = e.hotkeys || [];
    if (last) render(last);
    name.textContent = e.name;
    place.textContent = [e.name === e.address ? '' : e.address, e.udp && 'UDP', e.location].filter(Boolean).join(' · ');
    place.title = [e.contact, e.notes].filter(Boolean).join('\n');
  }

  setStatus('disconnected');
  const remove = () => {
    window.removeEventListener('blur', onBlur);
    setActive(false);
    root.remove();
  };
  return { root, render, connect, disconnect, remove, setEntry, inCall, dropped, dropTitle, ringing, poor, dismissPoor, buzz: () => buzz, name: () => name.textContent };
}

// callText describes a call in the history.
function callText(c) {
  const parts = [c.start, c.name, c.incoming ? 'in ' : 'out'];
  if (c.length) parts.push(c.length);
  if (c.bitrate) parts.push(`${c.bitrate / 1000} kbps`);
  parts.push((c.outcome || 'up now') + (c.reason ? `: ${c.reason}` : ''));
  return parts.join('  ');
}

// The stack of codecs, and the phonebook they're chosen from.
const panels = new Map();
let book = { entries: [], stack: [] };

// Incoming, dropped and poor calls, and the buzzer, show in a banner, and sound unless that's turned off.
// New ones flash the taskbar button if the window isn't in front.
let audio, starting = false, ringTimer, wasRinging = false;
const attention = () => App.Attention().catch(() => {});
const beep = () => tones([[0, 880], [.25, 660]]);
function tones(list) {
  audio ||= new AudioContext();
  if (audio.state !== 'running') {
    // Until it starts, sounds would pile up and then all play at once.
    if (starting) return;
    starting = true;
    const asked = Date.now();
    audio.resume().catch(() => {}).then(() => {
      starting = false;
      if (audio.state === 'running' && Date.now() - asked < 1000) tones(list);
    });
    return;
  }
  list.forEach(([at, hz]) => {
    const o = audio.createOscillator(), g = audio.createGain(), t = audio.currentTime + at;
    o.frequency.value = hz;
    g.gain.setValueAtTime(.0001, t);
    g.gain.exponentialRampToValueAtTime(.25, t + .02);
    g.gain.exponentialRampToValueAtTime(.0001, t + .24);
    o.connect(g).connect(audio.destination);
    o.start(t);
    o.stop(t + .25);
  });
}
function updateRing() {
  const who = [...panels.values()].filter(p => p.ringing().length);
  const lost = [...panels].filter(([, p]) => p.dropped().length);
  const weak = [...panels.values()].filter(p => p.poor().length);
  const buzzes = [...panels].filter(([, p]) => p.buzz().time);
  $('incoming').hidden = who.length + lost.length + weak.length + buzzes.length === 0;
  $('incoming').replaceChildren(...who.map(p => action(`Incoming call: ${p.name()} (${p.ringing().join(', ')})`,
    () => p.root.scrollIntoView({ block: 'center' }))), ...lost.map(([address, p]) => {
    const b = action(`${p.dropTitle()}: ${p.name()} (${p.dropped().join('; ')}) ✕`, () => {
      p.root.scrollIntoView({ block: 'center' });
      App.DismissDrops(address);
    }, 'dropped');
    b.title = 'Dismiss';
    return b;
  }), ...buzzes.map(([address, p]) => {
    const b = action(`${p.buzz().inCall ? 'Page from the far end' : 'Codec buzzer'}: ${p.name()} at ${p.buzz().time} ✕`, () => {
      p.root.scrollIntoView({ block: 'center' });
      App.DismissBuzz(address);
    }, 'dropped');
    b.title = 'Dismiss';
    return b;
  }), ...weak.map(p => {
    const b = action(`Poor call quality: ${p.name()} (${p.poor().join(', ')}) ✕`, () => {
      p.root.scrollIntoView({ block: 'center' });
      p.dismissPoor();
    }, 'dropped');
    b.title = 'Dismiss';
    return b;
  }));
  if (who.length > 0 && !wasRinging) attention();
  wasRinging = who.length > 0;
  const on = who.length > 0 && $('ringSound').checked;
  if (on && !ringTimer) {
    beep();
    ringTimer = setInterval(beep, 2000);
  } else if (!on) {
    clearInterval(ringTimer);
    ringTimer = null;
  }
}
$('ringSound').checked = localStorage.getItem('ringSound') !== 'off';
$('ringSound').addEventListener('change', () => {
  localStorage.setItem('ringSound', $('ringSound').checked ? 'on' : 'off');
  updateRing();
});

// sureToDisconnect asks first if any of the codecs is in a call.
function sureToDisconnect(addresses) {
  const busy = addresses.map(a => panels.get(a)).filter(p => p?.inCall().length);
  if (!busy.length) return true;
  $('sureList').replaceChildren(...busy.map(p => el('li', '', `${p.name()} (${p.inCall().join(', ')})`)));
  $('sure').returnValue = '';
  $('sure').showModal();
  return new Promise(done => {
    $('sure').addEventListener('close', () => done($('sure').returnValue === 'yes'), { once: true });
  });
}

// fitWindow makes the window just tall enough for the codecs, if the screen is.
async function fitWindow(center) {
  const rt = window.runtime, root = document.documentElement;
  if (!panels.size || await rt.WindowIsMaximised()) return;
  const size = await rt.WindowGetSize();
  root.style.overflow = 'hidden'; // a scroll bar would narrow the codecs
  const height = Math.ceil(document.body.getBoundingClientRect().height) + 1 + size.h - window.innerHeight;
  root.style.overflow = '';
  const fitted = Math.min(height, screen.availHeight);
  rt.WindowSetSize(size.w, fitted);
  if (!center && window.screenY + fitted <= (screen.availTop || 0) + screen.availHeight) return;
  await new Promise(r => setTimeout(r, 100)); // let it resize
  rt.WindowCenter();
}

async function refresh() {
  const before = panels.size;
  try {
    book = await App.Phonebook();
  } catch (err) {
    $('bookError').textContent = String(err);
    $('phonebook').open || $('phonebook').showModal();
    return;
  }
  const entries = new Map((book.entries || []).map(e => [e.address, e]));
  const stack = (book.stack || []).filter(a => entries.has(a));
  for (const [address, p] of panels) {
    if (stack.includes(address)) continue;
    if (armed && p.root.contains(armed)) disarm();
    p.remove();
    panels.delete(address);
  }
  stack.forEach((address, i) => {
    let p = panels.get(address);
    if (!p) panels.set(address, p = codecPanel(address));
    if ($('stack').children[i] !== p.root) $('stack').insertBefore(p.root, $('stack').children[i] || null);
    p.setEntry(entries.get(address));
  });
  $('empty').hidden = stack.length > 0;
  $('connectAll').hidden = $('disconnectAll').hidden = stack.length < 2;
  if (stack.length !== before) fitWindow(!before);

  disarm();
  $('entries').replaceChildren(...[...entries.values()].map(e => {
    const row = el('tr'), buttons = el('td', 'buttons');
    const shown = stack.includes(e.address);
    const open = action(shown ? 'Added' : 'Add', () => setStacked(e.address, true));
    open.disabled = shown;
    open.title = 'Add to the window and connect';
    buttons.append(open, action('Edit', () => editEntry(e)), action('Delete', async b => {
      if (confirmed(b) && await sureToDisconnect([e.address]) && await change(() => App.DeleteEntry(e.address)) && editing === e.address) editEntry();
    }));
    row.append(...[e.name, e.address + (e.udp ? ' (UDP)' : ''), e.location, e.contact, e.notes].map(t => el('td', '', t)), buttons);
    return row;
  }));
}

// change edits the phonebook and shows the result, reporting whether it worked.
async function change(call) {
  let ok = true;
  $('bookError').textContent = '';
  try {
    await call();
  } catch (err) {
    ok = false;
    $('bookError').textContent = String(err);
    if (!$('phonebook').open) $('phonebook').showModal();
  }
  await refresh();
  return ok;
}

async function setStacked(address, on) {
  if (await change(() => App.SetStacked(address, on)) && on) {
    panels.get(address).root.scrollIntoView({ block: 'nearest' });
    panels.get(address).connect();
  }
}

const FIELDS = ['name', 'address', 'location', 'contact', 'notes'];
const hintInputs = [1, 2, 3, 4].map(n => {
  const lit = el('input'), unlit = el('input'), calls = el('input');
  calls.type = 'checkbox';
  calls.setAttribute('aria-label', `Hotkey ${n} lights during calls`);
  lit.setAttribute('aria-label', `Hotkey ${n} hint when lit`);
  unlit.setAttribute('aria-label', `Hotkey ${n} hint when not lit`);
  $('hints').append(el('span', '', `H${n}`), lit, unlit, calls);
  return { lit, unlit, calls };
});
let editing = '';
function editEntry(e) {
  editing = e ? e.address : '';
  for (const f of FIELDS) $('entry').elements[`f_${f}`].value = e ? e[f] : '';
  hintInputs.forEach((h, i) => {
    const key = e?.hotkeys?.[i];
    h.lit.value = key?.lit || '';
    h.unlit.value = key?.unlit || '';
    h.calls.checked = !!key?.calls;
  });
  $('entry').elements.f_udp.value = e?.udp ? 'udp' : 'tcp';
  $('entryTitle').textContent = e ? `Edit ${e.name}` : 'New codec';
  $('save').textContent = e ? 'Save' : 'Save and add';
  $('cancel').hidden = !e;
  $('bookError').textContent = '';
  $('entry').elements.f_name.focus();
}

$('entry').addEventListener('submit', async ev => {
  ev.preventDefault();
  const old = editing, e = {};
  for (const f of FIELDS) e[f] = $('entry').elements[`f_${f}`].value.trim();
  e.hotkeys = hintInputs.map(h => ({ lit: h.lit.value.trim(), unlit: h.unlit.value.trim(), calls: h.calls.checked }));
  e.udp = $('entry').elements.f_udp.value === 'udp';
  const had = new Set((book.entries || []).map(x => x.address));
  if (!await change(() => App.SaveEntry(old, e))) return;
  editEntry();
  const added = (book.entries || []).find(x => !had.has(x.address));
  if (!old && added) setStacked(added.address, true);
});
$('cancel').addEventListener('click', () => editEntry());
$('openBook').addEventListener('click', () => { editEntry(); $('phonebook').showModal(); });
$('test').addEventListener('click', async () => {
  const address = $('entry').elements.f_address.value;
  $('test').disabled = true;
  $('bookError').textContent = 'Testing…';
  try {
    $('bookError').textContent = `Found a ${await App.Test(address, $('entry').elements.f_udp.value === 'udp')}.`;
  } catch (err) {
    $('bookError').textContent = String(err);
  } finally {
    $('test').disabled = false;
  }
});
for (const [id, call] of [['import', () => App.Import()], ['export', () => App.Export()]]) {
  $(id).addEventListener('click', async () => {
    let msg = '';
    await change(async () => { msg = await call(); });
    if (msg) $('bookError').textContent = msg;
  });
}
function settingsResult(text) {
  $('settingsResult').textContent = text;
  $('settingsResult').hidden = !text;
}
$('exportSettings').addEventListener('click', async () => {
  try {
    settingsResult(await App.ExportSettings($('ringSound').checked));
  } catch (err) {
    settingsResult(String(err));
  }
});
$('importSettings').addEventListener('click', async () => {
  try {
    const s = await App.ImportSettings();
    if (!s) return;
    localStorage.setItem('ringSound', s.alertSounds ? 'on' : 'off');
    location.reload();
  } catch (err) {
    settingsResult(String(err));
  }
});
$('openLogs').addEventListener('click', () => App.OpenLogs());
$('connectAll').addEventListener('click', () => panels.forEach(p => p.connect()));
$('disconnectAll').addEventListener('click', async () => {
  if (await sureToDisconnect([...panels.keys()])) panels.forEach(p => p.disconnect());
});
$('openAbout').addEventListener('click', async () => {
  $('version').textContent = await App.Version();
  $('settingsResult').hidden = true;
  $('about').showModal();
});
$('openHelp').addEventListener('click', () => $('help').showModal());
$('closeHelp').addEventListener('click', () => $('help').close());
$('closeAbout').addEventListener('click', () => $('about').close());
$('closeBook').addEventListener('click', () => $('phonebook').close());

window.runtime.EventsOn('state', (address, s) => panels.get(address)?.render(s));
// Carry on with the codecs that were connected when the app last closed.
refresh().then(() => (book.connected || []).forEach(a => panels.get(a)?.connect()));
