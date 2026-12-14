import { t } from '../i18n';
import { el } from '../utils/dom';

export type ToastType = 'info' | 'success' | 'warn' | 'error';

let toastContainer: HTMLElement | null = null;

function ensureToastContainer(): HTMLElement {
  if (!toastContainer) {
    toastContainer = el('div', { className: 'toast-container' });
    document.body.appendChild(toastContainer);
  }
  return toastContainer;
}

export function showToast(message: string, type: ToastType = 'info', durationMs = 3600): void {
  const container = ensureToastContainer();
  const item = el(
    'div',
    { className: `toast toast-${type}` },
    el('span', { className: 'toast-dot' }),
    el('span', { className: 'toast-msg' }, message),
  );
  container.appendChild(item);

  requestAnimationFrame(() => item.classList.add('show'));

  setTimeout(() => {
    item.classList.remove('show');
    setTimeout(() => item.remove(), 220);
  }, durationMs);
}

export interface ConfirmOptions {
  title: string;
  message: string;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean;
  checkboxLabel?: string;
}

export interface ConfirmResult {
  confirmed: boolean;
  checked: boolean;
}

export function showConfirmDialog(opts: ConfirmOptions): Promise<ConfirmResult> {
  return new Promise((resolve) => {
    const backdrop = el('div', { className: 'modal-backdrop' });
    let checkboxEl: HTMLInputElement | null = null;

    const close = (confirmed: boolean) => {
      backdrop.remove();
      resolve({ confirmed, checked: checkboxEl ? checkboxEl.checked : false });
    };

    const bodyNodes: Node[] = [
      el('p', { className: 'modal-text' }, opts.message),
    ];

    if (opts.checkboxLabel) {
      checkboxEl = el('input', { type: 'checkbox' }) as HTMLInputElement;
      bodyNodes.push(
        el(
          'label',
          { className: 'checkbox-line modal-checkbox' },
          checkboxEl,
          el('span', {}, opts.checkboxLabel),
        ),
      );
    }

    const cancelBtn = el('button', { className: 'btn btn-ghost' }, opts.cancelText || t('common.cancel'));
    const confirmBtn = el(
      'button',
      { className: opts.danger ? 'btn btn-danger' : 'btn btn-primary' },
      opts.confirmText || t('common.confirm'),
    );

    cancelBtn.addEventListener('click', () => close(false));
    confirmBtn.addEventListener('click', () => close(true));
    backdrop.addEventListener('click', (e) => {
      if (e.target === backdrop) close(false);
    });

    const modal = el(
      'div',
      { className: 'modal modal-sm' },
      el('div', { className: 'modal-header' }, el('h3', {}, opts.title)),
      el('div', { className: 'modal-body' }, ...bodyNodes),
      el('div', { className: 'modal-footer' }, cancelBtn, confirmBtn),
    );

    backdrop.appendChild(modal);
    document.body.appendChild(backdrop);
    confirmBtn.focus();
  });
}

export interface PromptOptions {
  title: string;
  label: string;
  placeholder?: string;
  initialValue?: string;
  confirmText?: string;
  secondaryLabel?: string;
  secondaryPlaceholder?: string;
}

export function showPromptDialog(
  opts: PromptOptions,
): Promise<{ value: string; secondary: string } | null> {
  return new Promise((resolve) => {
    const backdrop = el('div', { className: 'modal-backdrop' });
    const input = el('input', {
      type: 'text',
      className: 'input',
      placeholder: opts.placeholder || '',
      value: opts.initialValue || '',
    }) as HTMLInputElement;

    let secInput: HTMLInputElement | null = null;
    const fields: Node[] = [
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, opts.label), input),
    ];

    if (opts.secondaryLabel) {
      secInput = el('input', {
        type: 'text',
        className: 'input',
        placeholder: opts.secondaryPlaceholder || '',
      }) as HTMLInputElement;
      fields.push(
        el(
          'div',
          { className: 'field' },
          el('label', { className: 'field-label' }, opts.secondaryLabel),
          secInput,
        ),
      );
    }

    const close = (val: { value: string; secondary: string } | null) => {
      backdrop.remove();
      resolve(val);
    };

    const submit = () => {
      const v = input.value.trim();
      if (!v) return;
      close({ value: v, secondary: secInput ? secInput.value.trim() : '' });
    };

    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') submit();
      if (e.key === 'Escape') close(null);
    });
    if (secInput) {
      secInput.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') submit();
        if (e.key === 'Escape') close(null);
      });
    }

    const cancelBtn = el('button', { className: 'btn btn-ghost' }, t('common.cancel'));
    const okBtn = el('button', { className: 'btn btn-primary' }, opts.confirmText || t('common.accept'));
    cancelBtn.addEventListener('click', () => close(null));
    okBtn.addEventListener('click', submit);
    backdrop.addEventListener('click', (e) => {
      if (e.target === backdrop) close(null);
    });

    const modal = el(
      'div',
      { className: 'modal modal-sm' },
      el('div', { className: 'modal-header' }, el('h3', {}, opts.title)),
      el('div', { className: 'modal-body' }, ...fields),
      el('div', { className: 'modal-footer' }, cancelBtn, okBtn),
    );

    backdrop.appendChild(modal);
    document.body.appendChild(backdrop);
    input.focus();
  });
}
