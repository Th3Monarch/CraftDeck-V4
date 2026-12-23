// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

let installed = false;
let activeOps = 0;
let activityBarEl: HTMLElement | null = null;

const inFlightButtons = new WeakSet<HTMLButtonElement>();
const listenerMap = new WeakMap<EventListenerOrEventListenerObject, WeakMap<HTMLButtonElement, EventListener>>();

function ensureActivityBar(): HTMLElement {
  if (activityBarEl && activityBarEl.isConnected) return activityBarEl;
  const existing = document.getElementById('global-activity-bar');
  if (existing) {
    activityBarEl = existing;
    return existing;
  }
  const bar = document.createElement('div');
  bar.id = 'global-activity-bar';
  bar.className = 'global-activity-bar';
  const fill = document.createElement('div');
  fill.className = 'global-activity-bar-fill';
  bar.appendChild(fill);
  document.body.appendChild(bar);
  activityBarEl = bar;
  return bar;
}

function beginGlobalActivity(): void {
  activeOps++;
  ensureActivityBar().classList.add('active');
}

function endGlobalActivity(): void {
  activeOps = Math.max(0, activeOps - 1);
  if (activeOps === 0 && activityBarEl) {
    activityBarEl.classList.remove('active');
  }
}

/**
 * Shows a built-in progress bar on a button (determinate 0..100 or indeterminate when null/<0).
 */
export function setButtonProgress(btn: HTMLElement | null, percent: number | null): void {
  if (!btn) return;
  btn.classList.add('btn-loading');
  btn.setAttribute('aria-busy', 'true');
  if (percent !== null && Number.isFinite(percent) && percent >= 0) {
    const clamped = Math.max(0, Math.min(100, Math.round(percent)));
    btn.classList.add('has-progress');
    btn.style.setProperty('--btn-progress', `${clamped}%`);
  } else {
    btn.classList.remove('has-progress');
    btn.style.removeProperty('--btn-progress');
  }
}

/**
 * Clears built-in progress bar state from a button.
 */
export function clearButtonProgress(btn: HTMLElement | null): void {
  if (!btn) return;
  btn.classList.remove('btn-loading', 'has-progress');
  btn.removeAttribute('aria-busy');
  btn.style.removeProperty('--btn-progress');
}

/**
 * Installs a universal click interceptor on HTMLButtonElement so every async button
 * automatically shows an animated bottom progress bar + top activity bar instead of
 * looking frozen or dead grey while loading.
 */
export function installGlobalButtonProgress(): void {
  if (installed) return;
  installed = true;
  ensureActivityBar();

  const origAdd = HTMLButtonElement.prototype.addEventListener;
  const origRemove = HTMLButtonElement.prototype.removeEventListener;

  HTMLButtonElement.prototype.addEventListener = function (
    this: HTMLButtonElement,
    type: string,
    listener: EventListenerOrEventListenerObject | null,
    options?: boolean | AddEventListenerOptions,
  ): void {
    if (type !== 'click' || typeof listener !== 'function') {
      if (listener) origAdd.call(this, type, listener, options);
      return;
    }

    const wrapped: EventListener = function (this: HTMLButtonElement, ev: Event) {
      const btn = this;
      if (btn.dataset.noProgress === 'true') {
        return listener.call(btn, ev);
      }
      if (inFlightButtons.has(btn)) {
        ev.preventDefault();
        return;
      }

      const wasDisabledBefore = btn.disabled;
      let result: unknown;
      try {
        result = listener.call(btn, ev);
      } catch (err) {
        throw err;
      }

      if (result && typeof (result as PromiseLike<unknown>).then === 'function') {
        inFlightButtons.add(btn);
        let activated = false;
        let disabledByWrapper = false;
        let finished = false;
        let timerId: number | null = null;

        const activate = () => {
          if (finished || activated) return;
          activated = true;
          btn.classList.add('btn-loading');
          btn.setAttribute('aria-busy', 'true');
          if (!wasDisabledBefore && !btn.disabled) {
            btn.disabled = true;
            disabledByWrapper = true;
          }
          beginGlobalActivity();
        };

        // If the handler already disabled the button synchronously, show progress immediately.
        // Otherwise delay 90ms so instant operations (e.g. copy to clipboard) never flicker.
        if (!wasDisabledBefore && btn.disabled) {
          activate();
        } else {
          timerId = window.setTimeout(activate, 90);
        }

        const done = () => {
          if (finished) return;
          finished = true;
          if (timerId !== null) {
            window.clearTimeout(timerId);
            timerId = null;
          }
          inFlightButtons.delete(btn);
          if (activated) {
            clearButtonProgress(btn);
            if (disabledByWrapper) {
              btn.disabled = false;
            }
            endGlobalActivity();
          }
        };

        Promise.resolve(result).then(done, done);
      }
    };

    let perBtn = listenerMap.get(listener);
    if (!perBtn) {
      perBtn = new WeakMap<HTMLButtonElement, EventListener>();
      listenerMap.set(listener, perBtn);
    }
    perBtn.set(this, wrapped);
    origAdd.call(this, type, wrapped, options);
  };

  HTMLButtonElement.prototype.removeEventListener = function (
    this: HTMLButtonElement,
    type: string,
    listener: EventListenerOrEventListenerObject | null,
    options?: boolean | EventListenerOptions,
  ): void {
    if (type === 'click' && typeof listener === 'function') {
      const wrapped = listenerMap.get(listener)?.get(this);
      if (wrapped) {
        origRemove.call(this, type, wrapped, options);
        return;
      }
    }
    if (listener) origRemove.call(this, type, listener, options);
  };
}
