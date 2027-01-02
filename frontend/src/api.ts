// Written by internal/gen. Do not edit.
import { call } from './bridge';

export interface APIChange { on?: boolean; port?: number; open?: boolean; read?: boolean; send?: boolean; files?: boolean; }
export interface APIView { on: boolean; port?: number; open: boolean; read: boolean; send: boolean; files: boolean; hash?: string;  token: boolean; address: string; problem?: string; }
export interface Activity { time: string; source: string; what: string; target?: string; result?: string; failed?: boolean; }
export interface Address { ip: string; name: string; }
export interface AlgorithmCatalog { kex: AlgorithmInfo[] | null; ciphers: AlgorithmInfo[] | null; macs: AlgorithmInfo[] | null; hostKeys: AlgorithmInfo[] | null; }
export interface AlgorithmInfo { name: string; weak: boolean; pq?: boolean; }
export interface AlgorithmSet { kex?: string[]; ciphers?: string[]; macs?: string[]; hostKeys?: string[]; }
export interface Answer { status: number; text: string; ms: number; type: string; body: string; cut?: boolean; }
export interface Attribute { name: string; values: string[] | null; }
export interface AuthorityOptions { system?: boolean; lists?: string; needList?: boolean; }
export interface AutomationAttribute { name: string; before?: string; after?: string; secret?: boolean; unknown?: boolean; }
export interface AutomationQuestion { variable: string; label: string; about?: string; kind: string; choices?: string[]; default?: string; required?: boolean; password?: boolean; }
export interface AutomationView { schedules: boolean; connections: ConnectionView[] | null; requests: RequestView[] | null; api: APIView; wsl: boolean; problem?: string; }
export interface Button { id: string; label: string; tooltip?: string; color?: string; action: string; value: string; target?: string; hotkey?: string; ask?: string; confirm?: boolean; }
export interface ButtonBar { id: string; name: string; group?: string; builtin?: boolean; buttons: Button[] | null; }
export interface Change { address: string; action: string; state: string; id?: string; seconds?: number; attributes?: AutomationAttribute[]; problems?: Problem[]; }
export interface CodePreview { code: string; until: number; name?: string; issuer?: string; }
export interface Commands { list: Typed[] | null; unsaved?: string; }
export interface ConfigPlan { commands: string; path: string; exists: string; last?: string; }
export interface ConfigSaved { path: string; lines: number; text: string; before?: string; beforePath?: string; beforeAt?: string; ignore: string; }
export interface Connection { id: string; kind: string; name: string; url?: string; username?: string; method?: string; org?: string; namespace?: string; regions?: string; profile?: string; dir?: string; inventory?: string; tool?: string; on?: string; config?: string; context?: string; refreshMin?: number; fills?: Fill[]; logins?: Login[]; }
export interface ConnectionView { id: string; kind: string; name: string; url?: string; username?: string; method?: string; org?: string; namespace?: string; regions?: string; profile?: string; dir?: string; inventory?: string; tool?: string; on?: string; config?: string; context?: string; refreshMin?: number; fills?: Fill[]; logins?: Login[];  secret: boolean; health: Health; found: number; looked?: string; counts: number[] | null; }
export interface Credential { id: string; name: string; username: string; identityFile?: string; storeKey?: string; }
export interface CredentialStore { name: string; works: boolean; problem?: string; }
export interface Detail { output: string; report?: Report; }
export interface DeviceCommand { title: string; text: string; }
export interface DeviceHistory { entries: Typed[] | null; }
export interface EarlierCommands { visits: Visit[] | null; damaged?: number; }
export interface Entry { name: string; dir?: boolean; link?: boolean; size: number; time: number; mode: string; }
export interface Event { t: number; k: string; d: string; }
export interface Explored { total: number; counts: number[] | null; samples: string[][] | null; attributes: Attribute[] | null; }
export interface Fill { folder: string; filter: string; address?: string; protocol?: string; port?: number; username?: string; credentialId?: string; ruleSet?: string; buttonBar?: string; production?: boolean; criticality?: number; }
export interface ForwardStatus { id: string; name?: string; kind: string; bindHost?: string; bindPort: number; destHost?: string; destPort?: number; manual?: boolean;  listening: string; connections: number; open: number; bytesOut: number; bytesIn: number; lastError?: string; }
export interface GeneratedKey { path: string; publicKey: string; fingerprint: string; }
export interface Header { name: string; value: string; }
export interface Health { state: string; text: string; }
export interface HelpEntry { syntax: string; text: string; example?: string; result?: string; }
export interface HelpSection { title: string; entries: HelpEntry[] | null; }
export interface HighlightOptions { mode?: string; sets?: RuleSet[]; level?: number; subjects?: RuleSet[]; }
export interface HistoryPlan { sources: Source[] | null; why?: string; unsure?: boolean; }
export interface HostKey { host: string; type: string; line: string; }
export interface HostResult { name: string; state: string; changed: number; steps: Step[] | null; }
export interface Include { id: string; from?: number; }
export interface Info { peer?: string; protocol: string; remote: string; local?: string; serverVersion?: string; kex?: string; hostKeyAlgo?: string; hostKeySha256?: string; cipherIn?: string; cipherOut?: string; macIn?: string; macOut?: string; banner?: string; weak?: string[]; postQuantum?: boolean; encrypted: boolean; }
export interface Item { kind: string; text?: string; ms?: number; soft?: boolean; depth: number; }
export interface KeepAlive { seconds?: number; send?: string; }
export interface Kept { id: string; path: string; count: number; size: number; next?: boolean; }
export interface Known { name: string; addr?: string; }
export interface KnownHost { line: number; hosts: string; keyType: string; sha256: string; authority?: boolean; revoked?: boolean; note?: string; }
export interface KubeOptions { on?: string; tool?: string; config?: string; context?: string; namespace: string; workload: string; selector?: string; show?: string; image?: string; port?: number; bind?: number; }
export interface KubeTargets { sessions: Session[] | null; doubt?: string; }
export interface KubeText { command: string; things: KubeThing[] | null; set?: boolean; }
export interface KubeThing { kind: string; name: string; end?: boolean; namespace?: string; state?: string; ready?: number; want?: number; restarts?: number; ports?: number[]; hosts?: string[]; }
export interface Launch { template: string; hosts: string[] | null; all: boolean; dryRun: boolean; diff: boolean; answers: Record<string, string> | null; }
export interface Library { name: string; version: string; was?: string; wanted: boolean; neededBy?: string[]; summary?: string; author?: string; page?: string; hash?: string; }
export interface LibraryPlan { id: string; items: Library[] | null; }
export interface Listing { path: string; parent: string; entries: Entry[] | null; }
export interface LocalOptions { command?: string; args?: string[]; dir?: string; }
export interface LocalShell { name: string; command: string; args?: string[]; }
export interface LogFile { path: string; session: string; time: string; size: number; open: boolean; }
export interface LogOptions { auto?: string; path?: string; format?: string; timestamps?: string; overwrite?: string; }
export interface LogStart { path: string; format: string; timestamps: string; exists: string; }
export interface Login { folder: string; kind: string; path: string; field?: string; username?: string; keepMin?: number; valid?: string; }
export interface LoginStep { expect: string; send: string; timeoutSec?: number; optional?: boolean; }
export interface Logs { files: LogFile[] | null; activity: number; folder: string; }
export interface Look { format: string; name: string; from?: string; colors: Record<string, string[]> | null; colours?: Record<string, string[]>; shape?: Record<string, number>; backdrop?: string; glow?: boolean; rules?: Record<string, string[]>; }
export interface MacroPreview { error?: string; questions: Question[] | null; steps: Item[] | null; }
export interface MacroTarget { guarded?: boolean; tab: string; generation: number; operation: string; }
export interface Options { kind: string; dir: string; host?: string; port?: number; user?: string; password?: string; write?: boolean; overwrite?: boolean; limitGB?: number; minutes?: number; oldAlgorithms?: boolean; legacyPeer?: string; certFile?: string; keyFile?: string; }
export interface Output { name: string; value: string; secret?: boolean; hosts: Known[] | null; }
export interface PaceInfo { pace: string; console: boolean; perSecond?: number; }
export interface PaletteColor { name: string; label: string; dark: string; light: string; changed?: boolean; }
export interface Passwords { login?: string; enable?: string; proxy?: string; code?: string; }
export interface Past { id: string; kind?: string; state: string; text: string; by?: string; at?: string; seconds?: number; }
export interface PatternMatch { line: number; start: number; end: number; groups: string[] | null; names: string[] | null; }
export interface Plan { run: string; state: string; text: string; add: number; change: number; destroy: number; import: number; known: boolean; apply: boolean; discard: boolean; output: string; outputs: Output[] | null; }
export interface Policy { source: string; off: string[] | null; problem?: string; }
export interface PortForward { id: string; name?: string; kind: string; bindHost?: string; bindPort: number; destHost?: string; destPort?: number; manual?: boolean; }
export interface Preview { id: string; items: string[] | null; conflicts: string[] | null; }
export interface Problem { warning?: boolean; summary: string; detail?: string; where?: string; code?: string; }
export interface Protection { passphrase: string; bound: boolean; }
export interface Proxy { name: string; sessions: string[] | null; }
export interface ProxyOptions { kind?: string; host?: string; port?: number; username?: string; }
export interface PythonInfo { path: string; version: string; problem?: string; dir: string; fetch?: string; packages: Library[] | null; }
export interface Question { label: string; default?: string; choices?: string[]; secret?: boolean; pattern?: string; }
export interface Rating { ok: boolean; share: number; text: string; hint?: string; }
export interface Reason { title: string; text?: string; log?: boolean; }
export interface Recent { id?: string; session?: Session; at: string; }
export interface Recording { width: number; height: number; title: string; events: Event[] | null; }
export interface Ref { id: string; level?: number; }
export interface RemoteFile { path: string; size: number; dir: boolean; }
export interface Report { hosts?: HostResult[]; changes?: Change[]; problems?: Problem[]; applied?: boolean; notes?: string[]; }
export interface Request { id: string; name: string; method: string; url: string; headers?: Header[]; body?: string; auth?: string; authName?: string; confirm?: boolean; }
export interface RequestView { id: string; name: string; method: string; url: string; headers?: Header[]; body?: string; auth?: string; authName?: string; confirm?: boolean;  secret: boolean; }
export interface Result { sessions: Session[] | null; bars: ButtonBar[] | null; rules: RuleFile[] | null; hosts: HostKey[] | null; themes: Theme[] | null; proxies: Proxy[] | null; logins: string[] | null; warnings: string[] | null; known: Record<string, string> | null; }
export interface RevocationList { sha256?: string; file: string; issuer?: string; entries: number; until?: number; old?: boolean; problem?: string; }
export interface Rule { id: string; name?: string; description?: string; pattern: string; literal?: boolean; matchCase?: boolean; wordMode?: boolean; group?: number; color?: string; background?: string; style?: string; topic?: string; level?: number; disabled?: boolean; set?: string; overridden?: boolean; own?: boolean; layer?: number; silent?: boolean; }
export interface RuleFile { path: string; name: string; }
export interface RuleSet { id: string; level?: number; off?: boolean; own?: boolean; }
export interface RuleSets { sets: Set[] | null; palette: PaletteColor[] | null; problems: string[] | null; dir: string; }
export interface SSHOptions { algorithms?: string; custom: AlgorithmSet; allow?: string[]; identityFiles?: string[]; certificates?: string[]; x509?: string; storeKey?: string; sendCodes?: boolean; noAgent?: boolean; noPublicKey?: boolean; forwardAgent?: boolean; forwardX11?: boolean; x11Display?: string; jump?: string[]; forwards?: PortForward[]; command?: string; noPty?: boolean; env?: string[]; }
export interface SavedSecret { key: string; kind: string; for: string; gone: boolean; }
export interface ScriptFile { path: string; name: string; language: string; about?: string; }
export interface ScriptList { dir: string; files: ScriptFile[] | null; }
export interface Secret { key: string; value: string; size: number; text: boolean; }
export interface SerialOptions { device?: string; baud?: number; dataBits?: number; parity?: string; stopBits?: string; flow?: string; noDtr?: boolean; noRts?: boolean; }
export interface SerialPort { serialNumber?: string; name: string; product?: string; usb?: string; }
export interface ServeEvent { time: number; kind: string; peer: string; action: string; name?: string; size?: number; level?: number; error?: string; }
export interface ServerStatus { kind: string; dir: string; host?: string; port?: number; user?: string; password?: string; write?: boolean; overwrite?: boolean; limitGB?: number; minutes?: number; oldAlgorithms?: boolean; legacyPeer?: string; certFile?: string; keyFile?: string;  remaining: number; listening: string; fingerprint?: string; certificate?: string; ends?: number; }
export interface ServerView { running: ServerStatus[] | null; log: ServeEvent[] | null; addresses: Address[] | null; dir: string; }
export interface Service { Name: string; IP: string; Ports: ServicePort[] | null; Fits: boolean; }
export interface ServicePort { Port: number; Name: string; }
export interface Session { id: string; name: string; folder?: string; protocol: string; host?: string; port?: number; username?: string; credentialId?: string; tags?: string[]; notes?: string; color?: string; production?: boolean; criticality?: number; ssh: SSHOptions; telnet: TelnetOptions; serial: SerialOptions; local: LocalOptions; kube?: KubeOptions; proxy: ProxyOptions; terminal: TerminalOptions; highlight: HighlightOptions; logging: LogOptions; loginSteps?: LoginStep[]; keepAlive: KeepAlive; autoReconnect?: boolean; buttonBar?: string; triggers?: string[]; source?: string; }
export interface SessionPatch { folder?: string; username?: string; credentialId?: string; production?: boolean; color?: string; criticality?: number; buttonBar?: string; algorithms?: string; highlight?: HighlightOptions; autoLog?: string; }
export interface Set { id: string; name: string; description?: string; category?: string; builtin: boolean; wordMode?: boolean; matchCase?: boolean; include?: Include[]; detect?: string; detectOutput?: string; rules: Rule[] | null; samples?: string[]; }
export interface Settings { appearance: string; accent?: string; terminal: TerminalOptions; highlight: HighlightOptions; overAnsi: boolean; logging: LogOptions; algorithms: string; authorities: AuthorityOptions; keepAlive: KeepAlive; connectSec: number; copyOnSelect: boolean; kubeImage?: string; rightClick: string; middleClick: string; pasteGuard: string; pasteEnter: boolean; bellStyle: string; confirmClose: boolean; onEnd: string; restoreTabs: boolean; scriptDir?: string; pythonPath?: string; keymap?: Record<string, string>; wordChars: string; vaultLockMin: number; keepLogDays?: number; }
export interface Snippet { id: string; name: string; folder?: string; body: string; tags?: string[]; }
export interface Source { name: string; note: string; command: string; }
export interface State { version: string; dir: string; settings: Settings; folders: string[] | null; sessions: Session[] | null; credentials: Credential[] | null; bars: ButtonBar[] | null; snippets: Snippet[] | null; triggers: Trigger[] | null; vault: Status; shells: LocalShell[] | null; tabs: TabInfo[] | null; recent: Recent[] | null; problems: string[] | null; policy: Policy; }
export interface Status { mode: string; bound?: boolean; locked: boolean; weak?: boolean; items: number; error?: string; }
export interface Step { name: string; play?: string; module?: string; state: string; seconds?: number; hidden?: boolean; message?: string; diff?: string; sent?: string[]; output?: string; errors?: string; code?: number; rest?: string; items?: Step[]; }
export interface StoreCertificate { id: string; subject: string; issuer: string; until: number; expired?: boolean; keyType: string; publicKey: string; card?: boolean; x509?: boolean; }
export interface TabInfo { productionCheck?: string; private?: boolean; temporary?: boolean; generation: number; pending?: Session; deleted?: boolean; endpoint: string; id: string; session: Session; terminal: TerminalOptions; state: string; status?: string; hint?: boolean; error?: string; info: Info; detected?: string; bar?: string; logging?: string; since?: number; files: boolean; recording?: boolean; ended?: boolean; commands: string; }
export interface TelnetOptions { legacyTls?: boolean; passive?: boolean; noTlsAuth?: boolean; breakIac?: boolean; }
export interface Template { id: string; name: string; about?: string; playbook?: string; state?: string; text?: string; at?: string; url?: string; dryRun: boolean; limit: boolean; diff: boolean; always?: string; checks?: boolean; }
export interface TemplateDetail { id: string; name: string; about?: string; playbook?: string; state?: string; text?: string; at?: string; url?: string; dryRun: boolean; limit: boolean; diff: boolean; always?: string; checks?: boolean;  questions: AutomationQuestion[] | null; hosts: Known[] | null; }
export interface TerminalOptions { type?: string; encoding?: string; scrollback?: number; fontFamily?: string; fontSize?: number; lineHeight?: number; letterSpacing?: number; theme?: string; cursorStyle?: string; cursorBlink?: string; backspace?: string; enterSends?: string; localEcho?: string; implicitCr?: string; charDelayMs?: number; lineDelayMs?: number; pace?: string; promptPattern?: string; timestamps?: string; commands?: string; }
export interface TextFile { name: string; text: string; }
export interface Theme { name: string; colors: Record<string, string> | null; }
export interface Trigger { id: string; name: string; pattern: string; matchCase?: boolean; action: string; value?: string; cooldownSec?: number; disabled?: boolean; }
export interface Trouble { pods: string[] | null; reasons: Reason[] | null; }
export interface Typed { command: string; user?: string; host?: string; level?: string; path?: string[]; known?: boolean; dir?: string; at?: number; when?: string; refused?: string; cut?: boolean; origin?: number; rowsBack?: number; hidden?: boolean; shell?: boolean; }
export interface Version { number: number; at: string; text: string; }
export interface Visit { tab: string; list: Typed[] | null; }
export interface Workspace { id: string; name: string; state: string; text: string; at?: string; url?: string; }
export interface X509Authority { id: string; subject: string; issuer: string; until: number; expired?: boolean; }

export const api = {
  Ack: (tab: string, n: number) => call<void>('Ack', [tab, n]),
  Active: () => call<void>('Active', []),
  ActivityLog: (n: number) => call<Activity[]>('ActivityLog', [n]),
  AddAuthority: (patterns: string, key: string) => call<void>('AddAuthority', [patterns, key]),
  AddFolder: (path: string) => call<void>('AddFolder', [path]),
  AddImport: (r: Result, skip: string[], folder: string) => call<void>('AddImport', [r, skip, folder]),
  AddX509Authority: (path: string) => call<number>('AddX509Authority', [path]),
  Algorithms: () => call<AlgorithmCatalog>('Algorithms', []),
  Answer: (id: string, answer: unknown) => call<void>('Answer', [id, answer]),
  ApplyExchange: (id: string, undo: boolean) => call<void>('ApplyExchange', [id, undo]),
  ApplyPlan: (id: string, workspace: string, name: string, plan: string, typed: string) => call<string>('ApplyPlan', [id, workspace, name, plan, typed]),
  AskHistory: (tab: string, command: string, sure: boolean) => call<DeviceHistory | null>('AskHistory', [tab, command, sure]),
  Automation: () => call<AutomationView>('Automation', []),
  Certificates: () => call<StoreCertificate[]>('Certificates', []),
  ChangeSettings: (previous: Settings, s: Settings) => call<void>('ChangeSettings', [previous, s]),
  CheckAnswer: (pattern: string, answer: string) => call<string>('CheckAnswer', [pattern, answer]),
  CheckConnection: (id: string, quiet: boolean) => call<string>('CheckConnection', [id, quiet]),
  ChmodRemote: (tab: string, p: string, octal: string) => call<void>('ChmodRemote', [tab, p, octal]),
  ClearActivity: () => call<void>('ClearActivity', []),
  ClearKept: (id: string) => call<void>('ClearKept', [id]),
  ClearOutput: (tab: string) => call<void>('ClearOutput', [tab]),
  CloseTab: (tab: string) => call<void>('CloseTab', [tab]),
  Commands: (tab: string) => call<Commands>('Commands', [tab]),
  ConnectOnce: (s: Session, p: Passwords, privateTab: boolean) => call<TabInfo>('ConnectOnce', [s, p, privateTab]),
  ConvertKey: (src: string, dst: string, passphrase: string, comment: string) => call<GeneratedKey | null>('ConvertKey', [src, dst, passphrase, comment]),
  DeleteBar: (id: string) => call<void>('DeleteBar', [id]),
  DeleteConnection: (id: string) => call<void>('DeleteConnection', [id]),
  DeleteCredential: (id: string) => call<void>('DeleteCredential', [id]),
  DeleteFolder: (path: string) => call<void>('DeleteFolder', [path]),
  DeleteLogs: (paths: string[]) => call<number>('DeleteLogs', [paths]),
  DeleteRemote: (tab: string, paths: string[]) => call<void>('DeleteRemote', [tab, paths]),
  DeleteRequest: (id: string) => call<void>('DeleteRequest', [id]),
  DeleteRule: (set: string, rule: string) => call<void>('DeleteRule', [set, rule]),
  DeleteRuleSet: (id: string) => call<void>('DeleteRuleSet', [id]),
  DeleteScript: (path: string) => call<void>('DeleteScript', [path]),
  DeleteSecrets: (keys: string[]) => call<void>('DeleteSecrets', [keys]),
  DeleteSessions: (ids: string[]) => call<void>('DeleteSessions', [ids]),
  DeleteSnippet: (id: string) => call<void>('DeleteSnippet', [id]),
  DeleteTrigger: (id: string) => call<void>('DeleteTrigger', [id]),
  DeviceCommands: (kind: string, tab: string, host: string, file: string) => call<DeviceCommand[]>('DeviceCommands', [kind, tab, host, file]),
  DiscardPlan: (id: string, workspace: string, name: string, plan: string) => call<void>('DiscardPlan', [id, workspace, name, plan]),
  Disconnect: (tab: string) => call<void>('Disconnect', [tab]),
  Download: (tab: string, paths: string[], dir: string, policy: string) => call<void>('Download', [tab, paths, dir, policy]),
  DuplicateRuleSet: (id: string, name: string) => call<string>('DuplicateRuleSet', [id, name]),
  DuplicateSession: (id: string) => call<Session>('DuplicateSession', [id]),
  EarlierCommands: (tab: string) => call<EarlierCommands>('EarlierCommands', [tab]),
  EditSessions: (ids: string[], p: SessionPatch) => call<void>('EditSessions', [ids, p]),
  Explore: (id: string, fills: Fill[], fresh: boolean) => call<Explored>('Explore', [id, fills, fresh]),
  ExportCSV: (path: string, ids: string[], notes: boolean) => call<void>('ExportCSV', [path, ids, notes]),
  ExportRuleSet: (id: string, path: string, format: string) => call<void>('ExportRuleSet', [id, path, format]),
  ExportSessions: (path: string, ids: string[]) => call<void>('ExportSessions', [path, ids]),
  FindRemote: (tab: string, p: string, read: boolean) => call<RemoteFile>('FindRemote', [tab, p, read]),
  Fonts: () => call<string[]>('Fonts', []),
  ForgetHost: (row: KnownHost) => call<void>('ForgetHost', [row]),
  ForgetHosts: (authorities: boolean) => call<number>('ForgetHosts', [authorities]),
  ForgetRecent: (list: Session[]) => call<void>('ForgetRecent', [list]),
  ForgetX509Authority: (id: string) => call<void>('ForgetX509Authority', [id]),
  GenerateKey: (path: string, kind: string, comment: string, passphrase: string) => call<GeneratedKey | null>('GenerateKey', [path, kind, comment, passphrase]),
  GenerateSecurityKey: (path: string, kind: string, comment: string, passphrase: string, pin: boolean) => call<GeneratedKey | null>('GenerateSecurityKey', [path, kind, comment, passphrase, pin]),
  HasPassword: (s: Session) => call<Record<string, boolean>>('HasPassword', [s]),
  ImportFolders: () => call<string[]>('ImportFolders', []),
  ImportRuleSets: (paths: string[], collection: string) => call<string[]>('ImportRuleSets', [paths, collection]),
  ImportSessions: (source: string, path: string) => call<Result>('ImportSessions', [source, path]),
  Input: (tab: string, data: string) => call<void>('Input', [tab, data]),
  InputAll: (tabs: string[], data: string) => call<void>('InputAll', [tabs, data]),
  InputAt: (tab: string, generation: number, data: string) => call<void>('InputAt', [tab, generation, data]),
  InstallKey: (tab: string, path: string) => call<void>('InstallKey', [tab, path]),
  InstallLibraries: (id: string) => call<void>('InstallLibraries', [id]),
  JoinLocal: (dir: string, name: string) => call<string>('JoinLocal', [dir, name]),
  Kept: () => call<Kept[]>('Kept', []),
  KnownHosts: () => call<KnownHost[]>('KnownHosts', []),
  KubeClusters: (k: KubeOptions) => call<string[]>('KubeClusters', [k]),
  KubeCrashed: (k: KubeOptions) => call<boolean>('KubeCrashed', [k]),
  KubeSecrets: (k: KubeOptions) => call<Secret[]>('KubeSecrets', [k]),
  KubeServices: (k: KubeOptions) => call<Service[]>('KubeServices', [k]),
  KubeTargets: (tab: string, x: KubeText) => call<KubeTargets>('KubeTargets', [tab, x]),
  KubeVersions: (k: KubeOptions) => call<Version[]>('KubeVersions', [k]),
  KubeWhy: (k: KubeOptions) => call<Trouble[]>('KubeWhy', [k]),
  LeadTo: (tab: string, host: string, port: number) => call<string>('LeadTo', [tab, host, port]),
  ListLocal: (dir: string) => call<Listing>('ListLocal', [dir]),
  ListRemote: (tab: string, dir: string) => call<Listing>('ListRemote', [tab, dir]),
  LogPlan: (tab: string) => call<LogStart>('LogPlan', [tab]),
  Logs: () => call<Logs>('Logs', []),
  MacroHelp: () => call<HelpSection[]>('MacroHelp', []),
  MakeLocalDir: (p: string) => call<void>('MakeLocalDir', [p]),
  MakeRemoteDir: (tab: string, p: string) => call<void>('MakeRemoteDir', [tab, p]),
  NewAPIToken: () => call<string>('NewAPIToken', []),
  NewPassword: () => call<string>('NewPassword', []),
  NewTab: (id: string, s: Session | null) => call<TabInfo>('NewTab', [id, s]),
  OpenText: (title: string) => call<TextFile>('OpenText', [title]),
  PaceOf: (tab: string) => call<PaceInfo>('PaceOf', [tab]),
  PastRuns: (id: string, key: string) => call<Past[]>('PastRuns', [id, key]),
  Paste: (tab: string, text: string, bracketed: boolean, pace: string) => call<void>('Paste', [tab, text, bracketed, pace]),
  PasteAt: (tab: string, generation: number, text: string, bracketed: boolean, pace: string, operation: string) => call<void>('PasteAt', [tab, generation, text, bracketed, pace, operation]),
  PasteInputAt: (tab: string, generation: number, text: string, bracketed: boolean, enter: boolean, pace: string, operation: string) => call<void>('PasteInputAt', [tab, generation, text, bracketed, enter, pace, operation]),
  PickDir: (title: string) => call<string>('PickDir', [title]),
  PickFiles: (title: string, multiple: boolean) => call<string[]>('PickFiles', [title, multiple]),
  PickSave: (title: string, name: string) => call<string>('PickSave', [title, name]),
  Plan: (id: string, workspace: string) => call<Plan | null>('Plan', [id, workspace]),
  PlanConfig: (tab: string) => call<ConfigPlan>('PlanConfig', [tab]),
  PlanHistory: (tab: string) => call<HistoryPlan>('PlanHistory', [tab]),
  PlanLibraries: (folder: string) => call<LibraryPlan | null>('PlanLibraries', [folder]),
  PreviewExchange: (path: string, pass: string, writing: boolean, commands: boolean) => call<Preview>('PreviewExchange', [path, pass, writing, commands]),
  PreviewMacro: (text: string, answers: Record<string, string>) => call<MacroPreview>('PreviewMacro', [text, answers]),
  PublicKey: (path: string) => call<string>('PublicKey', [path]),
  PurgeAllCommands: () => call<void>('PurgeAllCommands', []),
  PurgeCommands: (tab: string, output: boolean) => call<void>('PurgeCommands', [tab, output]),
  Python: () => call<PythonInfo>('Python', []),
  RatePassphrase: (pass: string) => call<Rating>('RatePassphrase', [pass]),
  ReadRecording: (path: string) => call<Recording | null>('ReadRecording', [path]),
  ReadRemote: (tab: string, p: string) => call<string>('ReadRemote', [tab, p]),
  ReadScript: (path: string) => call<string>('ReadScript', [path]),
  ReceiveFiles: (tab: string, protocol: string, dest: string) => call<void>('ReceiveFiles', [tab, protocol, dest]),
  Record: (tab: string, on: boolean) => call<string>('Record', [tab, on]),
  Refresh: (id: string) => call<number>('Refresh', [id]),
  RemoveLibraries: (names: string[]) => call<void>('RemoveLibraries', [names]),
  RenameFolder: (from: string, to: string) => call<void>('RenameFolder', [from, to]),
  RenameRemote: (tab: string, from: string, to: string) => call<void>('RenameRemote', [tab, from, to]),
  ResetLibraries: () => call<void>('ResetLibraries', []),
  ResetRuleSet: (id: string) => call<void>('ResetRuleSet', [id]),
  Resize: (tab: string, cols: number, rows: number) => call<void>('Resize', [tab, cols, rows]),
  RestoreTab: (id: string, s: Session | null) => call<TabInfo>('RestoreTab', [id, s]),
  RevocationLists: (path: string) => call<RevocationList[]>('RevocationLists', [path]),
  RevokeHost: (row: KnownHost, reason: string) => call<void>('RevokeHost', [row, reason]),
  RuleSets: () => call<RuleSets>('RuleSets', []),
  Rules: (refs: Ref[]) => call<Rule[]>('Rules', [refs]),
  RunDetail: (id: string, key: string, run: string) => call<Detail | null>('RunDetail', [id, key, run]),
  RunMacro: (tabs: string[], name: string, text: string, selection: string) => call<void>('RunMacro', [tabs, name, text, selection]),
  RunMacroAt: (tabs: MacroTarget[], name: string, text: string, selection: string) => call<void>('RunMacroAt', [tabs, name, text, selection]),
  RunScript: (tab: string, path: string, args: string[]) => call<void>('RunScript', [tab, path, args]),
  RunScriptAt: (tab: string, generation: number, path: string, args: string[]) => call<void>('RunScriptAt', [tab, generation, path, args]),
  RunTemplate: (id: string, name: string, launch: Launch) => call<string>('RunTemplate', [id, name, launch]),
  SaveBar: (b: ButtonBar) => call<ButtonBar>('SaveBar', [b]),
  SaveCommands: (tab: string) => call<void>('SaveCommands', [tab]),
  SaveConfig: (tab: string, p: ConfigPlan) => call<ConfigSaved | null>('SaveConfig', [tab, p]),
  SaveConnection: (c: Connection, secret: string | null) => call<Connection>('SaveConnection', [c, secret]),
  SaveCredential: (c: Credential, password: string | null) => call<Credential>('SaveCredential', [c, password]),
  SaveRequest: (r: Request, secret: string | null) => call<Request>('SaveRequest', [r, secret]),
  SaveRule: (set: string, r: Rule) => call<string>('SaveRule', [set, r]),
  SaveRuleSet: (s: Set) => call<string>('SaveRuleSet', [s]),
  SaveScript: (path: string, text: string) => call<string>('SaveScript', [path, text]),
  SaveSession: (s: Session, p: Passwords) => call<Session>('SaveSession', [s, p]),
  SaveSettings: (s: Settings) => call<void>('SaveSettings', [s]),
  SaveSnippet: (s: Snippet) => call<Snippet>('SaveSnippet', [s]),
  SaveText: (path: string, text: string) => call<void>('SaveText', [path, text]),
  SaveTheme: (path: string, l: Look) => call<void>('SaveTheme', [path, l]),
  SaveTrigger: (t: Trigger) => call<Trigger>('SaveTrigger', [t]),
  SavedSecrets: () => call<SavedSecret[]>('SavedSecrets', []),
  ScpDownload: (tab: string, remote: string, local: string) => call<void>('ScpDownload', [tab, remote, local]),
  ScpUpload: (tab: string, local: string, remote: string) => call<void>('ScpUpload', [tab, local, remote]),
  Scripts: () => call<ScriptList>('Scripts', []),
  SendBreak: (tab: string) => call<void>('SendBreak', [tab]),
  SendBreakAt: (tab: string, generation: number) => call<void>('SendBreakAt', [tab, generation]),
  SendFiles: (tab: string, protocol: string, paths: string[]) => call<void>('SendFiles', [tab, protocol, paths]),
  SendRequest: (id: string, tab: string) => call<Answer | null>('SendRequest', [id, tab]),
  SerialPorts: () => call<SerialPort[]>('SerialPorts', []),
  Servers: () => call<ServerView>('Servers', []),
  SetHighlight: (id: string, h: HighlightOptions) => call<void>('SetHighlight', [id, h]),
  SetInventorySchedules: (on: boolean) => call<void>('SetInventorySchedules', [on]),
  SetLocalAPI: (c: APIChange) => call<void>('SetLocalAPI', [c]),
  SetPaletteColor: (name: string, dark: string, light: string) => call<void>('SetPaletteColor', [name, dark, light]),
  SetUIState: (key: string, v: unknown) => call<void>('SetUIState', [key, v]),
  Start: (tab: string, cols: number, rows: number) => call<void>('Start', [tab, cols, rows]),
  StartLog: (tab: string, c: LogStart) => call<string>('StartLog', [tab, c]),
  StartPlan: (id: string, workspace: string, name: string) => call<string>('StartPlan', [id, workspace, name]),
  StartServer: (o: Options) => call<void>('StartServer', [o]),
  StartTunnel: (tab: string, f: PortForward, save: boolean) => call<void>('StartTunnel', [tab, f, save]),
  State: () => call<State>('State', []),
  StopJob: (id: string) => call<void>('StopJob', [id]),
  StopLog: (tab: string) => call<void>('StopLog', [tab]),
  StopSecurityKey: () => call<void>('StopSecurityKey', []),
  StopServer: (kind: string) => call<void>('StopServer', [kind]),
  StopTunnel: (tab: string, id: string) => call<void>('StopTunnel', [tab, id]),
  SuggestPassphrase: () => call<string>('SuggestPassphrase', []),
  TFTPGet: (host: string, remote: string, local: string) => call<void>('TFTPGet', [host, remote, local]),
  TFTPPut: (host: string, local: string, remote: string) => call<void>('TFTPPut', [host, local, remote]),
  Template: (id: string, template: string) => call<TemplateDetail | null>('Template', [id, template]),
  Templates: (id: string) => call<Template[]>('Templates', [id]),
  Themes: (path: string) => call<Look[]>('Themes', [path]),
  TryCode: (secret: string) => call<CodePreview>('TryCode', [secret]),
  TryLogin: (id: string, rule: Login) => call<string>('TryLogin', [id, rule]),
  TryPattern: (pattern: string, text: string) => call<PatternMatch[]>('TryPattern', [pattern, text]),
  Tunnels: (tab: string) => call<ForwardStatus[]>('Tunnels', [tab]),
  UIState: (key: string) => call<unknown>('UIState', [key]),
  UnblockHost: (row: KnownHost) => call<void>('UnblockHost', [row]),
  Upload: (tab: string, paths: string[], dir: string, policy: string) => call<void>('Upload', [tab, paths, dir, policy]),
  VaultLock: () => call<void>('VaultLock', []),
  VaultProtect: (now: string, p: Protection) => call<void>('VaultProtect', [now, p]),
  VaultReset: () => call<void>('VaultReset', []),
  VaultStatus: () => call<Status>('VaultStatus', []),
  VaultStore: () => call<CredentialStore>('VaultStore', []),
  VaultUnlock: (pass: string) => call<void>('VaultUnlock', [pass]),
  Workspaces: (id: string) => call<Workspace[]>('Workspaces', [id]),
  WriteRemote: (tab: string, p: string, old: string, text: string) => call<void>('WriteRemote', [tab, p, old, text]),
  WriteRemoteAt: (tab: string, generation: number, p: string, old: string, text: string) => call<void>('WriteRemoteAt', [tab, generation, p, old, text]),
  X509Authorities: () => call<X509Authority[]>('X509Authorities', []),
};
