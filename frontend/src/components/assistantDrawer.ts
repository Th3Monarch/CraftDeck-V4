// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>
//
// Zero-RAM right-hand slide-over Assistant Drawer:
// Layer 1 Instant Offline Guide + Layer 2 Cloudflare Workers AI (CraftDeck Vercel Proxy) + optional Ollama/LM Studio.

import {
  CancelAssistantGeneration,
  ExecuteAssistantProposal,
  GetAppSettings,
  GetAssistantStatus,
  ListAssistantFreeModels,
  SaveAppSettings,
  SendAssistantMessage,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { t } from '../i18n';
import { clearChildren, copyToClipboard, el, errorMessage } from '../utils/dom';
import { icon } from '../utils/icons';
import { localizeProgressMessage } from '../utils/localize';
import { showToast } from './toast';

export interface AssistantContext {
  serverId: string | null;
  serverName: string;
  activeTab: string;
  language: string;
}

export interface AssistantActionHandlers {
  onOpenWizard: () => void;
  onNavigateTab: (tab: string) => void;
  onOpenSettings: (tab: 'general' | 'appearance' | 'java' | 'assistant') => void;
  onInstallJava: (major: number) => void;
  onRunDiagnostics: () => void;
  onProposalExecuted: (res: model.AssistantExecutionResult) => Promise<void>;
}

export interface AssistantDrawerHandle {
  open: () => void;
  close: () => void;
  toggle: () => void;
  isOpen: () => boolean;
  updateContext: (ctx: AssistantContext) => void;
  refreshStatus: () => Promise<void>;
  dispose: () => void;
}

export interface AssistantAction {
  type: string;
  label: string;
  target?: string;
  value?: string;
}

export interface AssistantChunkEvent {
  requestId: string;
  delta: string;
  done: boolean;
  modeUsed: string;
  modelUsed?: string;
  actions?: AssistantAction[];
  proposal?: model.AssistantProposal;
  quota?: model.AssistantQuotaInfo;
  error?: string;
  warning?: string;
}

interface ProposalProgress {
  message: string;
  progress: number;
}

interface ProposalProgressRefs {
  fill: HTMLElement;
  msgEl: HTMLElement;
  pctEl: HTMLElement;
}

interface ChatEntry {
  id: string;
  role: 'user' | 'assistant';
  content: string;
  displayed: string;
  modeUsed?: string;
  modelUsed?: string;
  warning?: string;
  error?: string;
  actions?: AssistantAction[];
  proposal?: model.AssistantProposal;
  proposalState?: 'pending' | 'running' | 'done' | 'canceled' | 'error';
  proposalResultMsg?: string;
  proposalProgress?: ProposalProgress;
  proposalRevealed?: boolean;
  actionsRevealed?: boolean;
  streaming?: boolean;
}

// Strict safe inline Markdown renderer (`code`, **bold**, *italic*) using ONLY text nodes and el(). Zero innerHTML.
function appendInlineMarkdown(parent: HTMLElement, text: string): void {
  const tokenRe = /(`[^`]+`|\*\*[\s\S]+?\*\*|(?<!\*)\*[^*\n]+\*(?!\*))/g;
  let lastIdx = 0;
  let m: RegExpExecArray | null;
  while ((m = tokenRe.exec(text)) !== null) {
    if (m.index > lastIdx) {
      parent.appendChild(document.createTextNode(text.slice(lastIdx, m.index)));
    }
    const raw = m[0];
    if (raw.startsWith('`') && raw.endsWith('`')) {
      parent.appendChild(el('code', { className: 'assistant-inline-code' }, raw.slice(1, -1)));
    } else if (raw.startsWith('**') && raw.endsWith('**')) {
      const strong = el('strong', {});
      appendInlineMarkdown(strong, raw.slice(2, -2));
      parent.appendChild(strong);
    } else if (raw.startsWith('*') && raw.endsWith('*')) {
      const em = el('em', {});
      appendInlineMarkdown(em, raw.slice(1, -1));
      parent.appendChild(em);
    }
    lastIdx = tokenRe.lastIndex;
  }
  if (lastIdx < text.length) {
    parent.appendChild(document.createTextNode(text.slice(lastIdx)));
  }
}

// Safe block Markdown renderer (fenced code blocks, headings, bullets, numbered lists, rules, paragraphs).
function renderSafeMarkdown(container: HTMLElement, raw: string): void {
  clearChildren(container);
  const lines = (raw || '').replace(/\r\n/g, '\n').split('\n');
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (line.trim().startsWith('```')) {
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        codeLines.push(lines[i]);
        i++;
      }
      i++;
      const codeText = codeLines.join('\n');
      const copyBtn = el('button', { className: 'btn btn-ghost btn-xs assistant-code-copy', title: t('assistant.copyCode') }, icon('copy', 12));
      copyBtn.addEventListener('click', () => {
        void copyToClipboard(codeText);
        showToast(t('common.copied', { value: t('assistant.codeSnippet') }), 'success', 1800);
      });
      container.appendChild(
        el(
          'div',
          { className: 'assistant-code-block' },
          copyBtn,
          el('pre', {}, el('code', {}, codeText)),
        ),
      );
      continue;
    }

    const trimmed = line.trim();
    if (!trimmed) {
      i++;
      continue;
    }

    if (trimmed === '---' || trimmed === '***') {
      container.appendChild(el('hr', { className: 'assistant-hr' }));
      i++;
      continue;
    }

    if (trimmed.startsWith('### ') || trimmed.startsWith('## ') || trimmed.startsWith('# ')) {
      const headingText = trimmed.replace(/^#{1,3}\s+/, '');
      const h = el('div', { className: 'assistant-md-heading' });
      appendInlineMarkdown(h, headingText);
      container.appendChild(h);
      i++;
      continue;
    }

    if (/^[-*]\s+/.test(trimmed)) {
      const ul = el('ul', { className: 'assistant-list' });
      while (i < lines.length && /^[-*]\s+/.test(lines[i].trim())) {
        const li = el('li', {});
        appendInlineMarkdown(li, lines[i].trim().replace(/^[-*]\s+/, ''));
        ul.appendChild(li);
        i++;
      }
      container.appendChild(ul);
      continue;
    }

    if (/^\d+\.\s+/.test(trimmed)) {
      const ol = el('ol', { className: 'assistant-list' });
      while (i < lines.length && /^\d+\.\s+/.test(lines[i].trim())) {
        const li = el('li', {});
        appendInlineMarkdown(li, lines[i].trim().replace(/^\d+\.\s+/, ''));
        ol.appendChild(li);
        i++;
      }
      container.appendChild(ol);
      continue;
    }

    const p = el('p', { className: 'assistant-p' });
    appendInlineMarkdown(p, trimmed);
    container.appendChild(p);
    i++;
  }
}

export function mountAssistantDrawer(
  host: HTMLElement,
  initialCtx: AssistantContext,
  handlers: AssistantActionHandlers,
): AssistantDrawerHandle {
  let ctx: AssistantContext = { ...initialCtx };
  let opened = false;
  let status: model.AssistantStatus | null = null;
  let freeModels: model.AssistantFreeModel[] = [];
  let messages: ChatEntry[] = [];
  let activeRequestId = '';
  let activeProposalId = '';
  let reqSeq = 0;
  let rafId: number | null = null;
  const mdHosts = new Map<string, HTMLElement>();
  const proposalProgressRefs = new Map<string, ProposalProgressRefs>();

  const applyProposalProgress = (refs: ProposalProgressRefs, prog?: ProposalProgress): void => {
    const pct = prog && prog.progress >= 0
      ? Math.max(0, Math.min(100, Math.round(prog.progress * 100)))
      : -1;
    refs.fill.classList.toggle('indeterminate', pct < 0);
    if (pct >= 0) {
      refs.fill.style.width = `${pct}%`;
      refs.pctEl.textContent = `${pct}%`;
    } else {
      refs.fill.style.width = '';
      refs.pctEl.textContent = '';
    }
    refs.msgEl.textContent = prog?.message || t('assistant.proposalRunning');
  };

  const prefersReducedMotion = (): boolean =>
    document.documentElement.getAttribute('data-reduce-motion') === 'true';

  const isAnyTyping = (): boolean =>
    messages.some((m) => m.role === 'assistant' && m.displayed.length < m.content.length);

  const isNearBottom = (): boolean =>
    messagesEl.scrollHeight - messagesEl.scrollTop - messagesEl.clientHeight < 80;

  const stopTypewriter = () => {
    if (rafId !== null) {
      window.cancelAnimationFrame(rafId);
      rafId = null;
    }
  };

  const appendTypingCursor = (mdHost: HTMLElement) => {
    const cursor = el('span', { className: 'assistant-cursor', 'aria-hidden': 'true' });
    const lastBlock = mdHost.lastElementChild;
    if (lastBlock && (lastBlock.tagName === 'P' || lastBlock.classList.contains('assistant-md-heading'))) {
      lastBlock.appendChild(cursor);
    } else if (lastBlock && (lastBlock.tagName === 'UL' || lastBlock.tagName === 'OL') && lastBlock.lastElementChild) {
      lastBlock.lastElementChild.appendChild(cursor);
    } else {
      mdHost.appendChild(cursor);
    }
  };

  const buildThinkingShimmer = (): HTMLElement =>
    el(
      'div',
      { className: 'assistant-thinking-wrap' },
      el(
        'div',
        { className: 'assistant-thinking-head' },
        el('span', { className: 'assistant-thinking-spark' }, icon('sparkles', 13)),
        el('span', { className: 'assistant-typing' }, t('assistant.thinking')),
      ),
      el(
        'div',
        { className: 'assistant-shimmer-lines', 'aria-hidden': 'true' },
        el('div', { className: 'assistant-shimmer-line w-92' }),
        el('div', { className: 'assistant-shimmer-line w-78' }),
        el('div', { className: 'assistant-shimmer-line w-54' }),
      ),
    );

  // Advance multi-byte characters safely without slicing UTF-16 surrogate pairs (emojis).
  const nextSliceEnd = (text: string, curLen: number, step: number): number => {
    let next = Math.min(text.length, curLen + step);
    if (next < text.length) {
      const code = text.charCodeAt(next - 1);
      if (code >= 0xd800 && code <= 0xdbff) {
        next = Math.min(text.length, next + 1);
      }
    }
    return next;
  };

  const scheduleTypewriter = () => {
    if (rafId !== null) return;
    const tick = () => {
      rafId = null;
      const reduce = prefersReducedMotion();
      const stickBottom = isNearBottom();
      let stillAnimating = false;
      let justFinished = false;

      for (const msg of messages) {
        if (msg.role !== 'assistant') continue;
        if (msg.displayed.length >= msg.content.length) continue;

        if (reduce) {
          msg.displayed = msg.content;
        } else {
          const remaining = msg.content.length - msg.displayed.length;
          const step = Math.max(2, Math.min(18, Math.ceil(remaining / 18)));
          const nextLen = nextSliceEnd(msg.content, msg.displayed.length, step);
          msg.displayed = msg.content.slice(0, nextLen);
        }

        const hostEl = mdHosts.get(msg.id);
        if (hostEl) {
          renderSafeMarkdown(hostEl, msg.displayed);
          if (msg.streaming || msg.displayed.length < msg.content.length) {
            appendTypingCursor(hostEl);
          }
        }

        if (msg.displayed.length < msg.content.length) {
          stillAnimating = true;
        } else if (!msg.streaming) {
          justFinished = true;
        }
      }

      if (stickBottom) scrollBottom();

      if (justFinished) {
        renderHeaderState();
        renderMessages();
      }
      if (stillAnimating) {
        rafId = window.requestAnimationFrame(tick);
      }
    };
    rafId = window.requestAnimationFrame(tick);
  };

  const backdrop = el('div', { className: 'assistant-backdrop' });
  const drawer = el('aside', { className: 'assistant-drawer', 'aria-label': t('assistant.title') });

  const headerTitleEl = el('div', { className: 'assistant-title' }, t('assistant.title'));
  const modePillEl = el('span', { className: 'assistant-mode-pill local' }, t('assistant.modeCloudShort'));
  const modelBarEl = el('div', { className: 'assistant-model-bar' });
  const messagesEl = el('div', { className: 'assistant-messages' });
  const chipsEl = el('div', { className: 'assistant-chips' });

  const textarea = el('textarea', {
    className: 'assistant-input',
    rows: '1',
    placeholder: t('assistant.inputPlaceholder'),
  }) as HTMLTextAreaElement;

  const sendBtn = el('button', { className: 'btn btn-primary btn-sm assistant-send-btn', title: t('assistant.send') }, icon('send', 14)) as HTMLButtonElement;
  const clearBtn = el('button', { className: 'btn btn-ghost btn-xs', title: t('assistant.clearChat') }, icon('trash', 13));
  const settingsBtn = el('button', { className: 'btn btn-ghost btn-xs', title: t('assistant.openSettings') }, icon('settings', 13));
  const closeBtn = el('button', { className: 'btn btn-ghost btn-xs', title: t('common.close') }, icon('close', 14));

  const header = el(
    'div',
    { className: 'assistant-header' },
    el(
      'div',
      { className: 'assistant-header-main' },
      el('div', { className: 'assistant-avatar' }, icon('sparkles', 15)),
      el(
        'div',
        { style: 'min-width:0;' },
        headerTitleEl,
        el('div', { className: 'assistant-sub-row' }, modePillEl),
      ),
    ),
    el('div', { className: 'assistant-header-actions' }, clearBtn, settingsBtn, closeBtn),
  );

  const composer = el('div', { className: 'assistant-composer' }, textarea, sendBtn);
  drawer.append(header, modelBarEl, messagesEl, chipsEl, composer);
  backdrop.appendChild(drawer);
  host.appendChild(backdrop);

  const scrollBottom = () => {
    messagesEl.scrollTop = messagesEl.scrollHeight;
  };

  const renderHeaderState = () => {
    drawer.setAttribute('aria-label', t('assistant.title'));
    headerTitleEl.textContent = t('assistant.title');
    textarea.placeholder = t('assistant.inputPlaceholder');
    clearBtn.title = t('assistant.clearChat');
    settingsBtn.title = t('assistant.openSettings');
    closeBtn.title = t('common.close');

    if (!status || status.mode === 'cloud') {
      const baseLabel = t('assistant.modeCloudShort');
      const q = status?.quota;
      if (q && q.authenticated) {
        const tierKey = q.tier === 'unlimited'
          ? 'assistant.quotaTierUnlimited'
          : q.tier === 'plus'
            ? 'assistant.quotaTierPlus'
            : 'assistant.quotaTierStandard';
        const tierLabel = t(tierKey);
        modePillEl.textContent = `${baseLabel} · ${tierLabel}`;
        modePillEl.title = t('assistant.quotaTooltip', {
          tier: tierLabel,
          remaining: q.remainingToday ?? 0,
          limit: q.dailyLimit ?? 0,
        });
      } else {
        modePillEl.textContent = baseLabel;
        modePillEl.title = q && (q.dailyLimit ?? 0) > 0
          ? t('assistant.quotaAnonymousTooltip', {
              remaining: q.remainingToday ?? 0,
              limit: q.dailyLimit ?? 0,
            })
          : '';
      }
      modePillEl.className = 'assistant-mode-pill local';
    } else if (status.mode === 'external') {
      modePillEl.textContent = status.externalModel
        ? t('assistant.modeExternalNamed', { model: status.externalModel })
        : t('assistant.modeExternal');
      modePillEl.title = '';
      modePillEl.className = 'assistant-mode-pill local';
    } else {
      modePillEl.textContent = t('assistant.modeInstant');
      modePillEl.title = '';
      modePillEl.className = 'assistant-mode-pill';
    }

    clearChildren(sendBtn);
    if (activeRequestId || isAnyTyping()) {
      sendBtn.appendChild(icon('stop', 13));
      sendBtn.title = t('assistant.stop');
      sendBtn.className = 'btn btn-danger btn-sm assistant-send-btn';
    } else {
      sendBtn.appendChild(icon('send', 14));
      sendBtn.title = t('assistant.send');
      sendBtn.className = 'btn btn-primary btn-sm assistant-send-btn';
    }
  };

  const renderModelBar = () => {
    clearChildren(modelBarEl);
    if (status && status.mode !== 'cloud') {
      modelBarEl.style.display = 'none';
      return;
    }
    modelBarEl.style.display = 'flex';

    const sel = el('select', { className: 'assistant-model-select', title: t('assistant.modelPickerTitle') }) as HTMLSelectElement;
    const currentId = status?.modelId || '@cf/meta/llama-4-scout-17b-16e-instruct';
    const list = freeModels.length > 0
      ? freeModels
      : [new model.AssistantFreeModel({ id: currentId, name: currentId, provider: 'meta', recommended: true })];

    let foundCurrent = false;
    for (const fm of list) {
      if (fm.id === currentId) foundCurrent = true;
      const label = fm.recommended ? `★ ${fm.name}` : fm.name;
      sel.appendChild(el('option', { value: fm.id, selected: fm.id === currentId }, label));
    }
    if (!foundCurrent && currentId) {
      sel.appendChild(el('option', { value: currentId, selected: true }, currentId));
    }

    sel.addEventListener('change', async () => {
      const nextId = sel.value;
      try {
        const cur = await GetAppSettings();
        cur.assistantModelId = nextId;
        cur.assistantMode = 'cloud';
        await SaveAppSettings(cur);
        if (status) status.modelId = nextId;
        showToast(t('assistant.modelSwitchedToast', { model: sel.options[sel.selectedIndex]?.text || nextId }), 'success', 2000);
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const refreshBtn = el('button', { className: 'btn btn-ghost btn-xs', title: t('assistant.refreshModels') }, icon('refresh', 12));
    refreshBtn.addEventListener('click', () => {
      void refreshModels(true);
    });

    modelBarEl.append(
      el('span', { className: 'assistant-model-label' }, t('assistant.modelShortLabel')),
      sel,
      refreshBtn,
    );
  };

  const refreshModels = async (force = false) => {
    try {
      freeModels = (await ListAssistantFreeModels(force)) || [];
    } catch {
      // Keep fallback options
    }
    renderModelBar();
  };

  const handleActionClick = (action: AssistantAction) => {
    switch (action.type) {
      case 'open_wizard':
        handlers.onOpenWizard();
        close();
        break;
      case 'navigate_tab':
        if (action.target) handlers.onNavigateTab(action.target);
        break;
      case 'open_settings':
        handlers.onOpenSettings((action.target as 'general' | 'appearance' | 'java' | 'assistant') || 'general');
        break;
      case 'install_java': {
        const major = parseInt(action.value || '21', 10);
        if (!Number.isNaN(major) && major > 0) handlers.onInstallJava(major);
        else handlers.onOpenSettings('java');
        break;
      }
      case 'run_diagnostics':
        handlers.onRunDiagnostics();
        break;
    }
  };

  const renderMessages = () => {
    clearChildren(messagesEl);
    mdHosts.clear();
    proposalProgressRefs.clear();

    if (messages.length === 0) {
      const welcome = el(
        'div',
        { className: 'assistant-welcome' },
        el('div', { className: 'assistant-welcome-icon' }, icon('sparkles', 22)),
        el('div', { className: 'assistant-welcome-title' }, t('assistant.welcomeTitle')),
        el(
          'div',
          { className: 'assistant-welcome-sub' },
          ctx.serverId
            ? t('assistant.welcomeSubServer', { server: ctx.serverName })
            : t('assistant.welcomeSubHome'),
        ),
      );
      messagesEl.appendChild(welcome);
      return;
    }

    for (const msg of messages) {
      if (msg.role === 'user') {
        messagesEl.appendChild(
          el('div', { className: 'assistant-msg user' }, el('div', { className: 'assistant-bubble user' }, msg.content)),
        );
        continue;
      }

      const mdHost = el('div', { className: 'assistant-md' });
      mdHosts.set(msg.id, mdHost);
      const typingActive = Boolean(msg.streaming || msg.displayed.length < msg.content.length);

      if (msg.displayed) {
        renderSafeMarkdown(mdHost, msg.displayed);
        if (typingActive) appendTypingCursor(mdHost);
      } else if (msg.streaming || msg.content.length > 0) {
        mdHost.appendChild(buildThinkingShimmer());
      }

      const metaLabel = msg.modeUsed === 'instant'
        ? t('assistant.badgeInstant')
        : msg.modelUsed || t('assistant.badgeCloud');

      const bubble = el(
        'div',
        { className: 'assistant-bubble assistant' },
        el('div', { className: 'assistant-bubble-meta' }, metaLabel),
        msg.warning ? el('div', { className: 'assistant-notice warn' }, msg.warning) : null,
        mdHost,
        msg.error ? el('div', { className: 'assistant-notice err' }, msg.error) : null,
      );

      if (msg.proposal && !typingActive) {
        bubble.appendChild(renderProposalCard(msg));
      }

      if (msg.actions && msg.actions.length > 0 && !typingActive) {
        const entering = !msg.actionsRevealed;
        msg.actionsRevealed = true;
        const actionsRow = el('div', { className: `assistant-actions-row${entering ? ' is-entering' : ''}` });
        for (const a of msg.actions) {
          const btn = el('button', { className: 'assistant-action-btn' }, a.label);
          btn.addEventListener('click', () => handleActionClick(a));
          actionsRow.appendChild(btn);
        }
        bubble.appendChild(actionsRow);
      }

      messagesEl.appendChild(el('div', { className: 'assistant-msg assistant' }, bubble));
    }

    scrollBottom();
  };

  const runProposal = async (msg: ChatEntry) => {
    const prop = msg.proposal;
    if (!prop || msg.proposalState === 'running' || msg.proposalState === 'done') return;
    msg.proposalState = 'running';
    msg.proposalResultMsg = '';
    msg.proposalProgress = prop.kind === 'create_server' || prop.kind === 'export_package' || prop.kind === 'optimize_server'
      ? { message: t('assistant.proposalPreparing'), progress: -1 }
      : undefined;
    activeProposalId = msg.id;
    renderMessages();

    try {
      const res = await ExecuteAssistantProposal(prop);
      msg.proposalState = 'done';
      msg.proposalResultMsg = res.message || t('assistant.proposalDone');
      msg.proposalProgress = undefined;
      showToast(msg.proposalResultMsg, 'success', 3800);
      await handlers.onProposalExecuted(res);
    } catch (err) {
      msg.proposalState = 'error';
      msg.proposalResultMsg = errorMessage(err);
      msg.proposalProgress = undefined;
      showToast(msg.proposalResultMsg, 'error', 5000);
    } finally {
      if (activeProposalId === msg.id) activeProposalId = '';
      renderMessages();
    }
  };

  const renderProposalCard = (msg: ChatEntry): HTMLElement => {
    const prop = msg.proposal!;
    const pState = msg.proposalState || 'pending';

    const detailsEl = el('div', { className: 'assistant-proposal-details' });
    for (const d of prop.details || []) {
      detailsEl.appendChild(
        el(
          'div',
          { className: 'assistant-proposal-row' },
          el('span', { className: 'assistant-proposal-key' }, d.label),
          el('span', { className: 'assistant-proposal-val' }, d.value),
        ),
      );
    }

    const footerEl = el('div', { className: 'assistant-proposal-footer' });
    if (pState === 'pending') {
      const confirmBtn = el(
        'button',
        { className: `btn ${prop.danger ? 'btn-danger' : 'btn-primary'} btn-sm` },
        icon('check', 13),
        prop.confirmLabel || t('common.confirm'),
      );
      confirmBtn.addEventListener('click', () => {
        void runProposal(msg);
      });
      const cancelBtn = el('button', { className: 'btn btn-ghost btn-sm' }, t('common.cancel'));
      cancelBtn.addEventListener('click', () => {
        msg.proposalState = 'canceled';
        renderMessages();
      });
      footerEl.append(confirmBtn, cancelBtn);
    } else if (pState === 'running') {
      const fill = el('div', { className: 'progress-fill' });
      const msgEl = el('span', {});
      const pctEl = el('span', {});
      const refs: ProposalProgressRefs = { fill, msgEl, pctEl };
      proposalProgressRefs.set(msg.id, refs);
      applyProposalProgress(refs, msg.proposalProgress);
      footerEl.appendChild(
        el(
          'div',
          { className: 'progress-wrap', style: 'width:100%;' },
          el('div', { className: 'progress-track' }, fill),
          el('div', { className: 'progress-meta' }, msgEl, pctEl),
        ),
      );
    } else if (pState === 'done') {
      footerEl.appendChild(
        el('div', { className: 'assistant-proposal-status ok' }, icon('check', 13), msg.proposalResultMsg || t('assistant.proposalDone')),
      );
    } else if (pState === 'canceled') {
      footerEl.appendChild(
        el('div', { className: 'assistant-proposal-status muted' }, t('assistant.proposalCanceled')),
      );
    } else if (pState === 'error') {
      const retryBtn = el('button', { className: 'btn btn-ghost btn-xs' }, t('common.retry'));
      retryBtn.addEventListener('click', () => {
        void runProposal(msg);
      });
      footerEl.append(
        el('div', { className: 'assistant-proposal-status err' }, msg.proposalResultMsg || t('common.unexpectedError')),
        retryBtn,
      );
    }

    const entering = !msg.proposalRevealed;
    msg.proposalRevealed = true;
    return el(
      'div',
      { className: `assistant-proposal-card${prop.danger ? ' danger' : ''}${entering ? ' is-entering' : ''}` },
      el(
        'div',
        { className: 'assistant-proposal-head' },
        el('span', { className: 'assistant-proposal-badge' }, t('assistant.proposalBadge')),
        el('div', { className: 'assistant-proposal-title' }, prop.title),
      ),
      prop.summary ? el('div', { className: 'assistant-proposal-summary' }, prop.summary) : null,
      prop.details && prop.details.length > 0 ? detailsEl : null,
      footerEl,
    );
  };

  const renderQuickChips = () => {
    clearChildren(chipsEl);
    const prompts = ctx.serverId
      ? [
          t('assistant.chipPerformance'),
          t('assistant.chipExportDesktop'),
          t('assistant.chipEditProps'),
          t('assistant.chipCrash'),
        ]
      : [
          t('assistant.chipCreate'),
          t('assistant.chipEngine'),
          t('assistant.chipInvite'),
          t('assistant.chipJava'),
        ];
    for (const p of prompts) {
      const chip = el('button', { className: 'assistant-chip' }, p);
      chip.addEventListener('click', () => {
        void sendText(p);
      });
      chipsEl.appendChild(chip);
    }
  };

  const sendText = async (raw: string) => {
    const text = raw.trim();
    if (!text) return;
    if (activeRequestId) {
      await CancelAssistantGeneration();
      activeRequestId = '';
    }

    const history = messages
      .filter((m) => !m.streaming && m.content.trim().length > 0)
      .slice(-6)
      .map((m) => new model.AssistantChatMessage({ role: m.role, content: m.content }));

    const userMsg: ChatEntry = { id: `u-${Date.now()}`, role: 'user', content: text, displayed: text };
    const reqId = `req-${++reqSeq}-${Date.now()}`;
    const replyMsg: ChatEntry = { id: reqId, role: 'assistant', content: '', displayed: '', streaming: true };

    messages.push(userMsg, replyMsg);
    activeRequestId = reqId;
    textarea.value = '';
    textarea.style.height = 'auto';
    renderHeaderState();
    renderMessages();

    try {
      await SendAssistantMessage(
        new model.AssistantChatRequest({
          requestId: reqId,
          message: text,
          history,
          serverId: ctx.serverId || '',
          activeTab: ctx.activeTab || '',
          language: ctx.language || 'es',
          modelId: status?.modelId || '',
        }),
      );
    } catch (err) {
      replyMsg.streaming = false;
      replyMsg.error = errorMessage(err);
      activeRequestId = '';
      renderHeaderState();
      renderMessages();
    }
  };

  const refreshStatus = async () => {
    try {
      status = await GetAssistantStatus();
    } catch {
      // Keep UI functional in fallback state.
    }
    renderHeaderState();
    renderModelBar();
    if (freeModels.length === 0 && (!status || status.mode === 'cloud')) {
      void refreshModels(false);
    }
  };

  const unsubChunk = EventsOn('assistant:chunk', (ev: AssistantChunkEvent) => {
    if (!ev || !ev.requestId) return;
    const entry = messages.find((m) => m.id === ev.requestId);
    if (!entry) return;
    const hadMeta = Boolean(entry.modeUsed || entry.modelUsed || entry.warning || entry.error);
    if (ev.delta) entry.content += ev.delta;
    if (ev.modeUsed) entry.modeUsed = ev.modeUsed;
    if (ev.modelUsed) entry.modelUsed = ev.modelUsed;
    if (ev.warning) entry.warning = ev.warning;
    if (ev.error) entry.error = ev.error;
    if (ev.actions && ev.actions.length > 0) entry.actions = ev.actions;
    if (ev.proposal) {
      entry.proposal = ev.proposal;
      entry.proposalState = 'pending';
    }
    if (ev.quota) {
      if (status) {
        status.quota = ev.quota;
      }
      renderHeaderState();
    }

    if (ev.done) {
      entry.streaming = false;
      if (activeRequestId === ev.requestId) {
        activeRequestId = '';
      }
      if (prefersReducedMotion()) {
        entry.displayed = entry.content;
      }
    }

    const metaChanged = !hadMeta && Boolean(entry.modeUsed || entry.modelUsed || entry.warning || entry.error);
    if (entry.displayed.length < entry.content.length) {
      if (metaChanged || !mdHosts.has(entry.id)) {
        renderMessages();
      }
      renderHeaderState();
      scheduleTypewriter();
      return;
    }

    renderHeaderState();
    renderMessages();
  });

  const unsubStatus = EventsOn('assistant:status', (st: model.AssistantStatus) => {
    status = st;
    renderHeaderState();
    renderModelBar();
  });

  const unsubAccountStatus = EventsOn('account:status', () => {
    void refreshStatus();
  });

  const unsubDlProgress = EventsOn('download:progress', (p: { message?: string; progress?: number }) => {
    if (!activeProposalId) return;
    const entry = messages.find((m) => m.id === activeProposalId);
    if (!entry || entry.proposalState !== 'running') return;
    entry.proposalProgress = {
      message: p?.message ? localizeProgressMessage(p.message) : t('assistant.proposalRunning'),
      progress: typeof p?.progress === 'number' ? p.progress : -1,
    };
    const refs = proposalProgressRefs.get(entry.id);
    if (refs) {
      applyProposalProgress(refs, entry.proposalProgress);
      return;
    }
    renderMessages();
  });

  const unsubPkgProgress = EventsOn('package:progress', (p: { message?: string; percent?: number }) => {
    if (!activeProposalId) return;
    const entry = messages.find((m) => m.id === activeProposalId);
    if (!entry || entry.proposalState !== 'running' || entry.proposal?.kind !== 'export_package') return;
    entry.proposalProgress = {
      message: p?.message ? localizeProgressMessage(p.message) : t('assistant.proposalRunning'),
      progress: typeof p?.percent === 'number' ? p.percent : -1,
    };
    const refs = proposalProgressRefs.get(entry.id);
    if (refs) {
      applyProposalProgress(refs, entry.proposalProgress);
      return;
    }
    renderMessages();
  });

  sendBtn.addEventListener('click', () => {
    if (activeRequestId || isAnyTyping()) {
      stopTypewriter();
      const targetId = activeRequestId;
      activeRequestId = '';
      for (const m of messages) {
        if (m.role === 'assistant') {
          m.streaming = false;
          if (m.displayed.length < m.content.length) {
            m.displayed = m.content;
          }
        }
      }
      if (targetId) {
        void CancelAssistantGeneration();
      }
      renderHeaderState();
      renderMessages();
    } else {
      void sendText(textarea.value);
    }
  });

  textarea.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      void sendText(textarea.value);
    }
  });

  textarea.addEventListener('input', () => {
    textarea.style.height = 'auto';
    textarea.style.height = `${Math.min(textarea.scrollHeight, 110)}px`;
  });

  clearBtn.addEventListener('click', () => {
    stopTypewriter();
    if (activeRequestId) {
      void CancelAssistantGeneration();
      activeRequestId = '';
    }
    messages = [];
    mdHosts.clear();
    proposalProgressRefs.clear();
    renderHeaderState();
    renderMessages();
  });

  settingsBtn.addEventListener('click', () => handlers.onOpenSettings('assistant'));
  closeBtn.addEventListener('click', () => close());
  backdrop.addEventListener('click', (e) => {
    if (e.target === backdrop) close();
  });

  const open = () => {
    opened = true;
    backdrop.classList.add('open');
    renderQuickChips();
    renderMessages();
    void refreshStatus();
    window.setTimeout(() => textarea.focus(), 80);
  };

  const close = () => {
    opened = false;
    backdrop.classList.remove('open');
  };

  const toggle = () => {
    if (opened) close();
    else open();
  };

  const updateContext = (next: AssistantContext) => {
    const langChanged = next.language !== ctx.language;
    const srvChanged = next.serverId !== ctx.serverId;
    ctx = { ...next };
    if (langChanged) {
      renderHeaderState();
      renderModelBar();
      renderQuickChips();
      renderMessages();
      return;
    }
    if (opened && srvChanged) {
      renderHeaderState();
      renderModelBar();
      renderQuickChips();
      if (messages.length === 0) renderMessages();
    }
  };

  const dispose = () => {
    stopTypewriter();
    unsubChunk();
    unsubStatus();
    unsubAccountStatus();
    unsubDlProgress();
    unsubPkgProgress();
    mdHosts.clear();
    proposalProgressRefs.clear();
    backdrop.remove();
  };

  return {
    open,
    close,
    toggle,
    isOpen: () => opened,
    updateContext,
    refreshStatus,
    dispose,
  };
}
