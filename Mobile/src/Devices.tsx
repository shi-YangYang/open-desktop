import React, {useState} from 'react';
import {Platform, ScrollView, StyleSheet, Text, TextInput, View} from 'react-native';
import {Ellipsis, Monitor, MonitorCheck, Search, Smartphone, Star, X} from 'lucide-react-native';
import {deviceGroups, deviceOrder, deviceSearch, inCollection, lastConnection} from '../../Shared/Directory';
import {DeviceEditor} from './DeviceEditor';
import {send, type AppState, type Device} from './model';
import {blue, line, mist, muted, red, styles as ui, Tap, teal, Tile} from './ui';

const enabled = (row: Device) => !!row.unbound || row.enabled;
export const connectable = (row: Device) => enabled(row) && row.online && !row.connected && !row.hostLocked;

function status(row: Device, stale: boolean) {
  if (stale) return '状态更新中…';
  if (!enabled(row)) return '已停用';
  if (!row.online && !row.connected) return '离线';
  if (row.hostLocked && !row.connected) return '已锁屏';
  return row.connected ? '已连接' : row.sharing ? '共享中' : '在线';
}

function detail(row: Device) {
  if (row.hostLocked) return '解锁后可连接';
  if (row.sharing && row.number) return row.number.replace(/(\d{3})(\d{3})(\d{3})/, '$1 $2 $3');
  if (!row.onlineSince) return '';
  const since = new Date(row.onlineSince * 1000);
  return String(since.getHours()).padStart(2, '0') + ':' + String(since.getMinutes()).padStart(2, '0') + ' 上线';
}

export const accountShare = (row?: Device) => !!row && !!row.accountJoin && !!row.sharing &&
  !row.needsCode && !row.needsPassword && connectable(row);

type Choose = (number: string) => void;

export function Computer({row, stale, recent, edit, choose, name, tab}: {
  row: Device; stale: boolean; recent?: boolean; edit?: () => void; choose: Choose; name: string; tab?: string;
}) {
  const live = !stale && enabled(row) && row.online && !row.hostLocked;
  const second = recent && row.lastConnected ? lastConnection(row.lastConnected) :
    !stale && enabled(row) && row.online && detail(row);
  const label = row.alias || row.name;
  const manage = !row.unbound && !!edit;
  const stop = row.connected && !tab;
  const revoke = !!tab || (row.hostLocked && !row.connected);
  const title = tab ? '返回会话' : row.connected ? '断开连接' : row.needsCode ? '验证连接' : row.unbound || row.control ? '连接' : '查看';
  const canOpen = !!tab || (live && !row.connected);
  const join = () => {
    if (tab) { send('tab', {id:tab}); return; }
    if (!live || row.connected) return;
    if (row.unbound && row.number && accountShare(row)) {
      send('connect', {name, number:row.number, password:''});
    } else if ((row.unbound || row.needsPassword) && row.number) choose(row.number);
    else send('join', {id:row.id});
  };
  const disconnect = () => send('disconnect', {id: row.id});
  return <View style={ui.card}>
    <View style={[s.row, manage && s.editable]}>
      <View>
        <Tile icon={row.connected ? MonitorCheck : Monitor} big
          color={live ? blue : muted} tint={live ? mist : '#F2F5FA'}/>
        {row.favorite && <View style={s.star} accessibilityLabel="已收藏">
          <Star size={14} color="#E49A13" fill="#F3AD2E"/>
        </View>}
      </View>
      <View style={s.labels}>
        <Text style={ui.title} numberOfLines={1} onPress={canOpen ? join : undefined}>
          {label}
        </Text>
        <View style={s.status}>
          <View style={[ui.dot, !live && {backgroundColor:'#9DAEC6'}]}/>
          <Text style={[s.caption, live && {color:teal}]}>
            {status(row, stale)}{live && !row.unbound && !row.control ? ' · 仅查看' : ''}
          </Text>
        </View>
        {!!second && <Text style={s.detail} numberOfLines={1} adjustsFontSizeToFit>{second}</Text>}
      </View>
      <View style={s.actions}>
        <Tap label={title + '：' + label} disabled={!stop && !canOpen}
          onPress={stop ? disconnect : join}
          style={[s.join, stop && s.stop, !stop && !canOpen && s.dim]}>
          <Text style={[s.joinLabel, stop && {color:red}]}>{title}</Text>
        </Tap>
        {manage && <Tap label={'设备设置：' + label} style={{width:44}} onPress={edit}>
          <Ellipsis color={muted} size={21}/>
        </Tap>}
      </View>
    </View>
    {manage && (!!row.group || revoke) && <View style={s.manage}>
      {!!row.group && <Text style={s.group} numberOfLines={1}>{row.group}</Text>}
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
  const selected = devices.find(row => row.id === editing && !row.unbound);
  const groups = deviceGroups(devices);
  const collection = filter.startsWith('group:') && !groups.includes(filter.slice(6)) ? '' : filter;
  const matches = deviceSearch(query);
  const localName = name.trim() || (Platform.OS === 'android' ? 'Android 手机' : 'iOS 设备');
  const localOnline = !stale;
  const showLocal = !collection && (!online || localOnline) && matches(localName + ' 本机');
  const onlineNow = (row: Device) => !stale && row.online && enabled(row);
  const rows = devices.filter(d => !(stale && d.unbound) && (!online || onlineNow(d)) &&
    inCollection(d, collection) && matches(d.name, d, d.number))
    .sort(deviceOrder(onlineNow, collection === 'recent'));
  const collections = [['', '全部'], ['favorite', '收藏'], ['recent', '最近连接'], ...groups.map(group => ['group:' + group, group])];
  return <>
    <Text style={ui.heading}>我的设备</Text>
    {(devices.length > 1 || query || online) ? <View style={s.filters}>
      <View style={s.search}>
        <Search color={muted} size={18}/>
        <TextInput style={[ui.textInput, {flex:1, fontSize:15}]} value={query} autoCorrect={false}
          maxLength={64} onChangeText={setQuery} accessibilityLabel="搜索设备" placeholder="搜索名称、备注或代码" placeholderTextColor={muted}/>
        {!!query && <Tap label="清除搜索" onPress={() => setQuery('')}><X color={muted} size={17}/></Tap>}
      </View>
      <Tap label="仅在线" selected={online} style={[s.filter, online && {backgroundColor:mist}]}
        onPress={() => setOnline(!online)}>
        <Text style={{fontSize:14, color:online ? blue : muted}}>仅在线</Text>
      </Tap>
    </View> : null}
    {(devices.some(row => !row.unbound) || !!collection) && <ScrollView horizontal style={{flexGrow:0}} showsHorizontalScrollIndicator={false}
      keyboardShouldPersistTaps="handled" contentContainerStyle={s.collections}>
      {collections.map(([id, label]) => <Tap key={id} label={label} selected={id === collection}
        style={[s.chip, id === collection && {backgroundColor:mist}]} onPress={() => setFilter(id)}>
        <Text style={{fontSize:14, fontWeight:'500', color:id === collection ? blue : muted}}>{label}</Text>
      </Tap>)}
    </ScrollView>}
    <View style={{gap:13}}>
      {showLocal && <View style={ui.card}>
        <View style={s.row}>
          <Tile icon={Smartphone} big color={blue} tint={mist}/>
          <View style={s.labels}>
            <Text style={ui.title} numberOfLines={1}>{localName}</Text>
            <View style={s.status}>
              <View style={[ui.dot, !localOnline && {backgroundColor:'#9DAEC6'}]}/>
              <Text style={[s.caption, localOnline && {color:teal}]}>{localOnline ? '在线' : '正在重连'}</Text>
            </View>
          </View>
          <Text style={s.local}>本机</Text>
        </View>
      </View>}
      {rows.map(row => <Computer name={name} row={row} key={row.id} stale={stale} choose={choose}
        tab={!row.unbound ? tabs.find(t => t.device === row.id)?.id : undefined}
        recent={collection === 'recent'} edit={() => setEditing(row.id)}/>)}
      {!showLocal && !rows.length && <Tap label="重置筛选" onPress={() => {setQuery(''); setOnline(false); setFilter('');}}>
        <Text style={{color:muted}}>没有匹配的设备</Text><Text style={ui.link}>重置</Text>
      </Tap>}
    </View>
    {selected && <DeviceEditor key={selected.id} row={selected} groups={groups} close={() => setEditing(undefined)}
      canDisconnect={selected.canReturn && !selected.connected && !selected.hostLocked && !tabs.some(t => t.device === selected.id)}/>}
  </>;
}

const s = StyleSheet.create({
  row: {flexDirection:'row', alignItems:'center', gap:12, paddingHorizontal:15, paddingVertical:17},
  editable: {paddingRight:2, gap:10},
  star: {position:'absolute', right:-3, top:-3, padding:2, backgroundColor:'#FFF', borderRadius:10},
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
