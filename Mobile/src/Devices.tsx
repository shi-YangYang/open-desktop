import React, {useEffect, useRef, useState} from 'react';
import {FlatList, Keyboard, KeyboardAvoidingView, Modal, Platform, ScrollView, StyleSheet, Text, TextInput, View} from 'react-native';
import {Ellipsis, Monitor, MonitorCheck, Pencil, Search, Smartphone, Star, X} from 'lucide-react-native';
import {deviceOrder, deviceSearch, displayCode, favoriteEdit, groupFilters, inCollection, lastConnection} from '../../Shared/Directory';
import {editorKey, selectedGroup, type DeviceGroup} from '../../Shared/Directory/editor';
import {DeviceEditor, GroupEditor} from './DeviceEditor';
import {send, type AppState, type Device} from './model';
import {blue, line, mist, muted, Notice, Primary, red, styles as ui, Tap, teal, Tile} from './ui';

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

function Computer({row, stale, recent, edit, join, tab, group}: {
  row: Device; stale: boolean; recent: boolean; edit: () => void; join: () => void; tab?: string; group: React.ReactNode;
}) {
  const live = !stale && enabled(row) && row.online && !row.hostLocked;
  const second = recent && row.lastConnected ? lastConnection(row.lastConnected) :
    !stale && enabled(row) && row.online && detail(row);
  const label = row.alias || row.name;
  const stop = row.connected && !tab;
  const revoke = !!tab || (row.hostLocked && !row.connected);
  const title = tab ? '返回会话' : row.connected ? '断开连接' : row.needsCode ? '验证连接' : row.unbound || row.control ? '连接' : '查看';
  const canOpen = !!tab || (!stale && connectable(row));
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

export const allDevices = {query:'', online:false, filter:''};
export type DeviceFilters = {
  filters:typeof allDevices; setFilters:(filters:typeof allDevices)=>void;
  anchor: React.RefObject<string | undefined>;
};

// Group names have variable widths. After returning from a session or
// choosing a group from a card, bring its chip back into the visible rail.
function Collections({items, active, select}: {items:string[][]; active:string; select:(id:string)=>void}) {
  const rail = useRef<React.ComponentRef<typeof ScrollView>>(null);
  const frame = useRef({width:0, center:0});
  function reveal() {
    const {width, center} = frame.current;
    if (width) rail.current?.scrollTo({x:Math.max(0, center - width / 2), animated:false});
  }
  return <ScrollView ref={rail} horizontal style={{flexGrow:0}} showsHorizontalScrollIndicator={false}
    onLayout={event => {frame.current.width = event.nativeEvent.layout.width; reveal();}}
    keyboardShouldPersistTaps="handled" contentContainerStyle={s.collections}>
    {items.map(([id, label]) => {
      const selected = id === active;
      const chip = <Tap key={id} label={label} selected={selected} style={[s.chip, selected && {backgroundColor:mist}]}
        onPress={() => select(id)}>
        <Text style={{fontSize:14, fontWeight:'500', color:selected ? blue : muted}}>{label}</Text>
      </Tap>;
      if (!selected) return chip;
      return <View key={id} onLayout={event => {
        const {x, width} = event.nativeEvent.layout;
        frame.current.center = x + width / 2;
        reveal();
      }}>{chip}</View>;
    })}
  </ScrollView>;
}

function Separator() {
  return <View style={{height:13}}/>;
}

const visibility = {itemVisiblePercentThreshold:30};

export function Devices({devices, tabs, stale: outOfDate, name, message, retrying, offline, choose, deviceSave,
  filters, setFilters, list, checkingDevices, refreshingDevices, anchor}:
  AppState & DeviceFilters & {choose: Choose; list: React.RefObject<FlatList<Device> | null>}) {
  const stale = outOfDate || retrying || offline;
  const {query, online, filter} = filters;
  const restoring = useRef(!!anchor.current);
  const layout = useRef({content:0, viewport:0, frame:0});
  const previous = useRef(filters);
  useEffect(() => {
    if (previous.current === filters) return;
    restoring.current = false;
    previous.current = filters;
    list.current?.scrollToOffset({offset:0, animated:false});
  }, [list, filters]);
  const [managing, setManaging] = useState<DeviceGroup>();
  const [editing, setEditing] = useState<string>();
  const selected = editing && devices.find(row => editorKey(row) === editing && editable(row));
  useEffect(() => {
    if (editing && !selected && !stale) setEditing(undefined);
  }, [editing, selected, stale]);
  const self = devices.find(row => row.self);
  const {groups, collection, ungrouped} = groupFilters(devices, filter);
  const group = selectedGroup(devices, collection);
  const matches = deviceSearch(query);
  const localName = name.trim() || (Platform.OS === 'android' ? 'Android 手机' : 'iOS 设备');
  const localOnline = !stale;
  const showLocal = (!collection || (self && inCollection(self, collection))) &&
    (!online || localOnline) && matches(localName + ' 本机', self);
  const onlineNow = (row: Device) => !stale && row.online && enabled(row);
  const rows = devices.filter(d => !d.self && !(stale && d.unbound && !d.saved) && (!online || onlineNow(d)) &&
    inCollection(d, collection) && matches(d.name, d, d.number))
    .sort(deviceOrder(onlineNow, collection === 'recent', row => row.alias || row.name));
  // The header and cards have variable heights. An initialScrollIndex
  // before measurement leaves a blank spacer on Android. Seek by identity
  // once the directory is fresh, advancing only as each batch is laid out.
  function restorePosition() {
    const size = layout.current;
    if (!restoring.current || stale || !size.content || !size.viewport) return;
    cancelAnimationFrame(size.frame);
    size.frame = requestAnimationFrame(() => {
      if (!restoring.current) return;
      const index = rows.findIndex(row => editorKey(row) === anchor.current);
      if (index > 0) list.current?.scrollToIndex({index, animated:false});
      else {restoring.current = false; anchor.current = undefined;}
    });
  }
  useEffect(() => {
    restorePosition();
    return () => cancelAnimationFrame(layout.current.frame);
  });
  const tabOf = (row: Device) => !row.unbound ? tabs.find(t => t.device === row.id)?.id : undefined;
  const only = !stale && !showLocal && query.trim() && rows.length === 1 ? rows[0] : undefined;
  const target = only && (tabOf(only) || connectable(only)) ? only : undefined;
  function join(row: Device) {
    Keyboard.dismiss();
    const tab = tabOf(row);
    if (tab) send('tab', {id:tab});
    else if (!stale) openComputer(row, name, choose);
  }
  const collections = [['', '全部'], ['favorite', '收藏'], ['recent', '最近连接']];
  if (ungrouped) collections.push(['ungrouped', '未分组']);
  collections.push(...groups.map(label => ['group:' + label, label]));
  function groupTag(group?: string) {
    if (!group) return null;
    const value = 'group:' + group;
    const active = collection === value;
    return <Tap label={(active ? '取消分组筛选：' : '查看分组：') + group} selected={active} style={{flexShrink:1}}
      onPress={() => {Keyboard.dismiss(); setFilters({...filters, query:'', filter:active ? '' : value});}}>
      <Text style={[s.group, active && {color:blue}]} numberOfLines={1}>{group}</Text>
      {active && <X color={blue} size={14}/>}
    </Tap>;
  }
  const header = <View>
    <Notice text={message} dismiss={() => send('dismiss')}/>
    <View style={s.toolbar}>
      <Text style={[ui.heading, {flex:1}]}>我的设备</Text>
      {group && <Tap label={'管理分组：' + group.from} disabled={stale} onPress={() => {Keyboard.dismiss(); setManaging(group);}}>
        <Pencil size={15} color={blue}/><Text style={ui.link}>管理分组</Text>
      </Tap>}
    </View>
    {(devices.some(row => !row.self) || query || online) ? <View style={s.filters}>
      <View style={s.search}>
        <Search color={muted} size={18}/>
        <TextInput style={[ui.textInput, {flex:1, fontSize:15}]} value={query} autoCorrect={false}
          maxLength={64} onChangeText={value => setFilters({...filters, query:value})} accessibilityLabel="搜索设备"
          placeholder="名称、分组或代码" accessibilityHint="也可以输入设备备注" placeholderTextColor={muted}
          returnKeyType={target ? 'go' : 'search'}
          onSubmitEditing={({nativeEvent}) => {if (target && nativeEvent.text === query) join(target);}}/>
        {!!query && <Tap label="清除搜索" onPress={() => setFilters({...filters, query:''})}><X color={muted} size={17}/></Tap>}
      </View>
      <Tap label="仅在线" selected={online} style={[s.filter, online && {backgroundColor:mist}]}
        onPress={() => setFilters({...filters, online:!online})}>
        <Text style={{fontSize:14, color:online ? blue : muted}}>仅在线</Text>
      </Tap>
    </View> : null}
    {(devices.some(editable) || !!collection) && <Collections items={collections} active={collection}
      select={filter => setFilters({...filters, filter})}/>}
    {showLocal && <View style={[ui.card, {marginBottom:13}]}>
      <DeviceHeading row={self} label={self?.alias || localName} stale={stale} edit={() => setEditing(self && editorKey(self))}/>
      <View style={s.summary}>
        <View style={s.labels}>
          <View style={s.status}>
            <View style={[ui.dot, !localOnline && {backgroundColor:'#9DAEC6'}]}/>
            <Text style={[s.caption, localOnline && {color:teal}]}>{localOnline ? '在线' : checkingDevices ? '正在更新' : '正在重连'}</Text>
          </View>
          {collection === 'recent' && !!self?.lastConnected &&
            <Text style={s.detail}>{lastConnection(self.lastConnected)}</Text>}
        </View>
      </View>
      {!!self?.group && <View style={s.manage}>{groupTag(self.group)}</View>}
    </View>}
  </View>;
  return <>
    <FlatList ref={list} data={rows} keyExtractor={row => row.id} ListHeaderComponent={header}
      viewabilityConfig={visibility}
      onScrollBeginDrag={() => {restoring.current = false;}}
      onLayout={event => {layout.current.viewport = event.nativeEvent.layout.height; restorePosition();}}
      onContentSizeChange={(_, h) => {layout.current.content = h; restorePosition();}}
      onScrollToIndexFailed={() => {
        const {content, viewport} = layout.current;
        list.current?.scrollToOffset({offset:Math.max(0, content - viewport), animated:false});
      }}
      onViewableItemsChanged={({viewableItems}) => {
        const first = viewableItems[0];
        if (stale || !first) return;
        // Even a measured row can be clamped near the end of the current
        // batch. Don't remember that intermediate position as our target.
        if (restoring.current && anchor.current && editorKey(first.item) !== anchor.current &&
            viewableItems[viewableItems.length - 1].index !== rows.length - 1) return;
        restoring.current = false;
        anchor.current = first.index ? editorKey(first.item) : undefined;
      }}
      refreshing={!!refreshingDevices} onRefresh={() => send('refreshDevices')}
      initialNumToRender={8} windowSize={5} ItemSeparatorComponent={Separator}
      style={s.list} contentContainerStyle={s.content}
      showsVerticalScrollIndicator={false} keyboardShouldPersistTaps="handled" keyboardDismissMode="on-drag"
      automaticallyAdjustKeyboardInsets={Platform.OS === 'ios'}
      renderItem={({item:row}) => <Computer row={row} stale={stale} tab={tabOf(row)} join={() => join(row)}
        recent={collection === 'recent'} group={groupTag(row.group)} edit={() => setEditing(editorKey(row))}/>}
      ListEmptyComponent={showLocal ? undefined : stale ?
        <Text accessibilityLiveRegion="polite" style={s.caption}>
          {checkingDevices || refreshingDevices ? '正在更新设备状态…' : '暂时无法获取设备状态，正在重试…'}
        </Text> : <Tap label="重置筛选" onPress={() => setFilters(allDevices)}>
        <Text style={{color:muted}}>没有匹配的设备</Text><Text style={ui.link}>重置</Text>
      </Tap>}/>
    {managing && <GroupEditor initial={managing} live={group} groups={groups} stale={stale} result={deviceSave}
      close={() => setManaging(undefined)} saved={to => {
        setManaging(undefined);
        setFilters({...filters, filter:to ? 'group:' + to : 'ungrouped', query:query.trim() === managing.from ? '' : query});
      }}/>}
    {selected && <DeviceEditor key={editing} row={selected} groups={groups} stale={stale} result={deviceSave} close={() => setEditing(undefined)}
      canDisconnect={selected.canReturn && !selected.connected && !selected.hostLocked && !tabs.some(t => t.device === selected.id)}/>}
  </>;
}

const s = StyleSheet.create({
  list: {flex:1, alignSelf:'center', width:'100%', maxWidth:596},
  content: {paddingHorizontal:20, paddingTop:8, paddingBottom:26},
  toolbar: {flexDirection:'row', alignItems:'center', gap:8},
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
