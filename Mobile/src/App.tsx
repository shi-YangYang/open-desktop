import React, {useEffect, useState} from 'react';
import {BackHandler, Keyboard, Platform, ScrollView, StyleSheet, Text, View} from 'react-native';
import {MD3LightTheme, PaperProvider} from 'react-native-paper';
import {Laptop, MonitorSmartphone, Settings2} from 'lucide-react-native';
import {useMobileState, send, type AppState, type Device, type Page} from './model';
import {Access, Loading} from './Access';
import {Control} from './Control';
import {DevicePassword, Devices} from './Devices';
import {Settings} from './Settings';
import {Remote, SessionTabs} from './Remote';
import {blue, line, mist, muted, Notice, surface, Tap} from './ui';

const theme = {...MD3LightTheme, colors:{...MD3LightTheme.colors, primary:blue, background:surface}};
const menu = [
  {id:'control', label:'控制', icon:Laptop},
  {id:'devices', label:'设备', icon:MonitorSmartphone},
  {id:'settings', label:'设置', icon:Settings2},
] as const;

function Workspace({state}: {state: AppState}) {
  const [page, setPage] = useState<Page>('control');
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
      <ScrollView key={current} keyboardShouldPersistTaps="handled" keyboardDismissMode="on-drag"
        automaticallyAdjustKeyboardInsets={Platform.OS === 'ios'} showsVerticalScrollIndicator={false}
        contentContainerStyle={s.content}>
        <View style={[s.column, split && current === 'control' && s.expanded]}>
          {current !== 'control' && <Notice text={state.message} dismiss={() => send('dismiss')}/>}
          {current === 'control' ? <Control state={state} choose={setTarget} split={split} devices={() => go('devices')}/> :
            current === 'devices' ? <Devices {...state} choose={setTarget}/> : <Settings {...state}/>}
        </View>
      </ScrollView>
      {!wide && !typing && nav}
    </View>
    {target && <DevicePassword target={target} state={state} close={() => setTarget(undefined)}/>}
  </View>;
}

export default function App() {
  const state = useMobileState();
  return <PaperProvider theme={theme}>
    {/* Native hosts own the system bars and safe area, including on rotation. */}
    <View style={[s.root, state?.session?.landscape && {backgroundColor:'transparent'}]}>
      {!state ? <Loading/> : state.phase !== 'ready' ? <Access key={state.phase} state={state}/> :
        state.session ? <Remote key={state.session.id} state={state} active={state.session}/> :
        <Workspace state={state}/>}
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
