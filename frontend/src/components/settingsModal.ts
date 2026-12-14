import {
  CheckAppUpdate,
  DetectJavaInstallations,
  InstallPortableJava,
  OpenExternalURL,
  RemovePortableJava,
  SaveAppSettings,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { EventsOff, EventsOn } from '../../wailsjs/runtime/runtime';
import { setLanguage, t } from '../i18n';
import { clearChildren, el, errorMessage, formatBytes, formatSpeed } from '../utils/dom';
import { icon } from '../utils/icons';
import { showToast } from './toast';

interface ProgressPayload {
  phase: string;
  message: string;
  progress: number;
  downloaded: number;
  total: number;
  speedBps: number;
}

const MANAGED_JAVAS = [
  { major: 25, desc: 'Minecraft 26.1+' },
  { major: 21, desc: 'Minecraft 1.20.5 – 1.21.x' },
  { major: 17, desc: 'Minecraft 1.18 – 1.20.4' },
  { major: 8, desc: 'Minecraft ≤ 1.16.5' },
];

export function openSettingsModal(
  currentSettings: model.AppSettings,
  javaList: model.JavaInstallation[],
  appVersion: string,
  onSettingsChanged: (next: model.AppSettings) => void,
  onJavaChanged: (list: model.JavaInstallation[]) => void,
): void {
  const backdrop = el('div', { className: 'modal-backdrop' });
  let settings = new model.AppSettings({ ...currentSettings });
  let jdks = [...javaList];
  let installingMajor = 0;

  const progressWrap = el('div', { className: 'progress-wrap' });
  progressWrap.style.display = 'none';
  const progressFill = el('div', { className: 'progress-fill' });
  const progressMsg = el('span', {}, '');
  const progressMeta = el('span', {}, '');
  progressWrap.append(
    el('div', { className: 'progress-track' }, progressFill),
    el('div', { className: 'progress-meta' }, progressMsg, progressMeta),
  );

  const cleanup = () => {
    EventsOff('java:install-progress');
    backdrop.remove();
  };

  EventsOn('java:install-progress', (p: ProgressPayload) => {
    progressWrap.style.display = 'flex';
    progressMsg.textContent = p.message || t('settings.javaInstalling');
    if (p.progress < 0) {
      progressFill.classList.add('indeterminate');
      progressMeta.textContent = t('settings.javaExtracting');
    } else {
      progressFill.classList.remove('indeterminate');
      progressFill.style.width = `${Math.round(p.progress * 100)}%`;
      const parts = [`${Math.round(p.progress * 100)}%`];
      if (p.total > 0) parts.push(`${formatBytes(p.downloaded)} / ${formatBytes(p.total)}`);
      const spd = formatSpeed(p.speedBps);
      if (spd) parts.push(spd);
      progressMeta.textContent = parts.join(' · ');
    }
  });

  const modalTitle = el('h3', {}, t('settings.title'));
  const body = el('div', { className: 'modal-body' });
  const closeBtn = el('button', { className: 'btn btn-primary' }, t('common.close'));

  const persist = async () => {
    try {
      settings = await SaveAppSettings(settings);
      document.documentElement.dataset.theme = settings.theme;
      setLanguage(settings.language);
      onSettingsChanged(settings);
    } catch (err) {
      showToast(errorMessage(err), 'error');
    }
  };

  const render = () => {
    modalTitle.textContent = t('settings.title');
    closeBtn.textContent = t('common.close');
    clearChildren(body);

    const themes = [
      { id: 'emerald', label: t('settings.themeEmerald'), sub: t('settings.themeEmeraldSub') },
      { id: 'amethyst', label: t('settings.themeAmethyst'), sub: t('settings.themeAmethystSub') },
      { id: 'redstone', label: t('settings.themeRedstone'), sub: t('settings.themeRedstoneSub') },
      { id: 'light', label: t('settings.themeLight'), sub: t('settings.themeLightSub') },
    ];

    const themeGrid = el('div', { className: 'grid-4' });
    for (const th of themes) {
      const b = el(
        'button',
        { className: `choice-card${settings.theme === th.id ? ' active' : ''}` },
        el('span', {}, th.label),
        el('span', { className: 'choice-sub' }, th.sub),
      );
      b.addEventListener('click', async () => {
        settings.theme = th.id;
        await persist();
        render();
      });
      themeGrid.appendChild(b);
    }

    const langGrid = el('div', { className: 'grid-2' });
    for (const ln of [
      { id: 'es', label: 'Español', sub: t('settings.langEsSub') },
      { id: 'en', label: 'English', sub: t('settings.langEnSub') },
    ]) {
      const b = el(
        'button',
        { className: `choice-card${settings.language === ln.id ? ' active' : ''}` },
        el('span', {}, ln.label),
        el('span', { className: 'choice-sub' }, ln.sub),
      );
      b.addEventListener('click', async () => {
        settings.language = ln.id;
        await persist();
        render();
      });
      langGrid.appendChild(b);
    }

    const trayChk = el('input', { type: 'checkbox', checked: settings.minimizeToTray }) as HTMLInputElement;
    trayChk.addEventListener('change', () => {
      settings.minimizeToTray = trayChk.checked;
      persist();
    });

    const updChk = el('input', { type: 'checkbox', checked: settings.checkUpdates }) as HTMLInputElement;
    updChk.addEventListener('change', () => {
      settings.checkUpdates = updChk.checked;
      persist();
    });

    const javaBox = el('div', { className: 'list-box' });
    for (const item of MANAGED_JAVAS) {
      const existing = jdks.find((j) => j.majorVersion === item.major);
      const managed = jdks.find((j) => j.majorVersion === item.major && j.isManaged);

      const actionWrap = el('div', { className: 'list-actions' });
      if (managed) {
        const rmBtn = el('button', { className: 'btn btn-sm btn-danger-outline', disabled: installingMajor !== 0 }, t('settings.javaUninstall'));
        rmBtn.addEventListener('click', async () => {
          try {
            await RemovePortableJava(item.major);
            jdks = await DetectJavaInstallations();
            onJavaChanged(jdks);
            showToast(t('settings.javaUninstalled', { major: item.major }), 'info');
            render();
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });
        actionWrap.append(el('span', { className: 'badge badge-ok' }, t('settings.javaPortableReady')), rmBtn);
      } else {
        if (existing) {
          actionWrap.appendChild(el('span', { className: 'badge badge-ok' }, t('settings.javaSystem', { version: existing.version })));
        }
        const dlBtn = el(
          'button',
          { className: 'btn btn-primary btn-sm', disabled: installingMajor !== 0 },
          icon('download', 13),
          installingMajor === item.major ? t('settings.javaInstalling') : t('settings.javaInstallBtn', { major: item.major }),
        );
        dlBtn.addEventListener('click', async () => {
          installingMajor = item.major;
          render();
          try {
            const installed = await InstallPortableJava(item.major);
            jdks = await DetectJavaInstallations();
            onJavaChanged(jdks);
            showToast(t('settings.javaInstalled', { major: installed.majorVersion }), 'success');
          } catch (err) {
            showToast(errorMessage(err), 'error', 5000);
          } finally {
            installingMajor = 0;
            progressWrap.style.display = 'none';
            render();
          }
        });
        actionWrap.appendChild(dlBtn);
      }

      javaBox.appendChild(
        el(
          'div',
          { className: 'list-row' },
          el('div', { className: 'list-main' }, el('span', { className: 'list-title' }, `Java ${item.major} (Eclipse Temurin)`), el('span', { className: 'list-sub' }, item.desc)),
          actionWrap,
        ),
      );
    }

    const checkUpdBtn = el('button', { className: 'btn btn-sm' }, icon('refresh', 13), t('settings.checkUpdatesBtn'));
    checkUpdBtn.addEventListener('click', async () => {
      checkUpdBtn.disabled = true;
      try {
        const res = await CheckAppUpdate();
        if (res.hasUpdate) {
          showToast(t('settings.newVersionToast', { version: res.latestVersion }), 'success', 5000);
          await OpenExternalURL(res.releaseUrl);
        } else {
          showToast(t('settings.upToDateToast', { version: res.currentVersion }), 'info');
        }
      } catch (err) {
        showToast(errorMessage(err), 'error');
      } finally {
        checkUpdBtn.disabled = false;
      }
    });

    body.append(
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('settings.themeLabel')), themeGrid),
      el('div', { className: 'field' }, el('label', { className: 'field-label' }, t('settings.langLabel')), langGrid),
      el(
        'div',
        { className: 'toggle-grid' },
        el(
          'label',
          { className: 'toggle-row' },
          el('div', { className: 'toggle-info' }, el('span', { className: 'toggle-title' }, t('settings.trayTitle')), el('span', { className: 'toggle-desc' }, t('settings.trayDesc'))),
          el('span', { className: 'switch' }, trayChk, el('span', { className: 'switch-track' })),
        ),
        el(
          'label',
          { className: 'toggle-row' },
          el('div', { className: 'toggle-info' }, el('span', { className: 'toggle-title' }, t('settings.updatesTitle')), el('span', { className: 'toggle-desc' }, t('settings.updatesDesc'))),
          el('span', { className: 'switch' }, updChk, el('span', { className: 'switch-track' })),
        ),
      ),
      el(
        'div',
        { className: 'field' },
        el('label', { className: 'field-label' }, t('settings.javaTitle')),
        el('span', { className: 'field-hint' }, t('settings.javaDesc')),
        progressWrap,
        javaBox,
      ),
      el(
        'div',
        { className: 'card-header' },
        el('span', { className: 'field-hint' }, `CraftDeck v${appVersion} · Go + Wails v2`),
        checkUpdBtn,
      ),
    );
  };

  closeBtn.addEventListener('click', () => {
    if (installingMajor === 0) cleanup();
  });
  backdrop.addEventListener('click', (e) => {
    if (e.target === backdrop && installingMajor === 0) cleanup();
  });

  const modal = el(
    'div',
    { className: 'modal' },
    el('div', { className: 'modal-header' }, modalTitle),
    body,
    el('div', { className: 'modal-footer' }, closeBtn),
  );
  backdrop.appendChild(modal);
  document.body.appendChild(backdrop);
  render();
}
