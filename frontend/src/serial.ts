import { useEffect, useState } from 'react';
import { api, type SerialPort } from './api';

export const portOption = (p: SerialPort): [string, string] => [p.name, [p.name, p.product, p.usb, p.serialNumber].filter(Boolean).join(' · ')];

// Poll only while the chooser is visible. Never redirect a disconnected
// selection to whichever adapter happens to become first.
export function usePorts(active: boolean) {
  const [ports, set] = useState<SerialPort[] | null>(null);
  const [error, fail] = useState('');
  const [revision, bump] = useState(0);
  useEffect(() => {
    if (!active) return;
    let stopped = false, timer = 0;
    async function refresh() {
      try {
        const list = await api.SerialPorts();
        if (!stopped) { set(list ?? []); fail(''); }
      } catch (e) {
        if (!stopped) { set([]); fail((e as Error).message); }
      }
      if (!stopped) timer = window.setTimeout(refresh, 2500);
    }
    void refresh();
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [active, revision]);
  return { ports, error, look: () => bump((i) => i + 1) };
}
