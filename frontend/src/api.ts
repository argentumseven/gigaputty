// Written by internal/gen. Do not edit.
import { call } from './bridge';

export interface AlgorithmCatalog { kex: AlgorithmInfo[] | null; ciphers: AlgorithmInfo[] | null; macs: AlgorithmInfo[] | null; hostKeys: AlgorithmInfo[] | null; }
export interface AlgorithmInfo { name: string; weak: boolean; pq?: boolean; }
export interface AlgorithmSet { kex?: string[]; ciphers?: string[]; macs?: string[]; hostKeys?: string[]; }
export interface Button { id: string; label: string; tooltip?: string; color?: string; action: string; value: string; target?: string; hotkey?: string; confirm?: boolean; }
export interface ButtonBar { id: string; name: string; builtin?: boolean; buttons: Button[] | null; }
export interface Credential { id: string; name: string; username: string; identityFile?: string; }
export interface DeviceCommand { title: string; text: string; }
export interface Entry { name: string; dir?: boolean; link?: boolean; size: number; time: number; mode: string; }
export interface Event { t: number; k: string; d: string; }
export interface ForwardStatus { id: string; name?: string; kind: string; bindHost?: string; bindPort: number; destHost?: string; destPort?: number; manual?: boolean;  listening: string; connections: number; open: number; bytesOut: number; bytesIn: number; lastError?: string; }
export interface GeneratedKey { path: string; publicKey: string; fingerprint: string; }
export interface HelpEntry { syntax: string; text: string; example?: string; result?: string; }
export interface HelpSection { title: string; entries: HelpEntry[] | null; }
export interface HighlightOptions { mode?: string; sets?: RuleSet[]; level?: number; }
export interface HostKey { host: string; type: string; line: string; }
export interface Include { id: string; from?: number; }
export interface Info { protocol: string; remote: string; local?: string; serverVersion?: string; kex?: string; hostKeyAlgo?: string; hostKeySha256?: string; cipherIn?: string; cipherOut?: string; macIn?: string; macOut?: string; banner?: string; weak?: string[]; postQuantum?: boolean; encrypted: boolean; }
export interface Item { kind: string; text?: string; ms?: number; soft?: boolean; depth: number; }
export interface KeepAlive { seconds?: number; send?: string; }
export interface KeySend { chord: string; send: string; }
export interface KnownHost { line: number; hosts: string; keyType: string; sha256: string; }
export interface Listing { path: string; parent: string; entries: Entry[] | null; }
export interface LocalOptions { command?: string; args?: string[]; dir?: string; }
export interface LocalShell { name: string; command: string; args?: string[]; }
export interface LogOptions { auto?: string; path?: string; format?: string; timestamps?: string; overwrite?: string; }
export interface LoginStep { expect: string; send: string; timeoutSec?: number; optional?: boolean; }
export interface Look { format: string; name: string; from?: string; colours: Record<string, string[]> | null; shape?: Record<string, number>; backdrop?: string; glow?: boolean; rules?: Record<string, string[]>; }
export interface MacroPreview { error?: string; questions: Question[] | null; steps: Item[] | null; }
export interface Options { kind: string; dir: string; host?: string; port?: number; user?: string; password?: string; write?: boolean; overwrite?: boolean; minutes?: number; }
export interface PaletteColor { name: string; label: string; dark: string; light: string; changed?: boolean; }
export interface Passwords { login?: string; enable?: string; proxy?: string; }
export interface PatternMatch { line: number; start: number; end: number; groups: string[] | null; names: string[] | null; }
export interface PortForward { id: string; name?: string; kind: string; bindHost?: string; bindPort: number; destHost?: string; destPort?: number; manual?: boolean; }
export interface Proxy { name: string; sessions: string[] | null; }
export interface ProxyOptions { kind?: string; host?: string; port?: number; username?: string; }
export interface Question { label: string; default?: string; choices?: string[]; secret?: boolean; pattern?: string; }
export interface Recording { width: number; height: number; title: string; events: Event[] | null; }
export interface Ref { id: string; level?: number; }
export interface Result { sessions: Session[] | null; bars: ButtonBar[] | null; rules: RuleFile[] | null; hosts: HostKey[] | null; themes: Theme[] | null; proxies: Proxy[] | null; logins: string[] | null; warnings: string[] | null; known: Record<string, string> | null; }
export interface Rule { id: string; name?: string; description?: string; pattern: string; literal?: boolean; matchCase?: boolean; wordMode?: boolean; group?: number; color?: string; background?: string; style?: string; topic?: string; level?: number; disabled?: boolean; set?: string; overridden?: boolean; own?: boolean; layer?: number; silent?: boolean; }
export interface RuleFile { path: string; name: string; }
export interface RuleSet { id: string; level?: number; off?: boolean; }
export interface RuleSets { sets: Set[] | null; palette: PaletteColor[] | null; problems: string[] | null; dir: string; }
export interface SSHOptions { algorithms?: string; custom: AlgorithmSet; identityFiles?: string[]; noAgent?: boolean; noPublicKey?: boolean; forwardAgent?: boolean; forwardX11?: boolean; x11Display?: string; jump?: string[]; forwards?: PortForward[]; command?: string; noPty?: boolean; env?: string[]; }
export interface ScriptFile { path: string; name: string; language: string; about?: string; }
export interface ScriptList { dir: string; files: ScriptFile[] | null; }
export interface SerialOptions { device?: string; baud?: number; dataBits?: number; parity?: string; stopBits?: string; flow?: string; noDtr?: boolean; noRts?: boolean; }
export interface SerialPort { name: string; product?: string; usb?: string; }
export interface ServeEvent { time: number; kind: string; peer: string; action: string; name?: string; size?: number; error?: string; }
export interface ServerStatus { kind: string; dir: string; host?: string; port?: number; user?: string; password?: string; write?: boolean; overwrite?: boolean; minutes?: number;  listening: string; ends?: number; }
export interface ServerView { running: ServerStatus[] | null; log: ServeEvent[] | null; addresses: string[] | null; dir: string; }
export interface Session { id: string; name: string; folder?: string; protocol: string; host?: string; port?: number; username?: string; credentialId?: string; tags?: string[]; notes?: string; color?: string; production?: boolean; ssh: SSHOptions; telnet: TelnetOptions; serial: SerialOptions; local: LocalOptions; proxy: ProxyOptions; terminal: TerminalOptions; highlight: HighlightOptions; logging: LogOptions; loginSteps?: LoginStep[]; keepAlive: KeepAlive; autoReconnect?: boolean; buttonBar?: string; triggers?: string[]; }
export interface SessionPatch { folder?: string; username?: string; credentialId?: string; production?: boolean; buttonBar?: string; algorithms?: string; highlight?: HighlightOptions; autoLog?: string; }
export interface Set { id: string; name: string; description?: string; category?: string; builtin: boolean; wordMode?: boolean; matchCase?: boolean; include?: Include[]; detect?: string; detectOutput?: string; rules: Rule[] | null; samples?: string[]; }
export interface Settings { appearance: string; accent?: string; terminal: TerminalOptions; highlight: HighlightOptions; overAnsi: boolean; logging: LogOptions; algorithms: string; keepAlive: KeepAlive; connectSec: number; copyOnSelect: boolean; rightClick: string; pasteGuard: string; bellStyle: string; confirmClose: boolean; restoreTabs: boolean; scriptDir?: string; pythonPath?: string; keymap?: Record<string, string>; keySends?: KeySend[]; wordChars: string; }
export interface Snippet { id: string; name: string; folder?: string; body: string; tags?: string[]; }
export interface State { version: string; dir: string; settings: Settings; folders: string[] | null; sessions: Session[] | null; credentials: Credential[] | null; bars: ButtonBar[] | null; snippets: Snippet[] | null; triggers: Trigger[] | null; vault: Status; shells: LocalShell[] | null; tabs: TabInfo[] | null; problems: string[] | null; }
export interface Status { mode: string; locked: boolean; items: number; error?: string; }
export interface TabInfo { id: string; session: Session; terminal: TerminalOptions; state: string; status?: string; error?: string; info: Info; detected?: string; logging?: string; since?: number; files: boolean; recording?: boolean; }
export interface TelnetOptions { passive?: boolean; noTlsAuth?: boolean; breakIac?: boolean; }
export interface TerminalOptions { type?: string; encoding?: string; scrollback?: number; fontFamily?: string; fontSize?: number; lineHeight?: number; theme?: string; cursorStyle?: string; cursorBlink?: string; backspace?: string; enterSends?: string; localEcho?: string; implicitCr?: string; charDelayMs?: number; lineDelayMs?: number; promptPattern?: string; timestamps?: string; }
export interface Theme { name: string; colours: Record<string, string> | null; }
export interface Trigger { id: string; name: string; pattern: string; matchCase?: boolean; action: string; value?: string; cooldownSec?: number; disabled?: boolean; }

export const api = {
  Ack: (tab: string, n: number) => call<void>('Ack', [tab, n]),
  AddFolder: (path: string) => call<void>('AddFolder', [path]),
  AddImport: (r: Result, skip: string[], folder: string) => call<void>('AddImport', [r, skip, folder]),
  Algorithms: () => call<AlgorithmCatalog>('Algorithms', []),
  Answer: (id: string, answer: unknown) => call<void>('Answer', [id, answer]),
  CheckAnswer: (pattern: string, answer: string) => call<string>('CheckAnswer', [pattern, answer]),
  ChmodRemote: (tab: string, p: string, octal: string) => call<void>('ChmodRemote', [tab, p, octal]),
  CloseTab: (tab: string) => call<void>('CloseTab', [tab]),
  ConvertKey: (src: string, dst: string, passphrase: string, comment: string) => call<GeneratedKey | null>('ConvertKey', [src, dst, passphrase, comment]),
  DeleteBar: (id: string) => call<void>('DeleteBar', [id]),
  DeleteCredential: (id: string) => call<void>('DeleteCredential', [id]),
  DeleteFolder: (path: string) => call<void>('DeleteFolder', [path]),
  DeleteRemote: (tab: string, paths: string[]) => call<void>('DeleteRemote', [tab, paths]),
  DeleteRule: (set: string, rule: string) => call<void>('DeleteRule', [set, rule]),
  DeleteRuleSet: (id: string) => call<void>('DeleteRuleSet', [id]),
  DeleteSessions: (ids: string[]) => call<void>('DeleteSessions', [ids]),
  DeleteSnippet: (id: string) => call<void>('DeleteSnippet', [id]),
  DeleteTrigger: (id: string) => call<void>('DeleteTrigger', [id]),
  DeviceCommands: (kind: string, tab: string, host: string, file: string) => call<DeviceCommand[]>('DeviceCommands', [kind, tab, host, file]),
  Disconnect: (tab: string) => call<void>('Disconnect', [tab]),
  Download: (tab: string, paths: string[], dir: string, policy: string) => call<void>('Download', [tab, paths, dir, policy]),
  DuplicateRuleSet: (id: string, name: string) => call<string>('DuplicateRuleSet', [id, name]),
  DuplicateSession: (id: string) => call<Session>('DuplicateSession', [id]),
  EditSessions: (ids: string[], p: SessionPatch) => call<void>('EditSessions', [ids, p]),
  ExportRuleSet: (id: string, path: string, format: string) => call<void>('ExportRuleSet', [id, path, format]),
  ExportSessions: (path: string, ids: string[]) => call<void>('ExportSessions', [path, ids]),
  ForgetHost: (line: number, sha256: string) => call<void>('ForgetHost', [line, sha256]),
  GenerateKey: (path: string, kind: string, comment: string, passphrase: string) => call<GeneratedKey | null>('GenerateKey', [path, kind, comment, passphrase]),
  HasPassword: (s: Session) => call<Record<string, boolean>>('HasPassword', [s]),
  ImportFolders: () => call<string[]>('ImportFolders', []),
  ImportRuleSets: (paths: string[], collection: string) => call<string[]>('ImportRuleSets', [paths, collection]),
  ImportSessions: (source: string, path: string) => call<Result>('ImportSessions', [source, path]),
  Input: (tab: string, data: string) => call<void>('Input', [tab, data]),
  InputAll: (tabs: string[], data: string) => call<void>('InputAll', [tabs, data]),
  InstallKey: (tab: string, path: string) => call<void>('InstallKey', [tab, path]),
  JoinLocal: (dir: string, name: string) => call<string>('JoinLocal', [dir, name]),
  KnownHosts: () => call<KnownHost[]>('KnownHosts', []),
  ListLocal: (dir: string) => call<Listing>('ListLocal', [dir]),
  ListRemote: (tab: string, dir: string) => call<Listing>('ListRemote', [tab, dir]),
  MacroHelp: () => call<HelpSection[]>('MacroHelp', []),
  MakeLocalDir: (p: string) => call<void>('MakeLocalDir', [p]),
  MakeRemoteDir: (tab: string, p: string) => call<void>('MakeRemoteDir', [tab, p]),
  NewPassword: () => call<string>('NewPassword', []),
  NewTab: (id: string, s: Session | null) => call<TabInfo>('NewTab', [id, s]),
  Paste: (tab: string, text: string, bracketed: boolean) => call<void>('Paste', [tab, text, bracketed]),
  PickDir: (title: string) => call<string>('PickDir', [title]),
  PickFiles: (title: string, multiple: boolean) => call<string[]>('PickFiles', [title, multiple]),
  PickSave: (title: string, name: string) => call<string>('PickSave', [title, name]),
  PreviewMacro: (text: string, answers: Record<string, string>) => call<MacroPreview>('PreviewMacro', [text, answers]),
  PublicKey: (path: string) => call<string>('PublicKey', [path]),
  ReadRecording: (path: string) => call<Recording | null>('ReadRecording', [path]),
  ReadRemote: (tab: string, p: string) => call<string>('ReadRemote', [tab, p]),
  ReadScript: (path: string) => call<string>('ReadScript', [path]),
  ReceiveFiles: (tab: string, protocol: string, dest: string) => call<void>('ReceiveFiles', [tab, protocol, dest]),
  Record: (tab: string, on: boolean) => call<string>('Record', [tab, on]),
  RenameFolder: (from: string, to: string) => call<void>('RenameFolder', [from, to]),
  RenameRemote: (tab: string, from: string, to: string) => call<void>('RenameRemote', [tab, from, to]),
  ResetRuleSet: (id: string) => call<void>('ResetRuleSet', [id]),
  Resize: (tab: string, cols: number, rows: number) => call<void>('Resize', [tab, cols, rows]),
  RuleSets: () => call<RuleSets>('RuleSets', []),
  Rules: (refs: Ref[]) => call<Rule[]>('Rules', [refs]),
  RunMacro: (tabs: string[], name: string, text: string, selection: string) => call<void>('RunMacro', [tabs, name, text, selection]),
  RunScript: (tab: string, path: string, args: string[]) => call<void>('RunScript', [tab, path, args]),
  SaveBar: (b: ButtonBar) => call<ButtonBar>('SaveBar', [b]),
  SaveCredential: (c: Credential, password: string | null) => call<Credential>('SaveCredential', [c, password]),
  SaveRule: (set: string, r: Rule) => call<string>('SaveRule', [set, r]),
  SaveRuleSet: (s: Set) => call<string>('SaveRuleSet', [s]),
  SaveScript: (path: string, text: string) => call<string>('SaveScript', [path, text]),
  SaveSession: (s: Session, p: Passwords) => call<Session>('SaveSession', [s, p]),
  SaveSettings: (s: Settings) => call<void>('SaveSettings', [s]),
  SaveSnippet: (s: Snippet) => call<Snippet>('SaveSnippet', [s]),
  SaveTheme: (path: string, l: Look) => call<void>('SaveTheme', [path, l]),
  SaveTrigger: (t: Trigger) => call<Trigger>('SaveTrigger', [t]),
  ScpDownload: (tab: string, remote: string, local: string) => call<void>('ScpDownload', [tab, remote, local]),
  ScpUpload: (tab: string, local: string, remote: string) => call<void>('ScpUpload', [tab, local, remote]),
  Scripts: () => call<ScriptList>('Scripts', []),
  SendBreak: (tab: string) => call<void>('SendBreak', [tab]),
  SendFiles: (tab: string, protocol: string, paths: string[]) => call<void>('SendFiles', [tab, protocol, paths]),
  SerialPorts: () => call<SerialPort[]>('SerialPorts', []),
  Servers: () => call<ServerView>('Servers', []),
  SetPaletteColor: (name: string, dark: string, light: string) => call<void>('SetPaletteColor', [name, dark, light]),
  SetUIState: (key: string, v: unknown) => call<void>('SetUIState', [key, v]),
  Start: (tab: string, cols: number, rows: number) => call<void>('Start', [tab, cols, rows]),
  StartLog: (tab: string, path: string, format: string) => call<void>('StartLog', [tab, path, format]),
  StartServer: (o: Options) => call<void>('StartServer', [o]),
  StartTunnel: (tab: string, f: PortForward, save: boolean) => call<void>('StartTunnel', [tab, f, save]),
  State: () => call<State>('State', []),
  StopJob: (id: string) => call<void>('StopJob', [id]),
  StopLog: (tab: string) => call<void>('StopLog', [tab]),
  StopServer: (kind: string) => call<void>('StopServer', [kind]),
  StopTunnel: (tab: string, id: string) => call<void>('StopTunnel', [tab, id]),
  TFTPGet: (host: string, remote: string, local: string) => call<void>('TFTPGet', [host, remote, local]),
  TFTPPut: (host: string, local: string, remote: string) => call<void>('TFTPPut', [host, local, remote]),
  Themes: (path: string) => call<Look[]>('Themes', [path]),
  TryPattern: (pattern: string, text: string) => call<PatternMatch[]>('TryPattern', [pattern, text]),
  Tunnels: (tab: string) => call<ForwardStatus[]>('Tunnels', [tab]),
  UIState: (key: string) => call<unknown>('UIState', [key]),
  Upload: (tab: string, paths: string[], dir: string, policy: string) => call<void>('Upload', [tab, paths, dir, policy]),
  VaultLock: () => call<void>('VaultLock', []),
  VaultPassphrase: (pass: string) => call<void>('VaultPassphrase', [pass]),
  VaultReset: () => call<void>('VaultReset', []),
  VaultStatus: () => call<Status>('VaultStatus', []),
  VaultUnlock: (pass: string) => call<void>('VaultUnlock', [pass]),
  WriteRemote: (tab: string, p: string, old: string, text: string) => call<void>('WriteRemote', [tab, p, old, text]),
};
