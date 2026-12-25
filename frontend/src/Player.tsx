// Plays a recorded session.
import { Terminal } from '@xterm/xterm';
import { useEffect, useRef, useState } from 'react';
import { fontStack } from './fonts';
import { api, type Recording } from './api';
import { attempt, get, set, termModeOf } from './state';
import { xtermTheme } from './themes';
import { Btn, Modal, Range, Seg } from './ui';

const clock = (t: number) => `${Math.floor(t / 60)}:${String(Math.floor(t % 60)).padStart(2, '0')}`;

export function Player({ path }: { path: string }) {
  const box = useRef<HTMLDivElement>(null);
  const term = useRef<Terminal>(null);
  const at = useRef({ time: 0, next: 0 });
  const [r, setR] = useState<Recording | null>(null);
  const [time, setTime] = useState(0);
  const [playing, setPlaying] = useState(true);
  const [speed, setSpeed] = useState<'1' | '2' | '4' | '16'>('1');
  const [short, setShort] = useState(true);
  const close = () => set({ dialog: null });
  const events = r?.events ?? [];
  const end = events.at(-1)?.t ?? 0;

  useEffect(() => {
    void attempt(api.ReadRecording(path)).then((x) => (x ? setR(x) : close()));
  }, [path]);
  useEffect(() => {
    if (!r || !box.current) return;
    const s = get();
    const t = new Terminal({ cols: r.width || 80, rows: r.height || 24, disableStdin: true, scrollback: 5000, fontSize: Math.min(13, Math.max(7, Math.floor(900 / (r.width || 80) / 0.6))), fontFamily: fontStack(s.cfg.settings.terminal.fontFamily), theme: xtermTheme(s.look.theme, s.look.custom, termModeOf(s)) });
    t.open(box.current);
    term.current = t;
    return () => t.dispose();
  }, [r]);

  /** Shows the recording as it was at this time. */
  const go = (to: number) => {
    const t = term.current;
    if (!t) return;
    if (to < at.current.time) (t.reset(), t.resize(r!.width || 80, r!.height || 24), (at.current.next = 0));
    let out = '';
    for (; at.current.next < events.length && events[at.current.next].t <= to; at.current.next++) {
      const e = events[at.current.next];
      if (e.k === 'o') out += e.d;
      const size = e.k === 'r' && /^(\d+)x(\d+)$/.exec(e.d);
      if (size) (t.write(out), (out = ''), t.resize(+size[1], +size[2]));
    }
    if (out) t.write(out);
    at.current.time = to;
    setTime(to);
  };
  useEffect(() => {
    if (!r || !playing) return;
    const id = window.setInterval(() => {
      let to = at.current.time + 0.04 * +speed;
      const next = events[at.current.next];
      if (short && next && next.t - at.current.time > 2) to = Math.max(to, next.t - 1); // skip long pauses
      go(Math.min(to, end));
      if (to >= end) setPlaying(false);
    }, 40);
    return () => clearInterval(id);
  }, [r, playing, speed, short]);

  return (
    <Modal width={1000} title={r?.title || path.split(/[\\/]/).pop()!} onClose={close} foot={<Btn onClick={close}>Close</Btn>}>
      <div style={{ overflow: 'auto', background: 'var(--term)', padding: 8, borderRadius: 'min(var(--r),7px)', minHeight: 200, maxHeight: '62vh' }}><div ref={box} /></div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
        <Btn pri style={{ width: 76, justifyContent: 'center' }} onClick={() => (!playing && time >= end && go(0), setPlaying(!playing))}>{playing ? 'Pause' : 'Play'}</Btn>
        <span style={{ flex: '1 1 200px' }}><Range label="Position" min={0} max={Math.max(1, Math.ceil(end))} value={Math.round(time)} onChange={(v) => go(Math.min(v, end))} /></span>
        <span className="g m" style={{ fontSize: 12.5 }}>{clock(time)} of {clock(end)}</span>
        <Seg label="Speed" value={speed} onChange={setSpeed} options={[['1', '1×'], ['2', '2×'], ['4', '4×'], ['16', '16×']]} />
        <Seg label="Pauses" value={short ? 'short' : 'full'} onChange={(v) => setShort(v === 'short')} options={[['short', 'Skip pauses'], ['full', 'Real time']]} />
      </div>
    </Modal>
  );
}
