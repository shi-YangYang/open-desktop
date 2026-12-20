import React, {useRef, useState} from 'react';
import {Keyboard, Platform, StyleSheet, Text, TextInput, useWindowDimensions, View} from 'react-native';
import {ArrowRight, ChevronRight, Link2, Network, PencilLine, ScanLine, Smartphone, X} from 'lucide-react-native';
import {Displays, Mark, Tide} from './Artwork';
import {Computer} from './Devices';
import {blue, ink, muted, Notice, Option, Primary, Row, styles as ui, Tap, teal} from './ui';
import {completeInvitation, send, type AppState} from './model';

export function Control({state, devices, split}: {state: AppState; devices: () => void; split: boolean}) {
  const {width, height, fontScale} = useWindowDimensions();
  const input = useRef<React.ComponentRef<typeof TextInput>>(null);
  const name = useRef<React.ComponentRef<typeof TextInput>>(null);
  const [link, setLink] = useState('');
  const [draft, setDraft] = useState(state.name);
  const [focus, setFocus] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [relayOnly, setRelay] = useState(state.relayOnly);
  const compact = height < 700;
  const narrow = width < 380 || (split && width < 860) || fontScale > 1.18;
  const recent = !state.stale && state.devices.find(row => row.enabled && row.online && !row.connected);
  const slim = compact || !!recent;
  const valid = completeInvitation(link);
  const invalid = !valid && (submitted || (!!link.trim() && !'spark-sharkode://'.startsWith(link.trim())));
  function saveName() {
    const value = draft.trim();
    setDraft(value);
    if (value !== state.name) send('name', {value});
  }
  function clearLink() {
    input.current?.clear();
    setLink('');
    setSubmitted(false);
  }
  function connect(raw = link) {
    const value = raw.trim();
    if (!completeInvitation(value)) {setSubmitted(true); return;}
    Keyboard.dismiss();
    clearLink();
    send('connect', {link:value, name:draft.trim(), relayOnly});
  }
  function scan() {
    Keyboard.dismiss();
    saveName();
    clearLink();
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
        <Primary title={state.canScan ? '扫码连接' : '粘贴链接'}
          onPress={state.canScan ? scan : () => input.current?.focus()}
          icon={state.canScan ? ScanLine : Link2} inverted small={narrow || slim}/>
      </View>
    </View>
  </View>;

  const quick = recent && <View style={s.quick}>
    <View style={s.quickHead}>
      <Text style={ui.title}>我的电脑</Text>
      <Tap label="全部设备" onPress={devices} style={{paddingHorizontal:4}}>
        <Text style={ui.link}>全部设备</Text><ChevronRight size={16} color={blue}/>
      </Tap>
    </View>
    <Computer quick row={recent} stale={false}/>
  </View>;
  return <>
    <View style={[s.head, compact && s.shortHead]}>
      <View style={s.brand}><Mark/><Text style={s.wordmark} numberOfLines={1} adjustsFontSizeToFit>Open Desktop</Text></View>
      <View style={s.health}>
        <View style={[ui.dot, state.retrying && {backgroundColor:'#E1A13F'}]}/>
        <Text style={{fontSize:13, fontWeight:'500', color:state.retrying ? '#90600B' : teal}}>
          {state.retrying ? '重新连接中' : '服务在线'}
        </Text>
      </View>
    </View>
    <View style={split ? s.split : undefined}>
      {!split && quick}
      <View style={[s.shell, split && {flex:1.16}]}>
        {hero}
        <View style={s.manual}>
          <View style={[s.entry, focus && s.focused, invalid && {borderColor:'#DA7883'}]}>
            <Link2 color={focus ? blue : muted} size={21} strokeWidth={2}/>
            <TextInput ref={input} accessibilityLabel="配对链接" placeholder="粘贴配对链接"
              placeholderTextColor="#7586A0" secureTextEntry autoCorrect={false} autoCapitalize="none"
              autoComplete="off" importantForAutofill="no" maxLength={2048}
              returnKeyType="go"
              onFocus={() => setFocus(true)} onBlur={() => setFocus(false)}
              onSubmitEditing={event => connect(event.nativeEvent.text)}
              onChangeText={v => {setLink(v); setSubmitted(false); if (state.message) send('dismiss');}}
              style={[ui.textInput, s.entryText]}/>
            {!!link && <Tap label="清空配对链接" style={s.clear} onPress={clearLink}>
              <X size={17} color={muted}/>
            </Tap>}
            <Tap label="连接" disabled={!valid} onPress={() => connect()} style={[s.go, valid && {backgroundColor:blue}]}>
              <ArrowRight size={21} color={valid ? 'white' : '#7998C3'}/>
            </Tap>
          </View>
          {invalid && <Text style={s.error} accessibilityLiveRegion="polite">请填写完整配对链接。</Text>}
        </View>
      </View>
      <View style={split && {flex:1}}>
        {split && quick}
        <Notice text={state.message} dismiss={() => send('dismiss')}/>
        <Text style={[ui.section, compact && {marginTop:split ? 0 : 15}]}>连接偏好</Text>
        <View style={ui.card}>
          <Row title="本机名称" icon={Smartphone} fixedTitle>
            <TextInput ref={name} accessibilityLabel="本机名称" autoCorrect={false} onBlur={saveName}
              maxLength={32} value={draft} onChangeText={setDraft} returnKeyType="done"
              selectTextOnFocus style={[ui.textInput, s.name, width < 355 && {fontSize:14}]}
              placeholder={Platform.OS === 'android' ? 'Android 手机' : 'iOS 设备'}
              placeholderTextColor={muted}/>
            <Tap label="编辑本机名称" onPress={() => name.current?.focus()} style={s.edit}>
              <PencilLine size={16} color={muted}/>
            </Tap>
          </Row>
          <Option title="仅使用中转" icon={Network} last value={relayOnly} onChange={enabled => {
            setRelay(enabled);
            send('relayOnly', {enabled});
          }}/>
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
  quick:{gap:6, marginBottom:17},
  quickHead:{flexDirection:'row', alignItems:'center', justifyContent:'space-between', paddingHorizontal:3},
  shell:{backgroundColor:'white', borderRadius:25, overflow:'hidden'},
  manual:{padding:15},
  entry:{flexDirection:'row', alignItems:'center', borderRadius:16, paddingLeft:14, paddingRight:5,
    minHeight:56, gap:7, backgroundColor:'#F2F6FC', borderWidth:1.5, borderColor:'#F2F6FC'},
  entryText:{flex:1, minWidth:0},
  focused:{borderColor:'#639CFF', backgroundColor:'#F6FAFF'},
  go:{backgroundColor:'#E2EBF9', width:44, borderRadius:13},
  clear:{width:26},
  error:{color:'#AA364B', marginTop:10, marginLeft:4, fontSize:14},
  name:{flex:1, textAlign:'right', fontSize:15, paddingLeft:4},
  edit:{width:36, marginLeft:-5, marginRight:-9},
});
