// Run with: node --test frontend/controls.test.js
const { test, beforeEach } = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');

const source = fs.readFileSync(path.join(__dirname, 'dist', 'controls.js'), 'utf8');
let page, controls;
function element() {
  const e = new EventTarget();
  e.classes = new Set();
  e.classList = { toggle: (c, on) => on ? e.classes.add(c) : e.classes.delete(c) };
  e.setPointerCapture = () => {};
  return e;
}
const fire = (e, type, props = {}) => e.dispatchEvent(Object.assign(new Event(type, { cancelable: true }), props));

beforeEach(t => {
  t.mock.timers.enable({ apis: ['Date', 'setTimeout', 'setInterval'], now: 1e6 });
  page = new EventTarget();
  controls = new Function('window', `${source}; return { holdControl, knobControl, wheelControl, padKey };`)(page);
});

function button(latchAfter) {
  const b = element(), log = [];
  const state = { usable: true };
  const h = controls.holdControl(b, latchAfter, {
    usable: () => state.usable, hold: () => log.push('hold'), release: () => log.push('release'), press: () => log.push('press'),
  });
  return { b, log, state, h };
}

test('a button is down only while the mouse is', t => {
  const { b, log } = button(Infinity);
  fire(b, 'pointerdown', { button: 0 });
  assert.deepEqual(log, ['hold']);
  assert(b.classes.has('held'));
  t.mock.timers.tick(60000);
  fire(b, 'pointerup');
  fire(b, 'lostpointercapture');
  assert.deepEqual(log, ['hold', 'release']);
  assert(!b.classes.has('held'));
});

test('losing the mouse or the window releases a button', () => {
  for (const lose of [x => fire(x.b, 'pointercancel'), x => fire(x.b, 'lostpointercapture'), x => x.h.up()]) {
    const x = button(0);
    fire(x.b, 'pointerdown', { button: 0 });
    lose(x);
    assert.deepEqual(x.log, ['hold', 'release']);
  }
});

test('a button held long enough latches until clicked', t => {
  const { b, log } = button(2000);
  fire(b, 'pointerdown', { button: 0 });
  t.mock.timers.tick(2000);
  fire(b, 'pointerup');
  assert.deepEqual(log, ['hold']);
  fire(b, 'pointerdown', { button: 0 });
  fire(b, 'pointerup');
  assert.deepEqual(log, ['hold', 'release']);
});

test('buttons do nothing without control, or for other mouse buttons', () => {
  const { b, log, state } = button(0);
  fire(b, 'pointerdown', { button: 2 });
  state.usable = false;
  fire(b, 'pointerdown', { button: 0 });
  fire(b, 'click', { detail: 0 });
  assert.deepEqual(log, []);
});

test('turning control off forgets a held button', () => {
  const { b, log, h } = button(0);
  fire(b, 'pointerdown', { button: 0 });
  h.reset();
  fire(b, 'pointerup');
  assert.deepEqual(log, ['hold']); // the backend releases it
  assert(!b.classes.has('held'));
});

test('the keyboard presses buttons, and latches those that click on and off', () => {
  const plain = button(Infinity), latching = button(0);
  fire(plain.b, 'click', { detail: 0 });
  assert.deepEqual(plain.log, ['press']);
  fire(latching.b, 'click', { detail: 0 });
  fire(latching.b, 'click', { detail: 0 });
  assert.deepEqual(latching.log, ['hold', 'release']);
  fire(plain.b, 'click', { detail: 1 }); // the mouse
  assert.deepEqual(plain.log, ['press']);
});

function selector() {
  const e = element(), steps = [], state = { usable: true };
  controls.wheelControl([e], { usable: () => state.usable, step: by => steps.push(by) });
  return { e, steps, state };
}
const roll = (e, deltaY) => fire(e, 'wheel', { deltaY, deltaMode: 0, ctrlKey: false });

test('the selector turns a notch at a time, and no more than five', t => {
  const { e, steps } = selector();
  for (let i = 0; i < 20; i++) roll(e, 100);
  assert.deepEqual(steps, [1]);
  t.mock.timers.tick(5000);
  assert(steps.length <= 6, `${steps.length}`);
});

test('the selector stops when the mouse leaves or control goes off', t => {
  for (const stop of [x => fire(x.e, 'pointerleave'), x => { x.state.usable = false; }]) {
    const x = selector();
    for (let i = 0; i < 5; i++) roll(x.e, -100);
    stop(x);
    t.mock.timers.tick(5000);
    assert.deepEqual(x.steps, [-1]);
  }
});

test('small touchpad movements add up to a notch', () => {
  const { e, steps } = selector();
  for (let i = 0; i < 3; i++) roll(e, 25);
  assert.deepEqual(steps, []);
  roll(e, 25);
  assert.deepEqual(steps, [1]);
});

test('scrolling the page past the selector does not turn it', () => {
  const { e, steps } = selector();
  page.dispatchEvent(new Event('scroll'));
  roll(e, 100);
  assert.deepEqual(steps, []);
});

test('a knob moves from where it is, within range, only when usable', async t => {
  const knob = element(), sent = [];
  let at = 250, usable = true;
  controls.knobControl(knob, { now: () => at, usable: () => usable, show: v => { at = v; }, set: async v => { sent.push(v); } });
  fire(knob, 'keydown', { key: 'ArrowUp' });
  fire(knob, 'keydown', { key: 'ArrowUp' });
  assert.equal(at, 255);
  assert.deepEqual(sent, [254]); // the rest wait their turn
  await Promise.resolve();
  t.mock.timers.tick(120);
  await new Promise(setImmediate);
  assert.deepEqual(sent, [254, 255]);
  usable = false;
  fire(knob, 'keydown', { key: 'ArrowDown' });
  assert.equal(at, 255);
});

test('typing works the keypad', () => {
  const key = props => controls.padKey({ ctrlKey: false, altKey: false, metaKey: false, repeat: false, ...props });
  for (const k of ['0', '5', '9', '*', '#']) assert.equal(key({ key: k }), k);
  assert.equal(key({ key: 'Enter' }), 'enter');
  assert.equal(key({ key: 'Backspace' }), 'clear');
  assert.equal(key({ key: 'Delete' }), 'clear');
  for (const k of ['a', ' ', 'Escape', 'ArrowUp', 'F1', '+']) assert.equal(key({ key: k }), null, k);
  assert.equal(key({ key: '5', ctrlKey: true }), null);
  assert.equal(key({ key: '5', altKey: true }), null);
  assert.equal(key({ key: '5', metaKey: true }), null);
  assert.equal(key({ key: '5', repeat: true }), null, "held keys don't repeat");
});
