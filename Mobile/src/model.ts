import {useEffect, useState} from 'react';
import Spark from '../specs/NativeSparkMobile';
import type {DeviceEdit, DeviceNote} from '../../Shared/Directory';
import type {GroupEdit} from '../../Shared/Directory/editor';

export type Page = 'control' | 'devices' | 'settings';
export type Device = DeviceNote & {
  id: string;
  number?: string;
  sharing?: boolean;
  accountJoin?: boolean;
  needsPassword?: boolean;
  onlineSince?: number;
  unbound?: boolean;
  saved?: boolean;
  self?: boolean;
  name: string;
  enabled: boolean;
  online: boolean;
  control: boolean;
  connected: boolean;
  hostLocked?: boolean;
  needsCode: boolean;
  canReturn: boolean;
};
export type Transfer = {
  state: string;
  id: string;
  name: string;
  size: number;
  done: number;
};
export type Session = {
  id: string;
  title: string;
  status: string;
  metrics?: string;
  detail?: boolean;
  warning?: boolean;
  online: boolean;
  locked?: boolean;
  frame: boolean;
  readOnly: boolean;
  paused: boolean;
  rightClick: boolean;
  focused: boolean;
  landscape?: boolean;
  toolsOpen?: boolean;
  fill?: boolean;
  hardware: boolean;
  sound?: boolean;
  playing?: boolean;
  quality?: boolean;
  zoom?: number;
  clipboard?: string;
  files?: boolean;
  transfer?: Transfer;
  message?: string;
};
export type AppState = {
  phase: string;
  signedIn: boolean;
  viaDingTalk?: boolean;
  missingReturn?: boolean;
  fixed: boolean;
  busy: boolean;
  offline: boolean;
  retrying: boolean;
  error?: string;
  message?: string;
  canScan: boolean;
  devices: Device[];
  deviceSave?: {id: string; ok: boolean};
  stale: boolean;
  checkingDevices?: boolean;
  refreshingDevices?: boolean;
  name: string;
  keep?: boolean;
  version: string;
  updates?: {auto: boolean; checking: boolean; available: boolean; message: string};
  tabs: {id: string; title: string; group?: string; suffix?: string; device?: string; resume?: boolean}[];
  session?: Session;
};

type Intent = {
  ready: void;
  login: {value: string};
  browserLogin: void;
  cancelLogin: void;
  logout: void;
  scan: void;
  connect: ({link: string} | {number: string; password: string}) & {name: string};
  name: {value: string};
  keep: {enabled: boolean};
  autoUpdate: {enabled: boolean};
  notifications: void;
  update: void;
  refreshDevices: void;
  dismiss: void;
  join: {id: string; password?: string};
  edit: DeviceEdit & {id: string; saveId?: string};
  group: GroupEdit & {saveId: string};
  disconnect: {id: string};
  forget: {id: string};
  tab: {id: string};
  rename: {id: string};
  home: void;
  remote: {id: string; tool: Tool; value?: string};
};
export type Tool =
  | 'tools' | 'orientation' | 'focus' | 'end' | 'source' | 'retry' | 'quality' | 'zoom' | 'fit' | 'stats' | 'hardware'
  | 'pause' | 'rightClick' | 'key' | 'text' | 'clipboard' | 'sound' | 'file' | 'accept' | 'save' | 'cancel';
export function send<K extends keyof Intent>(action: K, ...args: Intent[K] extends void ? [] : [Intent[K]]) {
  Spark.dispatch(action, JSON.stringify(args[0] ?? {}));
}

// Only UI state crosses this bridge. Credentials, screen frames and file payloads stay native.
export function useMobileState() {
  const [state, setState] = useState<AppState>();
  useEffect(() => {
    const sub = Spark.onState(raw => setState(JSON.parse(raw)));
    send('ready');
    return () => sub.remove();
  }, []);
  return state;
}

export function completeInvitation(value: string) {
  const [head, fragment] = value.trim().split('#');
  return Boolean(fragment && /^spark-sharkode:\/\/[^\s/?]+\/?\?/.test(head) &&
    /[?&]device=[^&\s]+/.test(head) && /[?&]claim=[^&\s]+/.test(head));
}
