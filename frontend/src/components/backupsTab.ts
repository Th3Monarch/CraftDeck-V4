import {
  CreateBackup,
  DeleteBackup,
  ListBackups,
  RestoreBackup,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, errorMessage } from '../utils/dom';
import { icon } from '../utils/icons';
import { showConfirmDialog, showToast } from './toast';

export async function mountBackupsTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  isRunning: () => boolean,
): Promise<void> {
  clearChildren(container);
  container.appendChild(el('div', { className: 'empty-box' }, t('backups.loading')));

  const reload = async () => {
    let list: model.BackupInfo[] = [];
    try {
      list = (await ListBackups(inst.id)) || [];
    } catch (err) {
      showToast(errorMessage(err), 'error');
      return;
    }

    clearChildren(container);

    const createBtn = el(
      'button',
      { className: 'btn btn-primary btn-sm' },
      icon('plus', 13),
      t('backups.createBtn'),
    ) as HTMLButtonElement;

    createBtn.addEventListener('click', async () => {
      createBtn.disabled = true;
      createBtn.textContent = t('backups.creating');
      try {
        const info = await CreateBackup(inst.id);
        showToast(t('backups.createdToast', { name: info.name, size: info.sizeDisplay }), 'success');
        await reload();
      } catch (err) {
        showToast(errorMessage(err), 'error');
        createBtn.disabled = false;
        createBtn.textContent = t('backups.createBtn');
      }
    });

    const listBox = el('div', { className: 'list-box' });
    const runningNow = isRunning();

    if (list.length === 0) {
      listBox.appendChild(el('div', { className: 'empty-box' }, t('backups.empty')));
    } else {
      for (const b of list) {
        const restoreBtn = el(
          'button',
          {
            className: 'btn btn-sm',
            disabled: runningNow,
            title: runningNow ? t('backups.restoreRunningTip') : t('backups.restoreTip'),
          },
          icon('refresh', 13),
          t('backups.restoreBtn'),
        ) as HTMLButtonElement;

        restoreBtn.addEventListener('click', async () => {
          const ok = await showConfirmDialog({
            title: t('backups.restoreTitle'),
            message: t('backups.restoreMsg', { name: b.name }),
            confirmText: t('backups.restoreConfirm'),
            danger: true,
          });
          if (!ok.confirmed) return;
          restoreBtn.disabled = true;
          restoreBtn.textContent = t('backups.restoring');
          try {
            await RestoreBackup(inst.id, b.name);
            showToast(t('backups.restoredToast', { name: b.name }), 'success');
          } catch (err) {
            showToast(errorMessage(err), 'error');
          } finally {
            await reload();
          }
        });

        const delBtn = el('button', { className: 'btn btn-sm btn-danger-outline' }, icon('trash', 13), t('common.delete')) as HTMLButtonElement;
        delBtn.addEventListener('click', async () => {
          const ok = await showConfirmDialog({
            title: t('backups.deleteTitle'),
            message: t('backups.deleteMsg', { name: b.name, size: b.sizeDisplay }),
            confirmText: t('common.delete'),
            danger: true,
          });
          if (!ok.confirmed) return;
          try {
            await DeleteBackup(inst.id, b.name);
            showToast(t('backups.deletedToast', { name: b.name }), 'info');
            await reload();
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });

        listBox.appendChild(
          el(
            'div',
            { className: 'list-row' },
            el(
              'div',
              { className: 'list-left' },
              icon('archive', 18),
              el(
                'div',
                { className: 'list-main' },
                el('span', { className: 'list-title' }, `${b.date} · ${b.sizeDisplay}`),
                el('span', { className: 'list-sub' }, b.name),
              ),
            ),
            el('div', { className: 'list-actions' }, restoreBtn, delBtn),
          ),
        );
      }
    }

    const nodes: Node[] = [];
    if (runningNow) {
      nodes.push(el('div', { className: 'alert alert-warn' }, el('span', {}, t('backups.runningWarn'))));
    }

    nodes.push(
      el(
        'div',
        { className: 'card' },
        el(
          'div',
          { className: 'card-header' },
          el('div', { className: 'card-title' }, icon('archive', 14), t('backups.title', { count: list.length })),
          createBtn,
        ),
        listBox,
      ),
    );

    container.append(...nodes);
  };

  await reload();
}
