// The page of the settings that shows what the program has left on this computer.
import { useEffect, useState } from 'react';
import { api, type Kept } from './api';
import { bytes, copy } from './bridge';
import { attempt, set, toast, useApp } from './state';
import { Btn, Table } from './ui';

/** What it is, how much of it there can be, and what empties it: a question, or the page where it is. */
const kinds: Record<string, { name: string; limit: string; ask?: string; page?: string }> = {
  logs: { name: 'Logs of sessions', limit: 'Until you delete them', page: 'logging' },
  configs: { name: 'Saved configurations', limit: 'Yours' },
  activity: { name: 'Activity log of other tools', limit: '4 MB, then the oldest goes', ask: 'Who started which job, plan or change from here is forgotten.' },
  crashes: { name: 'Reports of crashes', limit: 'The last five', ask: 'They only help to find out why the program ended on its own.' },
  hosts: { name: 'Known hosts', limit: 'Until you forget them', page: 'hosts' },
  authorities: { name: 'Trusted authorities', limit: 'Until you forget them', page: 'authorities' },
  vault: { name: 'Saved passwords', limit: 'Gone with their session', page: 'vault' },
  sessions: { name: 'Sessions and logins', limit: 'Until you delete them' },
  commands: { name: 'Commands of devices', limit: 'Until you purge them', ask: 'Every command that is remembered is destroyed, also in the open sessions, with the key for the files.' },
  recent: { name: 'Recently opened, and the window', limit: 'The last 30 sessions, and 30 addresses that are not saved', ask: 'The list of what you connected to last is forgotten. Saved sessions stay.' },
  other: { name: 'Settings, buttons, rules', limit: 'Until you delete them' },
  python: { name: 'Libraries for Python', limit: 'Until you remove them', page: 'scripts' },
  scripts: { name: 'Your scripts', limit: 'Yours' },
  shared: { name: 'Files of the built-in servers', limit: 'Yours' },
  window: { name: 'Cache of the window', limit: 'Managed by the web view', ask: 'The cache is in use. It will be cleared at the next start. Your saved sessions and vault stay in place.' },
};

export function Storage({ show }: { show: (page: string) => void }) {
  const [list, setList] = useState<Kept[] | null>(null);
  const dir = useApp((s) => s.cfg.dir);
  const days = useApp((s) => s.cfg.settings.keepLogDays);
  const read = () => void attempt(api.Kept()).then((l) => l && setList(l));
  useEffect(read, []);
  if (!list) return null;
  const all = list.reduce((n, x) => n + x.size, 0);
  const open = (page: string) => (page === 'scripts' ? set({ dialog: { kind: 'scripts' } }) : show(page));
  const empty = (x: Kept) => set({ popup: { kind: 'confirm', title: `Empty "${kinds[x.id].name}"?`, text: kinds[x.id].ask!, ok: 'Empty it', danger: true, run: () => void attempt(api.ClearKept(x.id).then(() => true)).then((ok) => ok && (toast(x.id === 'window' ? 'It is emptied at the next start' : 'It is empty now'), read())) } });
  return (
    <>
      <div className="state"><strong>{bytes(all)} on this computer</strong><span className="g">This is all that the program keeps. Key files, revocation lists and downloads are yours: it reads or writes them where you say, and keeps no copy.</span></div>
      <Table
        label="Storage" rows={list} id={(x) => x.id} title={(x) => x.path} height={2000}
        cols={[
          { name: 'What', w: 'minmax(0,1.2fr)', by: (x) => kinds[x.id].name, cell: (x) => kinds[x.id].name },
          { name: 'Entries', w: '58px', num: true, by: (x) => x.count, cell: (x) => (x.id === 'other' || x.id === 'window' ? '' : x.count.toLocaleString()) },
          { name: 'Size', w: '64px', num: true, by: (x) => x.size, cell: (x) => (x.size ? bytes(x.size) : '') },
          { name: 'How long it stays', w: 'minmax(0,1fr)', cell: (x) => <span className="g">{x.next ? 'Emptied at the next start' : x.id === 'logs' && days ? `${days} days` : kinds[x.id].limit}</span> },
          { name: '', w: '76px', cell: (x) => <span className="acts">{kinds[x.id].ask ? <Btn label={`Empty ${kinds[x.id].name}`} disabled={x.next || (x.id !== 'commands' && !(x.count || x.size))} onClick={() => empty(x)}>Empty…</Btn> : kinds[x.id].page ? <Btn label={`Show ${kinds[x.id].name}`} onClick={() => open(kinds[x.id].page!)}>Show</Btn> : null}</span> },
        ]}
      />
      <span className="g">To remove every trace, close the program and delete this folder{list[0].path.startsWith(dir) ? '' : ' and the one of the logs'}. <button type="button" className="a" onClick={() => void copy([dir, ...(list[0].path.startsWith(dir) ? [] : [list[0].path])].join('\n')).then(() => toast('Copied'))}>Copy {list[0].path.startsWith(dir) ? 'its path' : 'both paths'}</button></span>
    </>
  );
}
