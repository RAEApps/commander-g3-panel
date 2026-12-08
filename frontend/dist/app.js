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

let lastScroll = 0;
window.addEventListener('scroll', () => { lastScroll = Date.now(); });

// codecPanel builds the panel of one codec in the stack.
function codecPanel(address) {
  const root = el('section', 'codec'), bar = el('div', 'codecbar');
  const status = el('span', 'status'), statusText = el('span');
  const name = el('b', 'name'), place = el('span', 'dim'), error = el('span', 'error');
  const controlLabel = el('label', 'controlLabel'), controlBox = el('input');
  const wrap = el('div', 'wrap'), unit = el('div', 'unit');
  const details = el('details'), detail = el('div', 'detail'), knobList = el('div', 'knobs'), events = el('pre', 'events');
  error.setAttribute('role', 'alert');
  controlBox.type = 'checkbox';
  controlLabel.append(controlBox, 'Enable control');
  status.append(el('i'), statusText);
  const go = action('Connect', () => (active ? disconnect() : connect()));
  const hide = action('✕', () => setStacked(address, false));
  hide.title = 'Disconnect and take off the window';
  hide.setAttribute('aria-label', hide.title);
  bar.append(name, place, status, go, controlLabel, error, hide);
  wrap.append(unit);
  detail.append(knobList, events);
  details.append(el('summary', '', 'Levels and codec messages'), detail);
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
    if (!on && armed && root.contains(armed)) disarm();
  }

  function setStatus(s, err) {
    status.className = `status ${s}`;
    statusText.textContent = LABELS[s];
    error.textContent = err || notice;
    wrap.classList.toggle('stale', s !== 'connected');
    if (s !== 'connected') setControl(false);
    controlBox.disabled = s !== 'connected';
  }

  function setActive(on) {
    active = on;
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
    setActive(false);
    go.disabled = true;
    try { await App.Disconnect(address); } finally { go.disabled = false; }
  }

  async function press(key, b) {
    if (!control || (key === 'hangup' && !confirmed(b))) return;
    try {
      await App.Press(address, key);
    } catch (err) {
      notify(String(err));
    }
  }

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
  lcd.className = 'lcd';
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
  dial.className = 'dial';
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
    // Scrolling the stack past a selector mustn't turn it.
    if (!control || !e.deltaY || Date.now() - lastScroll < 500) return;
    e.preventDefault();
    // The codec takes one command at a time, so ignore notches that come too fast.
    if (Date.now() - lastTurn < 250) return;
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

  const knobs = {};
  for (const [key, name, n] of [['inputs', 'Input level', 4], ['volume', 'Headphone volume', 2], ['balance', 'Headphone balance', 2]]) {
    knobs[key] = Array.from({ length: n }, (_, i) => {
      const v = el('span', '', '–');
      knobList.append(el('span', '', `${name} ${i + 1}`), v);
      return v;
    });
  }

  let last;
  function render(s) {
    if (!active) return; // late event after Disconnect
    last = s;
    setStatus(s.status, s.error);
    if (s.control !== control) setControl(s.control);
    device.textContent = s.deviceId;
    device.title = `Protocol ${s.version}`;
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
    renderEvents();
  }
  function renderEvents() {
    if (details.open && last) events.textContent = (last.events || []).map(e => `${e.time}  ${e.text}`).reverse().join('\n');
  }
  details.addEventListener('toggle', renderEvents);

  function setEntry(e) {
    name.textContent = e.name;
    place.textContent = [e.name === e.address ? '' : e.address, e.location].filter(Boolean).join(' · ');
    place.title = [e.contact, e.notes].filter(Boolean).join('\n');
  }

  setStatus('disconnected');
  return { root, render, connect, setEntry };
}

// The stack of codecs, and the phonebook they're chosen from.
const panels = new Map();
let book = { entries: [], stack: [] };

async function refresh() {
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
    p.root.remove();
    panels.delete(address);
  }
  stack.forEach((address, i) => {
    let p = panels.get(address);
    if (!p) panels.set(address, p = codecPanel(address));
    if ($('stack').children[i] !== p.root) $('stack').insertBefore(p.root, $('stack').children[i] || null);
    p.setEntry(entries.get(address));
  });
  $('empty').hidden = stack.length > 0;

  disarm();
  $('entries').replaceChildren(...[...entries.values()].map(e => {
    const row = el('tr'), buttons = el('td', 'buttons');
    const shown = stack.includes(e.address);
    const open = action(shown ? 'Added' : 'Add', () => setStacked(e.address, true));
    open.disabled = shown;
    open.title = 'Add to the window and connect';
    buttons.append(open, action('Edit', () => editEntry(e)), action('Delete', async b => {
      if (confirmed(b) && await change(() => App.DeleteEntry(e.address)) && editing === e.address) editEntry();
    }));
    row.append(...[e.name, e.address, e.location, e.contact, e.notes].map(t => el('td', '', t)), buttons);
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
let editing = '';
function editEntry(e) {
  editing = e ? e.address : '';
  for (const f of FIELDS) $('entry').elements[`f_${f}`].value = e ? e[f] : '';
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
  const had = new Set((book.entries || []).map(x => x.address));
  if (!await change(() => App.SaveEntry(old, e))) return;
  editEntry();
  const added = (book.entries || []).find(x => !had.has(x.address));
  if (!old && added) setStacked(added.address, true);
});
$('cancel').addEventListener('click', () => editEntry());
$('openBook').addEventListener('click', () => { editEntry(); $('phonebook').showModal(); });
$('closeBook').addEventListener('click', () => $('phonebook').close());

window.runtime.EventsOn('state', (address, s) => panels.get(address)?.render(s));
refresh();
