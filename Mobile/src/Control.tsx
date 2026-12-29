import React, {useRef, useState} from 'react';
import {Keyboard, Platform, StyleSheet, Text, TextInput, useWindowDimensions, View} from 'react-native';
import {ArrowRight, ChevronRight, Link2, LockKeyhole, Monitor, PencilLine, ScanLine, Smartphone, X} from 'lucide-react-native';
import {Displays, Mark, Tide} from './Artwork';
import {accountShare, Computer, connectable} from './Devices';
import {blue, ink, muted, Notice, Primary, Row, styles as ui, Tap, teal} from './ui';
import {completeInvitation, send, type AppState} from './model';
import {deviceOrder} from '../../Shared/Directory';

export function Control({state, devices, split, initialNumber}: {state: AppState; devices: () => void; split: boolean; initialNumber: string}) {
  const {width, height, fontScale} = useWindowDimensions();
  const input = useRef<React.ComponentRef<typeof TextInput>>(null);
  const name = useRef<React.ComponentRef<typeof TextInput>>(null);
  const pin = useRef<React.ComponentRef<typeof TextInput>>(null);
  const [linkMode, setLinkMode] = useState(false);
  const [value, setValue] = useState(initialNumber);
  const [password, setPassword] = useState('');
  const [draft, setDraft] = useState(state.name);
  const [focus, setFocus] = useState<'target' | 'password'>();
  const [submitted, setSubmitted] = useState(false);
  const compact = height < 700;
  const narrow = width < 380 || (split && width < 860) || fontScale > 1.18;
  const reconnecting = state.stale || state.retrying || state.offline;
  const online = reconnecting ? [] : state.devices.filter(row =>
    connectable(row) && !state.tabs.some(tab => tab.device === row.id));
  const sharing = online.filter(row => row.sharing);
  const choices = (sharing.length ? sharing : online).sort(deviceOrder(connectable, false));
  const shortcut = choices.length === 1 ? choices[0] :
    choices.find(row => (row.favorite || row.lastConnected) && (accountShare(row) ||
      (!row.unbound && row.canReturn && !row.needsPassword && !row.needsCode)));
  const slim = compact || choices.length > 0;
  const number = value.replace(/\s/g, '').replace(/[０-９]/g, c => String(c.charCodeAt(0) - 0xff10))
    .replace(/^(\d{3})[-－](\d{3})[-－](\d{3})$/, '$1$2$3');
  const validNumber = /^[1-9][0-9]{8}$/.test(number);
  const known = !linkMode && validNumber && !reconnecting
    ? state.devices.find(row => row.number === number && (row.unbound || row.enabled) && row.online && !row.connected)
    : undefined;
  const direct = accountShare(known);
  const hostLocked = known?.hostLocked;
  const returning = known?.canReturn && !known.needsCode && !known.needsPassword && !hostLocked ? known : undefined;
  const error = linkMode ? (completeInvitation(value) ? '' : '请粘贴完整配对链接。')
    : !validNumber ? '请输入 9 位设备代码。'
    : (direct || !password && returning || /^[0-9]{4,8}$/.test(password)) ? '' : '请输入 4～8 位数字连接密码。';
  function saveName() {
    const value = draft.trim();
    setDraft(value);
    if (value !== state.name) send('name', {value});
  }
  function clearEntry() {
    setValue('');
    setPassword('');
    setSubmitted(false);
  }
  function switchEntry() {
    clearEntry();
    setLinkMode(!linkMode);
    requestAnimationFrame(() => input.current?.focus());
  }
  function connect() {
    if (hostLocked) return;
    if (error) {
      setSubmitted(true);
      if (validNumber && !linkMode) pin.current?.focus();
      else input.current?.focus();
      return;
    }
    Keyboard.dismiss();
    clearEntry();
    if (linkMode) send('connect', {name:draft.trim(), link:value.trim()});
    else if (direct && known) {
      if (known.unbound) send('connect', {name:draft.trim(), number, password:''});
      else send('join', {id:known.id});
    } else if (known?.needsPassword) send('join', {id:known.id, password});
    else if (returning && !password) send('join', {id:returning.id});
    else send('connect', {name:draft.trim(), number, password});
  }
  function scan() {
    Keyboard.dismiss();
    saveName();
    clearEntry();
    send('scan');
  }
  const hero = <View style={[s.hero, {minHeight:slim ? 180 : 248}]}>
    <Tide/>
    <View pointerEvents="none" style={[s.displays, {width:narrow ? '46%' : '52%'}]}>
      <Displays/>
    </View>
    <View style={[s.copy, slim && {paddingVertical:17}, narrow && {paddingLeft:17}]}>
      <Text style={[s.heroTitle, narrow && {fontSize:24}]} maxFontSizeMultiplier={1.22}>连接电脑</Text>
      <Text style={s.tip} maxFontSizeMultiplier={1.16}>
        {narrow ? '在电脑上打开\n「共享本机」' : '电脑上打开「共享本机」'}
      </Text>
      <View style={{marginTop:slim ? 17 : 34, alignSelf:'flex-start'}}>
        <Primary title={state.canScan ? '扫码连接' : linkMode ? '设备代码' : '粘贴链接'}
          onPress={state.canScan ? scan : switchEntry}
          icon={state.canScan ? ScanLine : linkMode ? Monitor : Link2} inverted small={narrow || slim}/>
      </View>
    </View>
  </View>;

  function choose(number: string) {
    setLinkMode(false);
    setValue(number);
    setPassword('');
    setSubmitted(false);
    requestAnimationFrame(() => pin.current?.focus());
  }

  const quick = !shortcut && choices.length > 1 ? <Tap label="选择设备" onPress={devices} style={[ui.card, s.picker]}>
    <Text style={ui.title}>{choices.length} 台电脑{sharing.length ? '正在共享' : '在线'}</Text>
    <Text style={[ui.link, {marginLeft:'auto'}]}>选择设备</Text><ChevronRight size={16} color={blue}/>
  </Tap> : shortcut && <View style={s.quick}>
    <View style={s.quickHead}>
      <Text style={ui.title}>我的电脑</Text>
      <Tap label="全部设备" onPress={devices} style={{paddingHorizontal:4}}>
        <Text style={ui.link}>{choices.length > 1 ? '全部 ' + choices.length + ' 台' : '全部设备'}</Text>
        <ChevronRight size={16} color={blue}/>
      </Tap>
    </View>
    <Computer name={draft.trim()} row={shortcut} stale={false} choose={choose}/>
  </View>;
  return <>
    <View style={[s.head, compact && s.shortHead]}>
      <View style={s.brand}><Mark/><Text style={s.wordmark} numberOfLines={1} adjustsFontSizeToFit>Open Desktop</Text></View>
      <View style={s.health}>
        <View style={[ui.dot, reconnecting && {backgroundColor:'#E1A13F'}]}/>
        <Text style={{fontSize:13, fontWeight:'500', color:reconnecting ? '#90600B' : teal}}>
          {reconnecting ? '重新连接中' : '服务在线'}
        </Text>
      </View>
    </View>
    <View style={split ? s.split : undefined}>
      {!split && quick}
      <View style={[s.shell, split && {flex:1.16}]}>
        {hero}
        <View style={s.manual}>
          <View style={[s.entry, focus === 'target' && s.focused, submitted && !!error && !validNumber && s.invalid]}>
            {linkMode ? <Link2 color={muted} size={21}/> : <Monitor color={muted} size={21}/>}
            <TextInput key={linkMode ? 'link' : 'number'} ref={input} value={value}
              accessibilityLabel={linkMode ? '配对链接' : '设备代码'} placeholder={linkMode ? '粘贴配对链接' : '9 位设备代码'}
              placeholderTextColor="#7586A0" secureTextEntry={linkMode} autoCorrect={false} autoCapitalize="none"
              autoComplete="off" importantForAutofill="no" maxLength={linkMode ? 2048 : 16}
              keyboardType={linkMode ? 'default' : 'number-pad'} returnKeyType={linkMode || direct || returning ? 'go' : 'next'}
              onFocus={() => setFocus('target')} onBlur={() => setFocus(undefined)}
              onSubmitEditing={() => linkMode || direct || returning ? connect() : pin.current?.focus()}
              onChangeText={v => {
                setValue(v);
                setPassword('');
                setSubmitted(false);
                if (state.message) send('dismiss');
              }} style={[ui.textInput, s.entryText]}/>
            {!!value && <Tap label="清空输入" style={s.clear} onPress={clearEntry}><X size={17} color={muted}/></Tap>}
            {state.canScan && <Tap label={linkMode ? '使用设备代码' : '使用配对链接'} style={s.mode} onPress={switchEntry}>
              <Text style={s.modeLabel}>{linkMode ? '设备代码' : '配对链接'}</Text>
            </Tap>}
          </View>
          {!linkMode && !direct && <View style={[s.entry, focus === 'password' && s.focused, submitted && !!error && validNumber && s.invalid]}>
            <LockKeyhole color={muted} size={21}/>
            <TextInput ref={pin} autoFocus={!!initialNumber} accessibilityLabel="连接密码" editable={!hostLocked} placeholder={hostLocked ? '电脑已锁屏' : returning ? '免验证，可留空' : '4～8 位连接密码'}
              placeholderTextColor="#7586A0" secureTextEntry keyboardType="number-pad" autoComplete="off"
              importantForAutofill="no" maxLength={12} returnKeyType="go" value={password}
              onFocus={() => setFocus('password')} onBlur={() => setFocus(undefined)}
              onSubmitEditing={connect} onChangeText={v => {setPassword(v); setSubmitted(false);}}
              style={[ui.textInput, s.entryText]}/>
          </View>}
          {submitted && !!error && <Text style={s.error} accessibilityLiveRegion="polite">{error}</Text>}
          <Primary title={hostLocked ? '等待解锁' : '连接'} icon={ArrowRight} onPress={connect} disabled={!value.trim() || hostLocked}/>
        </View>
      </View>
      <View style={split && {flex:1}}>
        {split && quick}
        <Notice text={state.message} dismiss={() => send('dismiss')}/>
        <Text style={[ui.section, compact && {marginTop:split ? 0 : 15}]}>连接偏好</Text>
        <View style={ui.card}>
          <Row title="本机名称" icon={Smartphone} fixedTitle last>
            <TextInput ref={name} accessibilityLabel="本机名称" autoCorrect={false} onBlur={saveName}
              maxLength={32} value={draft} onChangeText={setDraft} returnKeyType="done"
              selectTextOnFocus style={[ui.textInput, s.name, width < 355 && {fontSize:14}]}
              placeholder={Platform.OS === 'android' ? 'Android 手机' : 'iOS 设备'}
              placeholderTextColor={muted}/>
            <Tap label="编辑本机名称" onPress={() => name.current?.focus()} style={s.edit}>
              <PencilLine size={16} color={muted}/>
            </Tap>
          </Row>
        </View>
      </View>
    </View>
  </>;
}

const s = StyleSheet.create({
  head:{flexDirection:'row', alignItems:'center', justifyContent:'space-between', gap:5, marginTop:18, marginBottom:31},
  shortHead:{marginTop:6, marginBottom:15},
  brand:{flexDirection:'row', alignItems:'center', gap:7, flexShrink:1},
  wordmark:{color:ink, fontSize:18, fontWeight:'800', letterSpacing:-.55, flexShrink:1},
  health:{flexDirection:'row', gap:6, alignItems:'center'},
  split:{flexDirection:'row', alignItems:'center', gap:21},
  hero:{justifyContent:'center', overflow:'hidden', backgroundColor:blue},
  copy:{paddingLeft:24, paddingVertical:26, alignItems:'flex-start'},
  heroTitle:{color:'#FFF', fontSize:28, letterSpacing:-.75, fontWeight:'800'},
  tip:{fontSize:13, lineHeight:19, color:'#F1F9FF', marginTop:9},
  displays:{position:'absolute', right:'1%', top:'6%', height:'88%'},
  picker:{padding:16, marginBottom:17},
  quick:{gap:6, marginBottom:17},
  quickHead:{flexDirection:'row', alignItems:'center', justifyContent:'space-between', paddingHorizontal:3},
  shell:{backgroundColor:'white', borderRadius:25, overflow:'hidden'},
  manual:{padding:15, gap:10},
  entry:{flexDirection:'row', alignItems:'center', borderRadius:16, paddingLeft:14, paddingRight:5,
    minHeight:56, gap:7, backgroundColor:'#F2F6FC', borderWidth:1.5, borderColor:'#F2F6FC'},
  entryText:{flex:1, minWidth:0},
  focused:{borderColor:'#639CFF', backgroundColor:'#F6FAFF'},
  invalid:{borderColor:'#DA7883'},
  mode:{paddingHorizontal:8},
  modeLabel:{color:blue, fontSize:14, fontWeight:'600'},
  clear:{width:26},
  error:{color:'#AA364B', marginLeft:4, fontSize:14},
  name:{flex:1, textAlign:'right', fontSize:15, paddingLeft:4},
  edit:{width:36, marginLeft:-5, marginRight:-9},
});
