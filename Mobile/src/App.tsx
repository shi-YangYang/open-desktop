import React, {useEffect, useState} from 'react';
import {BackHandler, type FlatList, Keyboard, Platform, ScrollView, StyleSheet, Text, View} from 'react-native';
import {MD3LightTheme, PaperProvider} from 'react-native-paper';
import {Laptop, MonitorSmartphone, Settings2} from 'lucide-react-native';
import {useMobileState, send, type AppState, type Device, type Page} from './model';
import {Access} from './Access';
import {Opening} from './Opening';
import {Control, type ManualRetry} from './Control';
import {allDevices, DevicePassword, Devices, type DeviceFilters} from './Devices';
import {Settings} from './Settings';
import {Remote, SessionTabs} from './Remote';
import {blue, line, mist, muted, Notice, surface, Tap} from './ui';

const theme = {...MD3LightTheme, colors:{...MD3LightTheme.colors, primary:blue, background:surface}};
const menu = [
  {id:'control', label:'控制', icon:Laptop},
  {id:'devices', label:'设备', icon:MonitorSmartphone},
  {id:'settings', label:'设置', icon:Settings2},
] as const;

// Keep navigation within this login only. A remote tab unmounts the manual
// connection form (including its password), but not the device filters.
function SignedIn({state}: {state: AppState}) {
  const [page, setPage] = useState<Page>('control');
  const [filters, setFilters] = useState(allDevices);
  const anchor = React.useRef<string | undefined>(undefined);
  const [number, remember] = useState('');
  // Consume the number on the first return to the form, or forget it as
  // soon as pairing succeeds. No code is replayed on cancel or sign-out.
  React.useLayoutEffect(() => {
    if (!state.session || state.session.online || page !== 'control') remember('');
  }, [state.session?.id, state.session?.online, state.message, page]);
  return state.session ? <Remote key={state.session.id} state={state} active={state.session}/> :
    <Workspace state={state} page={page} setPage={setPage} filters={filters} anchor={anchor}
      retry={{number:state.message ? number : '', remember}}
      setFilters={next => {anchor.current = undefined; setFilters(next);}}/>;
}

function Workspace({state, page, setPage, filters, setFilters, anchor, retry}: DeviceFilters & {
  state:AppState; page:Page; setPage:(page:Page)=>void; retry:ManualRetry;
}) {
  const deviceList = React.useRef<FlatList<Device>>(null);
  const [target, setTarget] = useState<Device>();
  const [typing, setTyping] = useState(false);
  const [size, setSize] = useState({width:0, height:0});
  const wide = size.width >= 685 && size.width > size.height;
  const split = wide && size.width >= 784;
  const locked = state.tabs.length > 0;
  const current = locked && page === 'settings' ? 'control' : page;
  useEffect(() => {
    const show = Keyboard.addListener('keyboardDidShow', () => setTyping(true));
    const hide = Keyboard.addListener('keyboardDidHide', () => setTyping(false));
    return () => {show.remove(); hide.remove();};
  }, []);
  useEffect(() => {
    const back = BackHandler.addEventListener('hardwareBackPress', () => {
      if (current !== 'control') {setPage('control'); return true;}
      const previous = state.tabs.find(tab => tab.resume) ?? state.tabs[state.tabs.length-1];
      if (previous) {send('tab', {id:previous.id}); return true;}
      return false;
    });
    return () => back.remove();
  }, [current, state.tabs]);

  function go(next: Page) {
    Keyboard.dismiss();
    if (current === 'devices' && next === current) {
      anchor.current = undefined;
      deviceList.current?.scrollToOffset({offset:0, animated:true});
    }
    setPage(next);
  }
  const nav = <View style={[s.nav, wide && s.rail]} accessibilityRole="tablist">
    {menu.map(({id, icon:Icon, label}) => {
      const active = current === id;
      const inactive = locked && id === 'settings';
      const color = active ? blue : muted;
      const update = id === 'settings' && state.updates?.available;
      return <Tap key={id} label={update ? '设置，有新版本' : label} role="tab" disabled={inactive} selected={active}
        style={[s.tab, wide && s.side, inactive && {opacity:.4}]} onPress={() => go(id)}>
        <View style={s.tabLabel}>
          <View style={[s.icon, active && {backgroundColor:mist}]}>
            <Icon size={23} strokeWidth={active ? 2.35 : 1.85} color={color}/>
            {update && <View style={s.update}/>}
          </View>
          <Text style={{color, fontSize:12, fontWeight:active ? '700' : '500'}}>{label}</Text>
        </View>
      </Tap>;
    })}
  </View>;
  return <View style={s.root} onLayout={event => setSize(event.nativeEvent.layout)}>
    {locked && <SessionTabs state={state}/>}
    <View style={[s.root, wide && {flexDirection:'row'}]}>
      {wide && nav}
      {current === 'devices' ? <View style={s.root}>
        <Devices {...state} list={deviceList} choose={setTarget} filters={filters} setFilters={setFilters} anchor={anchor}/>
      </View> : <ScrollView key={current} keyboardShouldPersistTaps="handled" keyboardDismissMode="on-drag"
        automaticallyAdjustKeyboardInsets={Platform.OS === 'ios'} showsVerticalScrollIndicator={false}
        contentContainerStyle={s.content}>
        <View style={[s.column, split && current === 'control' && s.expanded]}>
          {current === 'settings' && <Notice text={state.message} dismiss={() => send('dismiss')}/>}
          {current === 'control' ? <Control state={state} choose={setTarget} split={split} retry={retry}
            devices={() => {setFilters(allDevices); go('devices');}}/> :
            <Settings {...state}/>}
        </View>
      </ScrollView>}
      {!wide && !typing && nav}
    </View>
    {target && <DevicePassword target={target} state={state} close={() => setTarget(undefined)}/>}
  </View>;
}

export default function App() {
  const state = useMobileState();
  const [entered, setEntered] = useState(false);
  const starting = !state || (state.phase === 'server' && state.fixed && state.busy);
  return <PaperProvider theme={theme}>
    {/* Native hosts own the system bars and safe area, including on rotation. */}
    <View style={[s.root, state?.session?.landscape && {backgroundColor:'transparent'}]}>
      {state && (!starting || entered) && (state.phase !== 'ready' ?
        <Access key={state.phase} state={state}/> : <SignedIn state={state}/>)}
      {!entered && <Opening ready={!starting} finish={setEntered}/>}
    </View>
  </PaperProvider>;
}

const s = StyleSheet.create({
  root:{flex:1, backgroundColor:surface},
  content:{flexGrow:1, alignItems:'center'},
  column:{flexGrow:1, width:'100%', maxWidth:596, paddingHorizontal:20, paddingTop:8, paddingBottom:26},
  expanded:{maxWidth:1050, paddingBottom:14},
  nav:{flexDirection:'row', borderTopWidth:StyleSheet.hairlineWidth, borderColor:line,
    paddingHorizontal:10, paddingTop:8, paddingBottom:7, backgroundColor:'#FFF'},
  tab:{flex:1, minHeight:54},
  side:{flex:0, width:72, minHeight:76},
  tabLabel:{alignItems:'center', gap:3},
  icon:{borderRadius:18, width:53, minHeight:31, justifyContent:'center', alignItems:'center'},
  update:{position:'absolute', top:3, right:7, width:7, height:7, borderRadius:4, backgroundColor:blue},
  rail:{flexDirection:'column', justifyContent:'center', borderRightWidth:StyleSheet.hairlineWidth, paddingHorizontal:6},
});
