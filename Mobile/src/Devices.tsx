import React, {useEffect, useRef, useState} from 'react';
import {Keyboard, KeyboardAvoidingView, Modal, Platform, ScrollView, StyleSheet, Text, TextInput, View} from 'react-native';
import {Ellipsis, Monitor, MonitorCheck, Search, Smartphone, Star, X} from 'lucide-react-native';
import {deviceGroups, deviceOrder, deviceSearch, displayCode, favoriteEdit, inCollection, lastConnection} from '../../Shared/Directory';
import {DeviceEditor} from './DeviceEditor';
import {send, type AppState, type Device} from './model';
import {blue, line, mist, muted, Primary, red, styles as ui, Tap, teal, Tile} from './ui';

const enabled = (row: Device) => !!row.unbound || row.enabled;
const editable = (row: Device) => !row.unbound || !!row.bookKey;
export const connectable = (row: Device) => !row.saved && !row.self && enabled(row) && row.online &&
  !row.connected && !row.hostLocked && (!row.unbound || !!(row.number && row.sharing));

function status(row: Device, stale: boolean) {
  if (row.saved) return '未在本机绑定';
  if (stale) return '状态更新中…';
  if (!enabled(row)) return '已停用';
  if (!row.online && !row.connected) return '离线';
  if (row.hostLocked && !row.connected) return '已锁屏';
  if (row.connected) return '已连接';
  if (needsPassword(row)) return '需密码';
  return row.sharing ? '共享中' : '在线';
}

function detail(row: Device) {
  if (row.hostLocked) return '解锁后可连接';
  if (row.sharing && row.number) return displayCode(row.number);
  if (!row.onlineSince) return '';
  const since = new Date(row.onlineSince * 1000);
  return String(since.getHours()).padStart(2, '0') + ':' + String(since.getMinutes()).padStart(2, '0') + ' 上线';
}

export const accountShare = (row?: Device) => !!row && !!row.accountJoin && !!row.sharing &&
  !row.needsCode && !row.needsPassword && connectable(row);

export type Choose = (row: Device) => void;
export const needsPassword = (row: Device) => row.needsPassword || (row.unbound && !row.accountJoin);

export function openComputer(row: Device, name: string, choose: Choose) {
  if (!connectable(row)) return;
  if (needsPassword(row)) choose(row);
  else if (row.unbound && row.number && accountShare(row)) {
    send('connect', {name, number:row.number, password:''});
  } else if (!row.unbound) send('join', {id:row.id});
}

// Keep the filtered list in place. Never apply a password typed for an old
// sharing session to a replacement row after a directory refresh.
export function DevicePassword({target, state, close}: {target: Device; state: AppState; close: () => void}) {
  const field = useRef<React.ComponentRef<typeof TextInput>>(null);
  const [password, setPassword] = useState('');
  const row = state.devices.find(d => d.id === target.id && d.bookKey === target.bookKey && d.number === target.number);
  const available = row && !state.offline && !state.retrying && !state.stale && connectable(row) && needsPassword(row);
  useEffect(() => { if (!available) close(); }, [available, close]);
  if (!row || !available) return null;
  const valid = /^[0-9]{4,8}$/.test(password);
  const join = () => {
    if (!valid) return;
    close();
    if (row.unbound && row.number) send('connect', {name:state.name, number:row.number, password});
    else send('join', {id:row.id, password});
  };
  return <Modal transparent animationType="fade" onShow={() => field.current?.focus()} onRequestClose={close}>
    <KeyboardAvoidingView style={s.backdrop} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
      <View style={s.prompt} accessibilityViewIsModal>
        <View style={s.actions}>
          <Text numberOfLines={1} style={[ui.title, {flex:1}]}>连接「{row.alias || row.name}」</Text>
          <Tap label="取消连接" style={{width:44}} onPress={close}><X size={21} color={muted}/></Tap>
        </View>
        <TextInput ref={field} accessibilityLabel="连接密码" secureTextEntry keyboardType="number-pad"
          importantForAutofill="no" autoComplete="off" placeholder="4～8 位连接密码" placeholderTextColor={muted}
          value={password} onChangeText={setPassword} maxLength={8} returnKeyType="go" onSubmitEditing={join}
          style={[ui.textInput, s.pin]}/>
        <Primary title="连接" disabled={!valid} onPress={join}/>
      </View>
    </KeyboardAvoidingView>
  </Modal>;
}

function Favorite({row, stale}: {row:Device; stale:boolean}) {
  const label = row.self ? '本机' : row.alias || row.name;
  return <Tap label={(row.favorite ? '取消收藏：' : '收藏：') + label}
    disabled={!!row.bookKey && stale} selected={!!row.favorite}
    onPress={() => send('edit', {id:row.id, ...favoriteEdit(row)})} style={s.favorite}>
    <Star size={22} color={row.favorite ? '#CF8007' : '#8E9CB2'} fill={row.favorite ? '#FFBC3C' : 'none'}/>
  </Tap>;
}

function DeviceHeading({row, label, stale, edit, join}: {
  row?: Device; label: string; stale: boolean; edit: () => void; join?: () => void;
}) {
  const local = !row || row.self;
  const manage = row && editable(row);
  return <View style={s.heading}>
    {row && manage && !row.canImport ? <Favorite row={row} stale={stale}/> :
      <View style={s.icon}><Tile icon={local ? Smartphone : row?.connected ? MonitorCheck : Monitor}/></View>}
    <Text style={[ui.title, {flex:1}]} numberOfLines={2} textBreakStrategy="balanced" onPress={join}>{label}</Text>
    {local && <Text style={s.local}>本机</Text>}
    {manage && <Tap label={'设备设置：' + (local ? '本机' : label)} style={{width:44}}
      disabled={!!row.bookKey && stale} onPress={edit}>
      <Ellipsis color={muted} size={21}/>
    </Tap>}
  </View>;
}

function Computer({row, stale, recent, edit, choose, name, tab, group}: {
  row: Device; stale: boolean; recent: boolean; edit: () => void; choose: Choose; name: string; tab?: string; group: React.ReactNode;
}) {
  const live = !stale && enabled(row) && row.online && !row.hostLocked;
  const second = recent && row.lastConnected ? lastConnection(row.lastConnected) :
    !stale && enabled(row) && row.online && detail(row);
  const label = row.alias || row.name;
  const stop = row.connected && !tab;
  const revoke = !!tab || (row.hostLocked && !row.connected);
  const title = tab ? '返回会话' : row.connected ? '断开连接' : row.needsCode ? '验证连接' : row.unbound || row.control ? '连接' : '查看';
  const canOpen = !!tab || (!stale && connectable(row));
  const join = () => {
    if (tab) { send('tab', {id:tab}); return; }
    if (live) openComputer(row, name, choose);
  };
  const disconnect = () => send('disconnect', {id: row.id});
  return <View style={ui.card}>
    <DeviceHeading row={row} label={label} stale={stale} edit={edit} join={canOpen ? join : undefined}/>
    <View style={s.summary}>
      <View style={s.labels}>
        <View style={s.status}>
          <View style={[ui.dot, !live && {backgroundColor:'#9DAEC6'}]}/>
          <Text style={[s.caption, live && {color:teal}]}>
            {status(row, stale)}{live && !row.unbound && !row.control ? ' · 仅查看' : ''}
          </Text>
        </View>
        {!!second && <Text style={s.detail} numberOfLines={1} adjustsFontSizeToFit>{second}</Text>}
      </View>
      {!row.saved && <Tap label={title + '：' + label} disabled={!stop && !canOpen}
        onPress={stop ? disconnect : join}
        style={[s.join, stop && s.stop, !stop && !canOpen && s.dim]}>
        <Text style={[s.joinLabel, stop && {color:red}]}>{title}</Text>
      </Tap>}
    </View>
    {editable(row) && (!!row.group || revoke) && <View style={s.manage}>
      {group}
      {revoke &&
        <Tap label="断开连接" style={s.inline} onPress={disconnect}>
          <Text style={{color:red, fontSize:14}}>断开连接</Text>
        </Tap>}
    </View>}
  </View>;
}

export function Devices({devices, tabs, stale: outOfDate, name, retrying, offline, choose}: AppState & {choose: Choose}) {
  const stale = outOfDate || retrying || offline;
  const [query, setQuery] = useState('');
  const [online, setOnline] = useState(false);
  const [filter, setFilter] = useState('');
  const [editing, setEditing] = useState<string>();
  const selected = devices.find(row => row.id === editing && editable(row));
  const self = devices.find(row => row.self);
  const groups = deviceGroups(devices);
  const collection = filter.startsWith('group:') && !groups.includes(filter.slice(6)) ? '' : filter;
  const matches = deviceSearch(query);
  const localName = name.trim() || (Platform.OS === 'android' ? 'Android 手机' : 'iOS 设备');
  const localOnline = !stale;
  const showLocal = (!collection || (self && inCollection(self, collection))) &&
    (!online || localOnline) && matches(localName + ' 本机', self);
  const onlineNow = (row: Device) => !stale && row.online && enabled(row);
  const rows = devices.filter(d => !d.self && !(stale && d.unbound && !d.saved) && (!online || onlineNow(d)) &&
    inCollection(d, collection) && matches(d.name, d, d.number))
    .sort(deviceOrder(onlineNow, collection === 'recent'));
  const collections = [['', '全部'], ['favorite', '收藏'], ['recent', '最近连接'], ...groups.map(group => ['group:' + group, group])];
  function groupTag(group?: string) {
    if (!group) return null;
    const value = 'group:' + group;
    const active = collection === value;
    return <Tap label={(active ? '取消分组筛选：' : '查看分组：') + group} selected={active} style={{flexShrink:1}}
      onPress={() => {Keyboard.dismiss(); setQuery(''); setFilter(active ? '' : value);}}>
      <Text style={[s.group, active && {color:blue}]} numberOfLines={1}>{group}</Text>
      {active && <X color={blue} size={14}/>}
    </Tap>;
  }
  return <>
    <Text style={ui.heading}>我的设备</Text>
    {(devices.some(row => !row.self) || query || online) ? <View style={s.filters}>
      <View style={s.search}>
        <Search color={muted} size={18}/>
        <TextInput style={[ui.textInput, {flex:1, fontSize:15}]} value={query} autoCorrect={false}
          maxLength={64} onChangeText={setQuery} accessibilityLabel="搜索设备" placeholder="名称、分组或代码" accessibilityHint="也可以输入设备备注" returnKeyType="search" placeholderTextColor={muted}/>
        {!!query && <Tap label="清除搜索" onPress={() => setQuery('')}><X color={muted} size={17}/></Tap>}
      </View>
      <Tap label="仅在线" selected={online} style={[s.filter, online && {backgroundColor:mist}]}
        onPress={() => setOnline(!online)}>
        <Text style={{fontSize:14, color:online ? blue : muted}}>仅在线</Text>
      </Tap>
    </View> : null}
    {(devices.some(editable) || !!collection) && <ScrollView horizontal style={{flexGrow:0}} showsHorizontalScrollIndicator={false}
      keyboardShouldPersistTaps="handled" contentContainerStyle={s.collections}>
      {collections.map(([id, label]) => <Tap key={id} label={label} selected={id === collection}
        style={[s.chip, id === collection && {backgroundColor:mist}]} onPress={() => setFilter(id)}>
        <Text style={{fontSize:14, fontWeight:'500', color:id === collection ? blue : muted}}>{label}</Text>
      </Tap>)}
    </ScrollView>}
    <View style={{gap:13}}>
      {showLocal && <View style={ui.card}>
        <DeviceHeading row={self} label={self?.alias || localName} stale={stale} edit={() => setEditing(self?.id)}/>
        <View style={s.summary}>
          <View style={s.labels}>
            <View style={s.status}>
              <View style={[ui.dot, !localOnline && {backgroundColor:'#9DAEC6'}]}/>
              <Text style={[s.caption, localOnline && {color:teal}]}>{localOnline ? '在线' : '正在重连'}</Text>
            </View>
            {collection === 'recent' && !!self?.lastConnected &&
              <Text style={s.detail}>{lastConnection(self.lastConnected)}</Text>}
          </View>
        </View>
        {!!self?.group && <View style={s.manage}>{groupTag(self.group)}</View>}
      </View>}
      {rows.map(row => <Computer name={name} row={row} key={row.id} stale={stale} choose={choose}
        tab={!row.unbound ? tabs.find(t => t.device === row.id)?.id : undefined}
        recent={collection === 'recent'} group={groupTag(row.group)} edit={() => setEditing(row.id)}/>)}
      {!showLocal && !rows.length && <Tap label="重置筛选" onPress={() => {setQuery(''); setOnline(false); setFilter('');}}>
        <Text style={{color:muted}}>没有匹配的设备</Text><Text style={ui.link}>重置</Text>
      </Tap>}
    </View>
    {selected && <DeviceEditor key={selected.bookKey || selected.id} row={selected} groups={groups} close={() => setEditing(undefined)}
      canDisconnect={selected.canReturn && !selected.connected && !selected.hostLocked && !tabs.some(t => t.device === selected.id)}/>}
  </>;
}

const s = StyleSheet.create({
  backdrop: {flex:1, padding:16, backgroundColor:'#0A203F55', alignItems:'center', justifyContent:'center'},
  prompt: {width:'100%', maxWidth:410, borderRadius:22, backgroundColor:'white', padding:20, paddingTop:10, gap:12},
  pin: {borderWidth:1, borderColor:line, borderRadius:12, paddingHorizontal:14},
  heading: {flexDirection:'row', alignItems:'center', gap:6, marginTop:6, marginHorizontal:10, minHeight:44},
  icon: {width:44, alignItems:'center'},
  favorite: {width:44},
  summary: {flexDirection:'row', alignItems:'center', gap:8, paddingLeft:60, paddingRight:16, paddingBottom:14},
  actions: {flexDirection:'row', alignItems:'center'},
  labels: {flex:1, minWidth:0, gap:5},
  status: {flexDirection:'row', alignItems:'center', gap:5},
  caption: {fontSize:13, color:muted, flex:1, lineHeight:18},
  detail: {fontSize:13, color:muted, lineHeight:18, fontVariant:['tabular-nums']},
  join: {backgroundColor:blue, minWidth:66, paddingHorizontal:11},
  joinLabel: {fontSize:14, fontWeight:'600', color:'#FFF'},
  stop: {backgroundColor:'#FFF0F1'},
  dim: {backgroundColor:'#A5B6CF'},
  manage: {borderTopWidth:StyleSheet.hairlineWidth, borderTopColor:line, flexDirection:'row', alignItems:'center',
    marginHorizontal:15, minHeight:38, gap:12},
  group: {color:muted, fontSize:13, flexShrink:1},
  inline: {paddingHorizontal:5, marginLeft:'auto'},
  local: {color:blue, backgroundColor:mist, paddingVertical:5, paddingHorizontal:10, borderRadius:8, fontSize:13, fontWeight:'600'},
  filters: {flexDirection:'row', alignItems:'center', gap:10, marginBottom:16},
  collections: {gap:5, paddingBottom:14},
  chip: {paddingHorizontal:13, minHeight:38, borderRadius:20},
  search: {flex:1, flexDirection:'row', gap:8, alignItems:'center', paddingHorizontal:12, backgroundColor:'white', borderRadius:14},
  filter: {paddingHorizontal:15, backgroundColor:'#FFF'},
});
