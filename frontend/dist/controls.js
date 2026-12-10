// How the panel's buttons, knobs and selector respond to the mouse and keyboard.

let lastScroll = 0;
window.addEventListener('scroll', () => { lastScroll = Date.now(); });
// Scrolling the stack past a codec mustn't move its controls.
const scrolling = () => Date.now() - lastScroll < 500;

// holdControl makes b act like the real button: down while the mouse is. If it was down
// for latchAfter ms it stays down until the next click, as in the original.
function holdControl(b, latchAfter, { usable, hold, release, press }) {
  let down = 0, latched = false;
  const show = () => b.classList.toggle('held', down > 0 || latched);
  function up(latch) {
    if (!down) return;
    latched = latch && Date.now() - down >= latchAfter;
    down = 0;
    if (!latched) release();
    show();
  }
  b.addEventListener('pointerdown', e => {
    if (!usable() || e.button !== 0) return;
    if (latched) {
      latched = false;
      release();
    } else {
      b.setPointerCapture(e.pointerId);
      down = Date.now();
      hold();
    }
    show();
  });
  b.addEventListener('pointerup', () => up(true));
  b.addEventListener('pointercancel', () => up(false));
  b.addEventListener('lostpointercapture', () => up(false));
  b.addEventListener('click', e => {
    if (e.detail !== 0 || !usable()) return; // the mouse is handled above; this is the keyboard
    if (latched) release(); else if (latchAfter === 0) hold(); else press();
    latched = latchAfter === 0 && !latched;
    show();
  });
  return { up: () => up(false), reset: () => { down = 0; latched = false; show(); } };
}

// knobControl lets a headphone knob be dragged, scrolled or moved with the arrow
// keys, always from where the codec says it is.
function knobControl(knob, { now, usable, show, set }) {
  let wanted = null, sending = false, from = null;
  async function move(v) {
    wanted = Math.max(0, Math.min(255, Math.round(v)));
    show(wanted);
    if (sending) return;
    sending = true;
    while (wanted !== null) {
      const next = wanted;
      wanted = null;
      await set(next);
      await new Promise(r => setTimeout(r, 120)); // don't flood the codec
    }
    sending = false;
  }
  knob.addEventListener('pointerdown', e => {
    if (!usable() || e.button !== 0) return;
    knob.setPointerCapture(e.pointerId);
    from = { y: e.clientY, v: now() };
  });
  knob.addEventListener('pointermove', e => { if (from && usable()) move(from.v + (from.y - e.clientY)); });
  for (const ev of ['pointerup', 'pointercancel', 'lostpointercapture']) knob.addEventListener(ev, () => { from = null; });
  knob.addEventListener('wheel', e => {
    if (!usable() || !e.deltaY || scrolling()) return;
    e.preventDefault();
    move(now() - Math.sign(e.deltaY) * 4);
  }, { passive: false });
  knob.addEventListener('keydown', e => {
    const by = { ArrowUp: 1, ArrowRight: 1, ArrowDown: -1, ArrowLeft: -1 }[e.key];
    if (!by || !usable()) return;
    e.preventDefault();
    move(now() + by * 4);
  });
  knob.busy = () => from !== null || sending;
}

// wheelControl turns the menu selector when the mouse wheel is rolled over the targets.
// Notches go to the codec one at a time, as fast as it takes them. Those left over
// are dropped if the mouse moves away, so the selector can't run on by itself.
function wheelControl(targets, { usable, step }) {
  let scrolled = 0, notches = 0, stepper = null;
  function next() {
    if (!usable()) notches = 0;
    if (!notches) {
      clearInterval(stepper);
      stepper = null;
      return;
    }
    const by = Math.sign(notches);
    notches -= by;
    step(by);
  }
  for (const target of targets) {
    target.addEventListener('wheel', e => {
      if (!usable() || !e.deltaY || e.ctrlKey || scrolling()) return;
      e.preventDefault();
      // A mouse sends a whole notch at once; a touchpad, many small parts of one.
      if (Math.sign(e.deltaY) !== Math.sign(scrolled)) scrolled = 0;
      const size = Math.abs(e.deltaY);
      scrolled += Math.sign(e.deltaY) * (e.deltaMode !== 0 || size >= 40 ? Math.max(1, Math.round(size / 100)) : size / 100);
      const whole = Math.trunc(scrolled);
      if (!whole) return;
      scrolled -= whole;
      if (Math.sign(whole) !== Math.sign(notches)) notches = 0;
      notches = Math.max(-5, Math.min(5, notches + whole));
      if (stepper) return;
      stepper = setInterval(next, 110);
      next();
    }, { passive: false });
    target.addEventListener('pointerleave', () => { scrolled = notches = 0; });
  }
}

// padKey returns the keypad key that a key press types, or null. Held keys don't
// repeat, and shortcuts are left alone.
function padKey(e) {
  if (e.ctrlKey || e.altKey || e.metaKey || e.repeat) return null;
  if (/^[0-9*#]$/.test(e.key)) return e.key;
  return { Enter: 'enter', Backspace: 'clear', Delete: 'clear' }[e.key] ?? null;
}
