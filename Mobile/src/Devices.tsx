import React, {useState} from 'react';
import {Platform, StyleSheet, Text, TextInput, View} from 'react-native';
import {Monitor, MonitorCheck, Search, Smartphone, X} from 'lucide-react-native';
import {send, type AppState, type Device} from './model';
import {blue, line, mist, muted, red, styles as ui, Tap, teal, Tile} from './ui';

const enabled = (row: Device) => row.unbound || row.enabled;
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
  !row.needsPassword && connectable(row);

type Choose = (number: string) => void;

export function Computer({row, stale, quick, choose, name}: {
  row: Device; stale: boolean; quick?: boolean; choose: Choose; name: string;
}) {
  const live = !stale && enabled(row) && row.online && !row.hostLocked;
  const second = !stale && enabled(row) && row.online && detail(row);
  const title = row.connected ? '断开连接' : row.needsCode ? '验证连接' : row.unbound || row.control ? '连接' : '查看';
  const join = () => {
    if (!live || row.connected) return;
    if (row.unbound && row.number && accountShare(row)) {
      send('connect', {name, number:row.number, password:''});
    } else if ((row.unbound || row.needsPassword) && row.number) choose(row.number);
    else send('join', {id:row.id});
  };
  const disconnect = () => send('disconnect', {id: row.id});
  return <View style={ui.card}>
    <View style={s.row}>
      <Tile icon={row.connected ? MonitorCheck : Monitor} big
        color={live ? blue : muted} tint={live ? mist : '#F2F5FA'}/>
      <View style={s.labels} accessibilityRole={live && !row.connected ? 'button' : 'text'}>
        <Text style={ui.title} numberOfLines={1} onPress={live && !row.connected ? join : undefined}>
          {row.name}
        </Text>
        <View style={s.status}>
          <View style={[ui.dot, !live && {backgroundColor:'#9DAEC6'}]}/>
          <Text style={[s.caption, live && {color:teal}]}>
            {status(row, stale)}{live && !row.unbound && !row.control ? ' · 仅查看' : ''}
          </Text>
        </View>
        {!!second && <Text style={s.detail} numberOfLines={1} adjustsFontSizeToFit>{second}</Text>}
      </View>
      <Tap label={title} disabled={!row.connected && !live}
        onPress={row.connected ? disconnect : join}
        style={[s.join, row.connected && s.stop, !live && !row.connected && s.dim]}>
        <Text style={[s.joinLabel, row.connected && {color:red}]}>{title}</Text>
      </Tap>
    </View>
    {!quick && !row.unbound && <View style={s.manage}>
      <Tap label="解除绑定" style={s.inline} onPress={() => send('forget', {id:row.id})}>
        <Text style={{color:muted, fontSize:14}}>解除绑定</Text>
      </Tap>
      {(row.canReturn || row.hostLocked) && !row.connected &&
        <Tap label="断开连接" style={s.inline} onPress={disconnect}>
          <Text style={{color:red, fontSize:14}}>断开连接</Text>
        </Tap>}
    </View>}
  </View>;
}

export function Devices({devices, stale: outOfDate, name, retrying, offline, choose}: AppState & {choose: Choose}) {
  const stale = outOfDate || retrying || offline;
  const [query, setQuery] = useState('');
  const [online, setOnline] = useState(false);
  const needle = query.toLocaleLowerCase().trim();
  const localName = name.trim() || (Platform.OS === 'android' ? 'Android 手机' : 'iOS 设备');
  const localOnline = !offline && !retrying;
  const showLocal = (!online || localOnline) && (localName.toLocaleLowerCase() + ' 本机').includes(needle);
  const rows = devices.filter(d => (!online || (d.online && enabled(d) && !stale)) &&
    (!needle || d.name.toLocaleLowerCase().includes(needle) || d.id.toLowerCase().includes(needle) ||
      d.number?.includes(needle.replace(/ /g, ''))))
    .sort((a,b) => Number(!!b.sharing) - Number(!!a.sharing));
  return <>
    <Text style={ui.heading}>我的设备</Text>
    {(devices.length > 4 || query || online) ? <View style={s.filters}>
      <View style={s.search}>
        <Search color={muted} size={18}/>
        <TextInput style={[ui.textInput, {flex:1, fontSize:15}]} value={query} autoCorrect={false}
          onChangeText={setQuery} accessibilityLabel="搜索设备" placeholder="搜索设备名或编号" placeholderTextColor={muted}/>
        {!!query && <Tap label="清除搜索" onPress={() => setQuery('')}><X color={muted} size={17}/></Tap>}
      </View>
      <Tap label="仅在线" selected={online} style={[s.filter, online && {backgroundColor:mist}]}
        onPress={() => setOnline(!online)}>
        <Text style={{fontSize:14, color:online ? blue : muted}}>仅在线</Text>
      </Tap>
    </View> : null}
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
      {rows.map(row => <Computer name={name} row={row} key={row.id} stale={stale} choose={choose}/>)}
      {!showLocal && !rows.length && <Tap label="重置筛选" onPress={() => {setQuery(''); setOnline(false);}}>
        <Text style={{color:muted}}>没有匹配的设备</Text><Text style={ui.link}>重置</Text>
      </Tap>}
    </View>
  </>;
}

const s = StyleSheet.create({
  row: {flexDirection:'row', alignItems:'center', gap:12, paddingHorizontal:15, paddingVertical:17},
  labels: {flex:1, minWidth:0, gap:5},
  status: {flexDirection:'row', alignItems:'center', gap:5},
  caption: {fontSize:13, color:muted, flex:1, lineHeight:18},
  detail: {fontSize:13, color:muted, lineHeight:18, fontVariant:['tabular-nums']},
  join: {backgroundColor:blue, minWidth:72, paddingHorizontal:13},
  joinLabel: {fontSize:14, fontWeight:'600', color:'#FFF'},
  stop: {backgroundColor:'#FFF0F1'},
  dim: {backgroundColor:'#A5B6CF'},
  manage: {borderTopWidth:StyleSheet.hairlineWidth, borderTopColor:line, flexDirection:'row', alignItems:'center',
    justifyContent:'space-between', marginHorizontal:10},
  inline: {paddingHorizontal:9},
  local: {color:blue, backgroundColor:mist, paddingVertical:5, paddingHorizontal:10, borderRadius:8, fontSize:13, fontWeight:'600'},
  filters: {flexDirection:'row', alignItems:'center', gap:10, marginBottom:16},
  search: {flex:1, flexDirection:'row', gap:8, alignItems:'center', paddingHorizontal:12, backgroundColor:'white', borderRadius:14},
  filter: {paddingHorizontal:15, backgroundColor:'#FFF'},
});
