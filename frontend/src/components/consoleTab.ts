import { AnalyzeServerDiagnostics, ClearConsole, SendCommand } from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, copyToClipboard, el, errorMessage, formatMemoryMB } from '../utils/dom';
import { createPlayerAvatar, createSparklineSVG, icon, UIIconName } from '../utils/icons';
import { showToast } from './toast';

export interface MetricHistory {
  ram: number[];
  cpu: number[];
}

export interface ConsoleTabHandle {
  updateStatus: (status: model.ServerStatus, history: MetricHistory) => void;
  appendLines: (lines: model.ConsoleLine[]) => void;
  setLines: (lines: model.ConsoleLine[]) => void;
  refreshDiagnostics: () => void;
}

export interface DiagnosticCallbacks {
  onAction: (issue: model.DiagnosticIssue) => void;
}

type LogLevelFilter = 'all' | 'info' | 'warn' | 'error';

export function mountConsoleTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  initialStatus: model.ServerStatus,
  initialHistory: MetricHistory,
  initialLines: model.ConsoleLine[],
  diagCb?: DiagnosticCallbacks,
): ConsoleTabHandle {
  clearChildren(container);

  const quickCommands: Array<{ label: string; cmd: string; ico: UIIconName }> = [
    { label: t('console.quickDay'), cmd: 'time set day', ico: 'sun' },
    { label: t('console.quickNight'), cmd: 'time set night', ico: 'moon' },
    { label: t('console.quickClear'), cmd: 'weather clear', ico: 'cloud' },
    { label: t('console.quickSave'), cmd: 'save-all', ico: 'save' },
    { label: t('console.quickPlayers'), cmd: 'list', ico: 'users' },
    { label: t('console.quickCreative'), cmd: 'gamemode creative @a', ico: 'sparkles' },
    { label: t('console.quickSurvival'), cmd: 'gamemode survival @a', ico: 'sliders' },
  ];

  const commandSuggestions: Array<{ cmd: string; desc: string }> = [
    { cmd: 'list', desc: t('console.suggestList') },
    { cmd: 'say ', desc: t('console.suggestSay') },
    { cmd: 'time set day', desc: t('console.suggestDay') },
    { cmd: 'time set night', desc: t('console.suggestNight') },
    { cmd: 'weather clear', desc: t('console.suggestClear') },
    { cmd: 'gamemode creative ', desc: t('console.suggestCreative') },
    { cmd: 'gamemode survival ', desc: t('console.suggestSurvival') },
    { cmd: 'op ', desc: t('console.suggestOp') },
    { cmd: 'whitelist add ', desc: t('console.suggestWhitelist') },
    { cmd: 'tp ', desc: t('console.suggestTp') },
    { cmd: 'give ', desc: t('console.suggestGive') },
    { cmd: 'save-all', desc: t('console.suggestSave') },
    { cmd: 'difficulty normal', desc: t('console.suggestDiff') },
  ];

  let status = initialStatus;
  let allLines: model.ConsoleLine[] = [...initialLines];
  let filterText = '';
  let levelFilter: LogLevelFilter = 'all';
  let autoScroll = true;
  const cmdHistory: string[] = [];
  let historyIdx = -1;

  const statusDot = el('span', { className: 'status-dot' });
  const statusVal = el('div', { className: 'metric-value' }, '-');
  const uptimeSub = el('div', { className: 'metric-sub' }, t('status.readyToStart'));

  const ramVal = el('div', { className: 'metric-value' }, '0 MB');
  const ramSub = el('div', { className: 'metric-sub' }, t('console.ramAssigned', { ram: formatMemoryMB(inst.memoryMB) }));
  const ramSparkWrap = el('div', { className: 'sparkline-wrap' });

  const cpuVal = el('div', { className: 'metric-value' }, '0.0%');
  const cpuSub = el('div', { className: 'metric-sub' }, t('console.cpuInactive'));
  const cpuSparkWrap = el('div', { className: 'sparkline-wrap' });

  const playersVal = el('div', { className: 'metric-value' }, '0');
  const playersSub = el('div', { className: 'metric-sub' }, t('console.noPlayers'));
  const avatarStack = el('div', { className: 'avatar-stack' });

  const metricsGrid = el(
    'div',
    { className: 'metrics-grid' },
    el(
      'div',
      { className: 'metric-card' },
      el('div', { className: 'metric-top' }, el('div', { className: 'metric-label' }, t('console.statusLabel')), statusDot),
      statusVal,
      uptimeSub,
    ),
    el(
      'div',
      { className: 'metric-card' },
      el('div', { className: 'metric-top' }, el('div', { className: 'metric-label' }, icon('ram', 13), t('console.ramLabel'))),
      ramVal,
      ramSparkWrap,
      ramSub,
    ),
    el(
      'div',
      { className: 'metric-card' },
      el('div', { className: 'metric-top' }, el('div', { className: 'metric-label' }, icon('cpu', 13), t('console.cpuLabel'))),
      cpuVal,
      cpuSparkWrap,
      cpuSub,
    ),
    el(
      'div',
      { className: 'metric-card' },
      el('div', { className: 'metric-top' }, el('div', { className: 'metric-label' }, icon('users', 13), t('console.playersLabel'))),
      playersVal,
      playersSub,
      avatarStack,
    ),
  );

  const levelGroup = el('div', { className: 'filter-group' });
  const levelBtns = new Map<LogLevelFilter, HTMLButtonElement>();
  const levels: Array<{ id: LogLevelFilter; label: string }> = [
    { id: 'all', label: t('console.filterAll') },
    { id: 'info', label: 'INFO' },
    { id: 'warn', label: 'WARN' },
    { id: 'error', label: 'ERROR' },
  ];
  for (const lv of levels) {
    const b = el(
      'button',
      { className: `filter-pill${lv.id === levelFilter ? ' active' : ''}` },
      lv.label,
    ) as HTMLButtonElement;
    b.addEventListener('click', () => {
      levelFilter = lv.id;
      levelBtns.forEach((btn, k) => btn.classList.toggle('active', k === lv.id));
      renderAllLines();
    });
    levelBtns.set(lv.id, b);
    levelGroup.appendChild(b);
  }

  const filterInput = el('input', {
    type: 'text',
    className: 'input input-sm',
    placeholder: t('console.searchLogs'),
  }) as HTMLInputElement;

  const autoScrollBtn = el('button', { className: 'btn btn-sm btn-ghost' }, t('console.autoScrollOn'));
  const copyLogsBtn = el('button', { className: 'btn btn-sm btn-ghost', title: t('console.copyLogsTooltip') }, icon('copy', 13), t('console.copyLogs'));
  const clearBtn = el('button', { className: 'btn btn-sm btn-ghost' }, t('console.clearLogs'));

  const consoleBox = el('div', { className: 'console-box' });

  const suggestBox = el('div', { className: 'cmd-suggest' });
  suggestBox.style.display = 'none';

  const cmdInput = el('input', {
    type: 'text',
    className: 'input',
    placeholder: t('console.cmdPlaceholder'),
  }) as HTMLInputElement;
  const sendBtn = el('button', { className: 'btn btn-primary' }, t('console.send'));

  const quickRow = el('div', { className: 'quick-cmds' });
  const quickBtns: HTMLButtonElement[] = [];
  for (const qc of quickCommands) {
    const b = el('button', { className: 'btn btn-sm btn-ghost' }, icon(qc.ico, 13), qc.label) as HTMLButtonElement;
    b.addEventListener('click', () => runCommand(qc.cmd));
    quickBtns.push(b);
    quickRow.appendChild(b);
  }

  function createLineNode(line: model.ConsoleLine): HTMLElement {
    let cls = `console-line level-${line.level || 'info'}`;
    if (line.level === 'info' && line.text.includes('Done (')) {
      cls = 'console-line level-done';
    }
    return el('div', { className: cls }, line.text);
  }

  function matchesFilters(l: model.ConsoleLine): boolean {
    if (levelFilter !== 'all' && l.level !== levelFilter) return false;
    const q = filterText.trim().toLowerCase();
    if (q && !l.text.toLowerCase().includes(q)) return false;
    return true;
  }

  const MAX_DOM_LINES = 800;

  function renderAllLines() {
    clearChildren(consoleBox);
    const visible = allLines.filter(matchesFilters);
    if (visible.length === 0) {
      consoleBox.appendChild(
        el(
          'div',
          { className: 'empty-box' },
          status.running ? t('console.emptyFiltered') : t('console.emptyStopped'),
        ),
      );
      return;
    }
    const tail = visible.length > MAX_DOM_LINES ? visible.slice(visible.length - MAX_DOM_LINES) : visible;
    const frag = document.createDocumentFragment();
    for (const l of tail) {
      frag.appendChild(createLineNode(l));
    }
    consoleBox.appendChild(frag);
    if (autoScroll) {
      consoleBox.scrollTop = consoleBox.scrollHeight;
    }
  }

  filterInput.addEventListener('input', () => {
    filterText = filterInput.value;
    renderAllLines();
  });

  autoScrollBtn.addEventListener('click', () => {
    autoScroll = !autoScroll;
    autoScrollBtn.textContent = autoScroll ? t('console.autoScrollOn') : t('console.autoScrollOff');
    if (autoScroll) consoleBox.scrollTop = consoleBox.scrollHeight;
  });

  copyLogsBtn.addEventListener('click', async () => {
    const text = allLines.slice(-200).map((l) => l.text).join('\n');
    if (!text) {
      showToast(t('console.consoleEmpty'), 'warn');
      return;
    }
    await copyToClipboard(text);
    showToast(t('console.logsCopied'), 'success');
  });

  clearBtn.addEventListener('click', async () => {
    allLines = [];
    await ClearConsole(inst.id);
    renderAllLines();
  });

  function updateSuggestions() {
    const q = cmdInput.value.trim().replace(/^\//, '').toLowerCase();
    if (!q || cmdInput.disabled) {
      suggestBox.style.display = 'none';
      return;
    }
    const matches = commandSuggestions.filter((s) => s.cmd.startsWith(q) && s.cmd.trim() !== q).slice(0, 5);
    if (matches.length === 0) {
      suggestBox.style.display = 'none';
      return;
    }
    clearChildren(suggestBox);
    for (const m of matches) {
      const row = el(
        'div',
        { className: 'cmd-suggest-item' },
        el('span', {}, `/${m.cmd}`),
        el('span', { className: 'cmd-suggest-desc' }, m.desc),
      );
      row.addEventListener('mousedown', (e) => {
        e.preventDefault();
        cmdInput.value = m.cmd;
        suggestBox.style.display = 'none';
        cmdInput.focus();
      });
      suggestBox.appendChild(row);
    }
    suggestBox.style.display = 'block';
  }

  cmdInput.addEventListener('input', updateSuggestions);
  cmdInput.addEventListener('blur', () => {
    setTimeout(() => (suggestBox.style.display = 'none'), 120);
  });

  async function runCommand(rawCmd: string) {
    const cmd = rawCmd.trim();
    if (!cmd) return;
    try {
      await SendCommand(inst.id, cmd);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  }

  async function submitInput() {
    const cmd = cmdInput.value.trim();
    if (!cmd) return;
    suggestBox.style.display = 'none';
    cmdHistory.unshift(cmd);
    if (cmdHistory.length > 50) cmdHistory.pop();
    historyIdx = -1;
    cmdInput.value = '';
    await runCommand(cmd);
  }

  sendBtn.addEventListener('click', submitInput);
  cmdInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      submitInput();
    } else if (e.key === 'Escape') {
      suggestBox.style.display = 'none';
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (cmdHistory.length > 0 && historyIdx < cmdHistory.length - 1) {
        historyIdx++;
        cmdInput.value = cmdHistory[historyIdx];
      }
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (historyIdx > 0) {
        historyIdx--;
        cmdInput.value = cmdHistory[historyIdx];
      } else {
        historyIdx = -1;
        cmdInput.value = '';
      }
    }
  });

  const consoleCard = el(
    'div',
    { className: 'card console-card' },
    el(
      'div',
      { className: 'card-header' },
      el('div', { className: 'card-title' }, icon('terminal', 14), t('console.liveTitle')),
      el('div', { className: 'console-toolbar' }, levelGroup, filterInput, autoScrollBtn, copyLogsBtn, clearBtn),
    ),
    consoleBox,
    el(
      'div',
      { className: 'console-input-wrap' },
      suggestBox,
      el('div', { className: 'console-input-row' }, cmdInput, sendBtn),
    ),
    quickRow,
  );

  const diagStack = el('div', { className: 'diag-stack' });
  diagStack.style.display = 'none';

  const refreshDiagnostics = async () => {
    try {
      const issues = (await AnalyzeServerDiagnostics(inst.id)) || [];
      clearChildren(diagStack);
      if (issues.length === 0) {
        diagStack.style.display = 'none';
        return;
      }
      diagStack.style.display = 'flex';
      for (const issue of issues) {
        const actionBtn =
          issue.actionType && issue.actionType !== 'none'
            ? el('button', { className: 'btn btn-primary btn-sm' }, icon('wrench', 13), issue.actionLabel || t('console.fixBtn'))
            : null;
        if (actionBtn && diagCb) {
          actionBtn.addEventListener('click', () => diagCb.onAction(issue));
        }
        diagStack.appendChild(
          el(
            'div',
            { className: `diag-card sev-${issue.severity}` },
            el(
              'div',
              { className: 'diag-info' },
              el('div', { className: 'diag-title' }, icon('wrench', 14), issue.title),
              el('div', { className: 'diag-desc' }, issue.explanation),
            ),
            actionBtn,
          ),
        );
      }
    } catch {
      // ignore diagnostics error
    }
  };

  container.append(metricsGrid, diagStack, consoleCard);

  function updateStatus(st: model.ServerStatus, history: MetricHistory) {
    status = st;
    statusDot.className = `status-dot ${st.stopping ? 'stopping' : st.running ? 'running' : ''}`;
    if (st.stopping) {
      statusVal.textContent = t('status.stopping');
      statusVal.style.color = 'var(--amber)';
    } else if (st.running) {
      statusVal.textContent = t('status.online');
      statusVal.style.color = 'var(--accent-bright)';
    } else {
      statusVal.textContent = t('status.offline');
      statusVal.style.color = 'var(--text-muted)';
    }
    uptimeSub.textContent = st.running ? t('status.activeFor', { uptime: st.uptimeDisplay }) : st.exitMessage || t('status.readyToStart');

    const alloc = st.memoryAllocMB || inst.memoryMB || 2048;
    if (st.running && st.memoryUsedMB > 0) {
      ramVal.textContent = formatMemoryMB(st.memoryUsedMB);
      const pct = Math.min(100, Math.round((st.memoryUsedMB / alloc) * 100));
      ramSub.textContent = t('console.ramPercent', { pct, ram: formatMemoryMB(alloc) });
    } else {
      ramVal.textContent = '0 MB';
      ramSub.textContent = t('console.ramAssigned', { ram: formatMemoryMB(alloc) });
    }
    clearChildren(ramSparkWrap);
    ramSparkWrap.appendChild(createSparklineSVG(history.ram, alloc, '#22c55e', `ramGrad_${inst.id}`));

    cpuVal.textContent = st.running ? `${st.cpuPercent.toFixed(1)}%` : '0.0%';
    cpuSub.textContent = st.running && st.pid ? `PID ${st.pid}` : t('console.cpuInactive');
    clearChildren(cpuSparkWrap);
    cpuSparkWrap.appendChild(createSparklineSVG(history.cpu, 100, '#38bdf8', `cpuGrad_${inst.id}`));

    const pList = st.players || [];
    playersVal.textContent = String(pList.length);
    playersSub.textContent = pList.length > 0 ? pList.slice(0, 3).join(', ') : t('console.noPlayers');
    clearChildren(avatarStack);
    for (const p of pList.slice(0, 6)) {
      const av = createPlayerAvatar(p, 24);
      av.setAttribute('title', p);
      avatarStack.appendChild(av);
    }

    const enabled = st.running && !st.stopping;
    cmdInput.disabled = !enabled;
    sendBtn.disabled = !enabled;
    quickBtns.forEach((b) => (b.disabled = !enabled));
  }

  function appendLines(lines: model.ConsoleLine[]) {
    if (!lines || lines.length === 0) return;
    const wasEmpty = allLines.length === 0;
    allLines.push(...lines);
    if (allLines.length > 5000) {
      allLines = allLines.slice(allLines.length - 5000);
    }
    if (wasEmpty || filterText.trim() !== '' || levelFilter !== 'all') {
      renderAllLines();
      return;
    }
    const frag = document.createDocumentFragment();
    for (const l of lines) {
      frag.appendChild(createLineNode(l));
    }
    consoleBox.appendChild(frag);
    while (consoleBox.childElementCount > MAX_DOM_LINES && consoleBox.firstElementChild) {
      consoleBox.firstElementChild.remove();
    }
    if (autoScroll) {
      consoleBox.scrollTop = consoleBox.scrollHeight;
    }
  }

  function setLines(lines: model.ConsoleLine[]) {
    allLines = [...lines];
    renderAllLines();
  }

  updateStatus(initialStatus, initialHistory);
  renderAllLines();
  refreshDiagnostics();

  return { updateStatus, appendLines, setLines, refreshDiagnostics };
}
