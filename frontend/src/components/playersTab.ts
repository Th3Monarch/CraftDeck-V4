import {
  AddOp,
  AddWhitelist,
  BanPlayer,
  GetPlayerLists,
  KickPlayer,
  PardonPlayer,
  RemoveOp,
  RemoveWhitelist,
} from '../../wailsjs/go/main/App';
import { model } from '../../wailsjs/go/models';
import { t } from '../i18n';
import { clearChildren, el, errorMessage } from '../utils/dom';
import { createPlayerAvatar, icon } from '../utils/icons';
import { showConfirmDialog, showPromptDialog, showToast } from './toast';

export async function mountPlayersTab(
  container: HTMLElement,
  inst: model.ServerInstance,
  status: model.ServerStatus,
): Promise<void> {
  clearChildren(container);
  container.appendChild(el('div', { className: 'empty-box' }, t('players.loading')));

  const reload = async () => {
    let lists: model.PlayerLists;
    try {
      lists = await GetPlayerLists(inst.id);
    } catch (err) {
      showToast(errorMessage(err), 'error');
      return;
    }

    clearChildren(container);

    const onlineListBox = el('div', { className: 'list-box' });
    const online = status.running ? status.players || [] : [];
    if (!status.running) {
      onlineListBox.appendChild(el('div', { className: 'empty-box' }, t('players.stoppedEmpty')));
    } else if (online.length === 0) {
      onlineListBox.appendChild(el('div', { className: 'empty-box' }, t('players.noneOnline')));
    } else {
      for (const player of online) {
        const opBtn = el('button', { className: 'btn btn-sm btn-ghost' }, t('players.giveOp'));
        opBtn.addEventListener('click', async () => {
          try {
            await AddOp(inst.id, player, 4);
            showToast(t('players.opsAdded', { name: player }), 'success');
            await reload();
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });

        const kickBtn = el('button', { className: 'btn btn-sm btn-ghost' }, t('players.kick'));
        kickBtn.addEventListener('click', async () => {
          const res = await showPromptDialog({
            title: t('players.kickTitle', { name: player }),
            label: t('players.kickLabel'),
            initialValue: t('players.kickDefault'),
            confirmText: t('players.kickConfirm'),
          });
          if (!res) return;
          try {
            await KickPlayer(inst.id, player, res.value);
            showToast(t('players.kickedToast', { name: player }), 'info');
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });

        const banBtn = el('button', { className: 'btn btn-sm btn-danger-outline' }, t('players.ban'));
        banBtn.addEventListener('click', async () => {
          const res = await showPromptDialog({
            title: t('players.banTitle', { name: player }),
            label: t('players.banReasonLabel'),
            initialValue: t('players.banDefault'),
            confirmText: t('players.banConfirm'),
          });
          if (!res) return;
          try {
            await BanPlayer(inst.id, player, res.value);
            showToast(t('players.bannedToast', { name: player }), 'warn');
            await reload();
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });

        onlineListBox.appendChild(
          el(
            'div',
            { className: 'list-row' },
            el(
              'div',
              { className: 'list-left' },
              createPlayerAvatar(player, 30),
              el('div', { className: 'list-main' }, el('span', { className: 'list-title' }, player), el('span', { className: 'list-sub' }, t('players.connectedNow'))),
            ),
            el('div', { className: 'list-actions' }, opBtn, kickBtn, banBtn),
          ),
        );
      }
    }

    const onlineCard = el(
      'div',
      { className: 'card' },
      el(
        'div',
        { className: 'card-header' },
        el('div', { className: 'card-title' }, icon('users', 14), t('players.onlineTitle', { count: online.length })),
      ),
      onlineListBox,
    );

    const wlAddBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('plus', 13), t('common.add'));
    wlAddBtn.addEventListener('click', async () => {
      const res = await showPromptDialog({
        title: t('players.whitelistAddTitle'),
        label: t('players.mcUsernameLabel'),
        placeholder: 'Steve',
        confirmText: t('common.add'),
      });
      if (!res) return;
      try {
        await AddWhitelist(inst.id, res.value);
        showToast(t('players.whitelistAdded', { name: res.value }), 'success');
        await reload();
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const wlBox = el('div', { className: 'list-box' });
    const wl = lists.whitelist || [];
    if (wl.length === 0) {
      wlBox.appendChild(el('div', { className: 'empty-box' }, t('players.whitelistEmpty')));
    } else {
      for (const entry of wl) {
        const name = entry.name || t('players.unknownPlayer');
        const rmBtn = el('button', { className: 'btn btn-sm btn-danger-outline' }, t('common.remove'));
        rmBtn.addEventListener('click', async () => {
          try {
            await RemoveWhitelist(inst.id, entry.name);
            showToast(t('players.whitelistRemoved', { name: entry.name }), 'info');
            await reload();
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });
        wlBox.appendChild(
          el(
            'div',
            { className: 'list-row' },
            el(
              'div',
              { className: 'list-left' },
              createPlayerAvatar(name, 28),
              el(
                'div',
                { className: 'list-main' },
                el('span', { className: 'list-title' }, name),
                entry.uuid ? el('span', { className: 'list-sub' }, entry.uuid) : null,
              ),
            ),
            el('div', { className: 'list-actions' }, rmBtn),
          ),
        );
      }
    }

    const wlCard = el(
      'div',
      { className: 'card' },
      el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, t('players.whitelistTitle', { count: wl.length })), wlAddBtn),
      wlBox,
    );

    const opsAddBtn = el('button', { className: 'btn btn-primary btn-sm' }, icon('plus', 13), t('players.opsAddBtn'));
    opsAddBtn.addEventListener('click', async () => {
      const res = await showPromptDialog({
        title: t('players.opsAddTitle'),
        label: t('players.mcUsernameLabel'),
        placeholder: 'Alex',
        confirmText: t('players.opsAddConfirm'),
      });
      if (!res) return;
      try {
        await AddOp(inst.id, res.value, 4);
        showToast(t('players.opsAdded', { name: res.value }), 'success');
        await reload();
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const opsBox = el('div', { className: 'list-box' });
    const ops = lists.ops || [];
    if (ops.length === 0) {
      opsBox.appendChild(el('div', { className: 'empty-box' }, t('players.opsEmpty')));
    } else {
      for (const entry of ops) {
        const name = entry.name || t('players.unknownPlayer');
        const rmBtn = el('button', { className: 'btn btn-sm btn-danger-outline' }, t('players.opsRemoveBtn'));
        rmBtn.addEventListener('click', async () => {
          try {
            await RemoveOp(inst.id, entry.name);
            showToast(t('players.opsRemoved', { name: entry.name }), 'info');
            await reload();
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });
        opsBox.appendChild(
          el(
            'div',
            { className: 'list-row' },
            el(
              'div',
              { className: 'list-left' },
              createPlayerAvatar(name, 28),
              el(
                'div',
                { className: 'list-main' },
                el('span', { className: 'list-title' }, name),
                el('span', { className: 'list-sub' }, t('players.opsLevel', { level: entry.level || 4 })),
              ),
            ),
            el('div', { className: 'list-actions' }, rmBtn),
          ),
        );
      }
    }

    const opsCard = el(
      'div',
      { className: 'card' },
      el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, t('players.opsTitle', { count: ops.length })), opsAddBtn),
      opsBox,
    );

    const banAddBtn = el('button', { className: 'btn btn-danger-outline btn-sm' }, icon('plus', 13), t('players.bansAddBtn'));
    banAddBtn.addEventListener('click', async () => {
      const res = await showPromptDialog({
        title: t('players.bansAddTitle'),
        label: t('players.bansUserLabel'),
        placeholder: 'Griefer123',
        secondaryLabel: t('players.bansReasonOpt'),
        secondaryPlaceholder: t('players.bansReasonPlaceholder'),
        confirmText: t('players.banConfirm'),
      });
      if (!res) return;
      try {
        await BanPlayer(inst.id, res.value, res.secondary);
        showToast(t('players.bannedToast', { name: res.value }), 'warn');
        await reload();
      } catch (err) {
        showToast(errorMessage(err), 'error');
      }
    });

    const bansBox = el('div', { className: 'list-box' });
    const bans = lists.bannedPlayers || [];
    if (bans.length === 0) {
      bansBox.appendChild(el('div', { className: 'empty-box' }, t('players.bansEmpty')));
    } else {
      for (const entry of bans) {
        const playerName = entry.name || entry.ip || t('players.unknownPlayer');
        const pardonBtn = el('button', { className: 'btn btn-sm btn-ghost' }, t('players.pardonBtn'));
        pardonBtn.addEventListener('click', async () => {
          const ok = await showConfirmDialog({
            title: t('players.pardonTitle'),
            message: t('players.pardonMsg', { name: playerName }),
            confirmText: t('players.pardonBtn'),
          });
          if (!ok.confirmed) return;
          try {
            await PardonPlayer(inst.id, playerName);
            showToast(t('players.pardonedToast', { name: playerName }), 'success');
            await reload();
          } catch (err) {
            showToast(errorMessage(err), 'error');
          }
        });
        bansBox.appendChild(
          el(
            'div',
            { className: 'list-row' },
            el(
              'div',
              { className: 'list-left' },
              createPlayerAvatar(playerName, 28),
              el(
                'div',
                { className: 'list-main' },
                el('span', { className: 'list-title' }, playerName),
                el('span', { className: 'list-sub' }, entry.reason || t('players.bansNoReason')),
              ),
            ),
            el('div', { className: 'list-actions' }, pardonBtn),
          ),
        );
      }
    }

    const bansCard = el(
      'div',
      { className: 'card' },
      el('div', { className: 'card-header' }, el('div', { className: 'card-title' }, t('players.bansTitle', { count: bans.length })), banAddBtn),
      bansBox,
    );

    container.append(onlineCard, el('div', { className: 'grid-2' }, wlCard, opsCard), bansCard);
  };

  await reload();
}
