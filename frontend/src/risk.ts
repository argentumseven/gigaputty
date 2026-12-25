// What a text would do when it is sent, as far as that can be seen from outside.

export interface Risk { why: string; text: string }

const rest = String.raw`[^\r\n]*`;
const dangers: [RegExp, string][] = ([
  [String.raw`(?:do +)?reload(?! *(?:cancel|\?))\b`, 'restarts the device'],
  [String.raw`(?:sudo +)?(?:shutdown +(?:/|-|now|\d|\+)|reboot|poweroff|halt|init +[06])\b`, 'shuts down or restarts the system'],
  [String.raw`(?:run +)?request +(?:system|vmhost|chassis) +(?:reboot|halt|power-off|zeroize|software|cb)\b`, 'restarts or changes the device'],
  [String.raw`(?:write +erase|erase +\S|format +\S|delete +\S|squeeze +\S|factory-reset)`, 'deletes files or the configuration'],
  [String.raw`(?:execute +(?:factoryreset|reboot|shutdown|formatlogdisk))\b`, 'restarts or resets the device'],
  [String.raw`no +(?:router|vlan|interface|ip +(?:address|route|routing)|vrf|aaa|username|switchport)\b`, 'removes configuration'],
  [String.raw`default +interface\b`, 'removes the configuration of an interface'],
  [String.raw`(?:interface +\S+[\r\n]+(?:[^\r\n]*[\r\n]+)*? *)?shutdown *(?:[\r\n]|$)`, 'shuts down an interface or the system'],
  [String.raw`clear +(?:ip +)?(?:bgp|ospf|crypto|arp|mac)\b`, 'interrupts connections'],
  [String.raw`debug +(?:all|ip +packet)\b`, 'can overload the device'],
  [String.raw`(?:sudo +)?rm +(?:-\S+ +)*-\S*[rf]`, 'deletes files without asking'],
  [String.raw`(?:sudo +)?(?:mkfs\S*|wipefs|fdisk|parted|dd +\S*(?:if|of)=)`, 'overwrites a disk'],
  [String.raw`(?:sudo +)?(?:systemctl +(?:stop|disable|mask|restart|poweroff|reboot)|service +\S+ +(?:stop|restart))\b`, 'stops a service'],
  [String.raw`(?:sudo +)?(?:iptables +-[FX]|nft +flush|ufw +(?:disable|reset))\b`, 'removes firewall rules'],
  [String.raw`(?:sudo +)?(?:kill +-9|killall|pkill)\b`, 'ends programs'],
  [String.raw`(?:Remove|Clear|Format|Reset|Uninstall|Disable)-\w+`, 'removes or resets something'],
  [String.raw`(?:Stop|Restart)-(?:Computer|Service|VM|Process)\b`, 'stops or restarts something'],
  [String.raw`(?:del|erase|rd|rmdir) +/[a-z]`, 'deletes files without asking'],
  [String.raw`(?:diskpart|bcdedit|reg +delete)\b`, 'changes the system'],
  [String.raw`(?:drop +(?:table|database|schema)|truncate +table)\b`, 'deletes data'],
] as [string, string][]).map(([p, why]) => [new RegExp(`^(${p})${rest}`, 'im'), why]);

/** The commands in a text that interrupt or delete something. */
export function risksOf(text: string): Risk[] {
  const plain = lines(text).join('\n');
  const out: Risk[] = [];
  for (const [re, why] of dangers) {
    const m = re.exec(plain);
    if (m && !out.some((r) => r.why === why)) out.push({ why, text: m[0].trim().split('\n').pop()!.slice(0, 80) });
  }
  return out;
}

/** The commands in a text or macro, without what only waits or asks. */
const lines = (text: string) => text.replace(/\{\{(?:wait|sleep|if|for|else|end)[^}]*\}\}/g, '').split(/\\r|\\n|[\r\n]|&&|\|\||;/).map((l) => l.trim()).filter(Boolean);

const reads = /^(?:do +|run +|sudo +)?(?:show|sh|display|ping|traceroute|tracert|terminal +(?:length|width|pager)|no +page|set +cli +screen-\w+|get|Get-\w+|Test-\w+|Resolve-\w+|df|free|uptime|who|w|ps|ss|hostname|whoami|date|id|uname|ls|dir|cat|tail|head|grep|ipconfig|systemctl +(?:status|--failed|is-active|list-units))\b/i;
const filters = /^(?:include|exclude|begin|section|count|match|except|find|last|no-more|display|inc?|exc?|i|e|b|s|grep|egrep|sort|uniq|head|tail|wc|cut|less|more|column|jq|findstr|Select-String|Sort-Object|Select-Object|Where-Object|Measure-Object|Format-(?:Table|List)|select|where|sort|ft|fl)\b/i;
/** Whether every command of a text only looks at something. */
export function onlyReads(text: string): boolean {
  const all = lines(text).map((l) => l.replace(/\{\{[^}]*\}\}/g, 'x'));
  return all.length > 0 && all.every((l) => {
    const [first, ...rest] = l.split('|').map((x) => x.trim());
    return !/[>`&]|\$\(|-exec|-delete/.test(l) && reads.test(first) && rest.every((x) => filters.test(x));
  });
}

const odd = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/g;
const hidden = /[\u00ad\u061c\u180e\u200b\u200e\u200f\u202a-\u202e\u2060-\u2069\ufeff]|[\u{e0000}-\u{e007f}]/gu;
export interface Checked { text: string; controls: number; hidden: number }
/** Takes out what must not reach a terminal from the clipboard: control characters, and characters that cannot be seen. */
export function clean(text: string): Checked {
  const controls = text.match(odd)?.length ?? 0;
  const unseen = text.match(hidden)?.length ?? 0;
  return { text: text.replace(/\r\n?/g, '\n').replace(odd, '').replace(hidden, ''), controls, hidden: unseen };
}

/** A macro as a person reads it. */
export const readable = (macro: string) => macro.replace(/\\r/g, '\n').replace(/\\n/g, '\n').replace(/\\t/g, '\t').replace(/\\x03/g, '^C').replace(/\\x1a/gi, '^Z').replace(/\{\{sleep:(\d+)\}\}/g, (_, n) => `(waits ${n / 1000} s)`).replace(/\n$/, '');
