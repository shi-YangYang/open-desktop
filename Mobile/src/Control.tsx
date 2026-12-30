import React, {useRef, useState} from 'react';
import {Keyboard, Platform, Pressable, StyleSheet, Text, TextInput, useWindowDimensions, View} from 'react-native';
import {ArrowRight, ChevronRight, Link2, LockKeyhole, Monitor, PencilLine, ScanLine, Smartphone, Star, X} from 'lucide-react-native';
import {Displays, Mark, Tide} from './Artwork';
import {accountShare, connectable, needsPassword, openComputer, type Choose} from './Devices';
import {blue, ink, line, mist, muted, Notice, Primary, Row, styles as ui, Tap, teal, Tile} from './ui';
import {completeInvitation, send, type AppState} from './model';
import {deviceCode, deviceForCode, quickComputers} from '../../Shared/Directory';

export type ManualRetry = {number: string; remember: (number: string) => void};

export function Control({state, devices, split, choose, retry}: {
  state: AppState; devices: () => void; split: boolean; choose: Choose; retry: ManualRetry;
}) {
  const {width, height, fontScale} = useWindowDimensions();
  const input = useRef<React.ComponentRef<typeof TextInput>>(null);
  const name = useRef<React.ComponentRef<typeof TextInput>>(null);
  const pin = useRef<React.ComponentRef<typeof TextInput>>(null);
  const [linkMode, setLinkMode] = useState(false);
  const [value, setValue] = useState(retry.number);
  const [password, setPassword] = useState('');
  const [draft, setDraft] = useState(state.name);
  const [focus, setFocus] = useState<'target' | 'password'>();
  const [submitted, setSubmitted] = useState(false);
  const compact = height < 700;
  const narrow = width < 380 || (split && width < 860) || fontScale > 1.18;
  const reconnecting = state.retrying || state.offline || (state.stale && !state.checkingDevices);
  const unavailable = state.stale || reconnecting;
  const quick = quickComputers(state.devices,
    row => !unavailable && connectable(row) && !state.tabs.some(tab => tab.device === row.id),
    row => row.alias || row.name);
  const number = deviceCode(value);
  const validNumber = /^[1-9][0-9]{8}$/.test(number);
  const target = linkMode || unavailable ? undefined : deviceForCode(state.devices, number,
    row => row.online && !row.self && !row.saved && (row.unbound || row.enabled));
  const opened = target && !target.unbound && !target.hostLocked
    ? state.tabs.find(tab => tab.device === target.id) : undefined;
  const known = target?.connected ? undefined : target;
  const direct = accountShare(known);
  const hostLocked = target?.hostLocked;
  const returning = known?.canReturn && !known.needsCode && !known.needsPassword && !hostLocked ? known : undefined;
  const skipPassword = !!(linkMode || opened || direct);
  React.useLayoutEffect(() => {
    if (skipPassword || hostLocked) setPassword('');
  }, [skipPassword, hostLocked]);
  const error = linkMode ? (completeInvitation(value) ? '' : '请粘贴完整配对链接。')
    : !validNumber ? '请输入 9 位设备代码。'
    : (skipPassword || !password && returning || /^[0-9]{4,8}$/.test(password)) ? '' : '请输入 4～8 位数字连接密码。';
  function saveName() {
    const value = draft.trim();
    setDraft(value);
    if (value !== state.name) send('name', {value});
  }
  function clearEntry() {
    retry.remember('');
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
    if (password && !skipPassword) {
      retry.remember(number);
      setPassword('');
      setSubmitted(false);
    } else clearEntry();
    if (opened) send('tab', {id:opened.id});
    else if (linkMode) send('connect', {name:draft.trim(), link:value.trim()});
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
  const hero = <View style={[s.hero, {minHeight:compact ? 180 : 248}]}>
    <Tide/>
    <View pointerEvents="none" style={[s.displays, {width:narrow ? '46%' : '52%'}]}>
      <Displays/>
    </View>
    <View style={[s.copy, compact && {paddingVertical:17}, narrow && {paddingLeft:17}]}>
      <Text style={[s.heroTitle, narrow && {fontSize:24}]} maxFontSizeMultiplier={1.22}>连接电脑</Text>
      <Text style={s.tip} maxFontSizeMultiplier={1.16}>
        {narrow ? '在电脑上打开\n「共享本机」' : '电脑上打开「共享本机」'}
      </Text>
      <View style={{marginTop:compact ? 17 : 34, alignSelf:'flex-start'}}>
        <Primary title={state.canScan ? '扫码连接' : linkMode ? '设备代码' : '粘贴链接'}
          onPress={state.canScan ? scan : switchEntry}
          icon={state.canScan ? ScanLine : linkMode ? Monitor : Link2} inverted small={narrow || compact}/>
      </View>
    </View>
  </View>;

  const launcher = quick.total > 0 && <View style={s.quick}>
    <View style={s.quickHead}>
      <Text style={ui.title}>我的电脑{quick.total > quick.items.length ? ' · ' + quick.total : ''}</Text>
      <Tap label="全部设备" onPress={devices} style={{paddingHorizontal:4}}>
        <Text style={ui.link}>全部设备</Text>
        <ChevronRight size={16} color={blue}/>
      </Tap>
    </View>
    <View style={ui.card}>
      {quick.items.map(({row, name:label, detail, ambiguous}, index) => {
        const password = needsPassword(row);
        const hint = password ? '需密码' : row.needsCode ? '需验证码' : row.sharing ? '共享中' : '在线';
        const distinguish = ambiguous && detail;
        return <Pressable key={row.id} accessibilityRole="button" accessibilityLabel={'连接：' + label + (distinguish ? ' · ' + detail : '')}
          accessibilityHint={distinguish ? hint : [hint, detail].filter(Boolean).join(' · ')}
          onPress={() => {Keyboard.dismiss(); openComputer(row, draft.trim(), choose);}}
          style={({pressed}) => [s.shortcut, pressed && {backgroundColor:mist}]}>
          <Tile icon={Monitor}/>
          <View style={[s.shortcutBody, index > 0 && s.divider]}>
            <View style={{flex:1, gap:4}}>
              <View style={s.label}>
                <Text numberOfLines={2} textBreakStrategy="balanced" style={[ui.title, {flexShrink:1}]}>{label}</Text>
                {row.favorite && <Star color="#D99011" size={14} fill="#FFBC3C"/>}
              </View>
              <View style={s.label}>
                <View style={ui.dot}/>
                <Text style={s.hint}>{hint}</Text>
                {!!detail && <Text style={s.extra} numberOfLines={ambiguous ? 2 : 1}>{detail}</Text>}
              </View>
            </View>
            <View style={s.arrow}>
              {password || row.needsCode ? <LockKeyhole color={blue} size={16}/> : <ArrowRight color={blue} size={19}/>}
            </View>
          </View>
        </Pressable>;
      })}
    </View>
  </View>;
  return <>
    <View style={[s.head, (compact || quick.total > 0) && s.shortHead]}>
      <View style={s.brand}><Mark/><Text style={s.wordmark} numberOfLines={1} adjustsFontSizeToFit>Open Desktop</Text></View>
      <View style={s.health}>
        <View style={[ui.dot, reconnecting && {backgroundColor:'#E1A13F'}]}/>
        <Text style={{fontSize:13, fontWeight:'500', color:reconnecting ? '#90600B' : teal}}>
          {reconnecting ? '重新连接中' : '服务在线'}
        </Text>
      </View>
    </View>
    <View style={split ? s.split : undefined}>
      {!split && launcher}
      <View style={[s.shell, split && {flex:1.16}]}>
        {quick.total ? <View style={s.other}>
          <Text style={ui.title}>连接其他电脑</Text>
          <Tap label={state.canScan ? '扫码连接' : linkMode ? '设备代码' : '粘贴链接'} style={{paddingHorizontal:6}}
            onPress={state.canScan ? scan : switchEntry}>
            {state.canScan ? <ScanLine color={blue} size={19}/> : <Link2 color={blue} size={18}/>}
            <Text style={ui.link}>{state.canScan ? '扫码' : linkMode ? '设备代码' : '粘贴链接'}</Text>
          </Tap>
        </View> : hero}
        <View style={[s.manual, quick.total > 0 && {paddingTop:4}]}>
          <View style={[s.entry, focus === 'target' && s.focused, submitted && !!error && !validNumber && s.invalid]}>
            {linkMode ? <Link2 color={muted} size={21}/> : <Monitor color={muted} size={21}/>}
            <TextInput key={linkMode ? 'link' : 'number'} ref={input} value={value}
              accessibilityLabel={linkMode ? '配对链接' : '设备代码'} placeholder={linkMode ? '粘贴配对链接' : '9 位设备代码'}
              placeholderTextColor="#7586A0" secureTextEntry={linkMode} autoCorrect={false} autoCapitalize="none"
              autoComplete="off" importantForAutofill="no" maxLength={linkMode ? 2048 : 16}
              keyboardType={linkMode ? 'default' : 'number-pad'} returnKeyType={skipPassword || returning ? 'go' : 'next'}
              onFocus={() => setFocus('target')} onBlur={() => setFocus(undefined)}
              onSubmitEditing={() => skipPassword || returning ? connect() : pin.current?.focus()}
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
          {!skipPassword && <View style={[s.entry, focus === 'password' && s.focused, submitted && !!error && validNumber && s.invalid]}>
            <LockKeyhole color={muted} size={21}/>
            <TextInput ref={pin} accessibilityLabel="连接密码" editable={!hostLocked} placeholder={hostLocked ? '电脑已锁屏' : returning ? '免验证，可留空' : '4～8 位连接密码'}
              placeholderTextColor="#7586A0" secureTextEntry keyboardType="number-pad" autoComplete="off"
              importantForAutofill="no" maxLength={12} returnKeyType="go" value={password}
              onFocus={() => setFocus('password')} onBlur={() => setFocus(undefined)}
              onSubmitEditing={connect} onChangeText={v => {setPassword(v); setSubmitted(false);}}
              style={[ui.textInput, s.entryText]}/>
          </View>}
          {submitted && !!error && <Text style={s.error} accessibilityLiveRegion="polite">{error}</Text>}
          <Primary title={opened ? '返回会话' : hostLocked ? '等待解锁' : '连接'} icon={ArrowRight} onPress={connect} disabled={!value.trim() || hostLocked}/>
        </View>
      </View>
      <View style={split && {flex:1}}>
        {split && launcher}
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
  shortcut:{flexDirection:'row', alignItems:'center', gap:13, paddingLeft:16},
  shortcutBody:{flex:1, flexDirection:'row', alignItems:'center', gap:7, paddingRight:16, paddingVertical:14, minHeight:76},
  divider:{borderTopWidth:StyleSheet.hairlineWidth, borderTopColor:line},
  label:{flexDirection:'row', alignItems:'center', gap:6},
  hint:{fontSize:13, color:teal},
  extra:{flexShrink:1, color:muted, fontSize:13, fontVariant:['tabular-nums']},
  arrow:{width:34, height:34, borderRadius:13, backgroundColor:mist, alignItems:'center', justifyContent:'center'},
  other:{paddingLeft:18, paddingRight:12, paddingTop:9, flexDirection:'row', alignItems:'center', justifyContent:'space-between'},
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
