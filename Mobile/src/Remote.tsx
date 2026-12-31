import React, {useEffect, useRef, useState} from 'react';
import {BackHandler, Keyboard, KeyboardAvoidingView, Platform, Pressable, ScrollView, StyleSheet, Text, TextInput, useWindowDimensions, View} from 'react-native';
import {
  Activity, ArrowUp, AudioLines, Check, ChevronRight, CircleStop, Clipboard, Expand,
  FileUp, Focus, Keyboard as Keys, Maximize, Monitor, Mouse, Pause, Play, Plus,
  RotateCw, Scaling, Settings, SlidersHorizontal, VolumeX, X, type LucideIcon,
} from 'lucide-react-native';
import {blue, ink, line, mist, muted, Notice, red, styles as ui, Tap} from './ui';
import {send, type Session, type AppState, type Tool, type Transfer} from './model';
import {sessionLabels} from '../../Shared/Directory';
import {fileSize} from '../../Shared/fileSize';
import {DataFlow} from './DataFlow';

const shortcuts = [
  'Esc', 'Tab', '←', '↑', '↓', '→', '⌫', '↩', 'space', '⌘|c', '⌘|v', '⌘|z', '⌘|a', '⌘|x', '⌘|s', '⌘|f',
  '⌘|⇧|z', 'Home', 'End', 'PageUp', 'PageDown', 'Del', 'Insert', '⌥|Tab', '⌃|⇧|Esc', 'inputSource',
  '⌥|F4', 'Win|d', ...Array.from({length:24}, (_, i) => 'F' + (i+1)),
];
type Dispatch = (tool: Tool, value?: string) => void;

export function SessionTabs({state, children}: {state: AppState; children?: React.ReactNode}) {
  const rail = useRef<React.ComponentRef<typeof ScrollView>>(null);
  const [width, setWidth] = useState(0);
  const floating = !!state.session?.landscape;
  const labels = sessionLabels(state.tabs);
  const current = state.session?.id ?? state.tabs.find(tab => tab.resume)?.id;
  // Keep two entire targets visible even on a small phone. For more tabs
  // scroll by whole slots so the selected target never gets clipped.
  const columns = Math.min(labels.length, Math.max(2, Math.floor((width - 6) / 89)));
  const slot = width && columns > 1 ? Math.max(50, (width - 6) / columns) : 0;
  const compact = slot > 0 && slot < 138;
  const currentIndex = state.tabs.findIndex(tab => tab.id === current);
  const reveal = () => {
    if (slot) rail.current?.scrollTo({x:Math.max(0, currentIndex - columns + 1) * slot, animated:false});
  };
  useEffect(reveal, [slot, currentIndex, columns]);
  return <View style={[s.tabLine, floating && s.floatingTabs]}>
    {state.session && !floating && <Tap label="连接另一台电脑" onPress={() => send('home')} style={s.plus}>
      <Plus size={19} color={blue}/>
    </Tap>}
    <ScrollView ref={rail} horizontal style={{flex:1}} contentContainerStyle={s.tabs}
      showsHorizontalScrollIndicator={labels.length > columns} snapToInterval={slot || undefined}
      onLayout={event => setWidth(event.nativeEvent.layout.width)} onContentSizeChange={reveal}>
      {state.tabs.map(({id}, index) => {
        const title = labels[index]!;
        const selected = id === state.session?.id;
        return <Tap key={id} label={title} selected={selected} onPress={() => send(selected ? 'rename' : 'tab', {id})}
          longPress={() => send('rename', {id})} style={[s.tab, slot ? {width:slot-6} : undefined,
            compact && {paddingHorizontal:4}, selected && {backgroundColor:mist}]}>
          {!compact && <Monitor size={16} color={selected ? blue : muted}/>}
          <Text numberOfLines={1} ellipsizeMode="middle" adjustsFontSizeToFit={compact} minimumFontScale={0.88}
            style={[s.name, selected && {color:blue}]}>{title}</Text>
        </Tap>;
      })}
    </ScrollView>
    {children}
  </View>;
}

function Command({title, icon: Icon, active, disabled, onPress, layout}: {
  title: string; icon: LucideIcon; active?: boolean; disabled?: boolean; onPress: () => void; layout: 'dock' | 'compact' | 'floating';
}) {
  const color = active ? blue : ink;
  return <Tap label={title} disabled={disabled} selected={active} onPress={onPress}
    style={[layout === 'floating' ? s.floating : layout === 'compact' ? s.compactCommand : s.command, active && s.selected, disabled && {opacity:.42}]}>
    <View style={s.commandInner}>
      <Icon size={20} strokeWidth={1.9} color={color}/>
      <Text style={[s.caption, {color}]}>{title}</Text>
    </View>
  </Tap>;
}

function KeyBar({run, active}: {run: Dispatch; active: Session}) {
  const [text, setText] = useState('');
  function submit() {
    if (!text || !active.frame) return;
    run('text', text);
    setText('');
  }
  return <View style={s.keyboard}>
    <ScrollView horizontal keyboardShouldPersistTaps="always" showsHorizontalScrollIndicator={false}
      contentContainerStyle={s.tools}>
      <Tap label="外接键盘" onPress={() => {Keyboard.dismiss(); run('hardware');}}
        selected={active.hardware} style={[s.key, active.hardware && s.selected]}>
        <Text style={ui.link}>{active.hardware ? '停止转发' : '外接键盘'}</Text>
      </Tap>
      {shortcuts.map(key => {
        const label = key === 'space' ? '空格' : key === 'inputSource' ? '切换输入法' : key.replace(/\|/g, '+');
        return <Tap key={key} label={label} onPress={() => run('key', key)} style={s.key}>
          <Text style={s.keyText}>{label}</Text>
        </Tap>;
      })}
    </ScrollView>
    <View style={s.input}>
      <TextInput style={[ui.textInput, {flex:1}]} autoCorrect={false} onChangeText={setText}
        accessibilityLabel="输入到远程电脑" placeholder="输入到远程电脑" placeholderTextColor={muted}
        value={text} editable={active.frame} onSubmitEditing={submit} maxLength={1024}
        autoFocus={active.landscape} disableFullscreenUI={active.landscape}
        autoComplete="off" importantForAutofill="no" returnKeyType="send" submitBehavior="submit"/>
      <Tap label="输入" disabled={!text} onPress={submit} style={[s.circle, {backgroundColor:text ? blue : '#95B9F1'}]}>
        <ArrowUp size={20} color="#FFF"/>
      </Tap>
    </View>
  </View>;
}

function FileProgress({transfer:t, run}: {transfer: Transfer; run: Dispatch}) {
  const invited = Platform.OS === 'ios' && t.state === 'invited';
  const verified = Platform.OS === 'ios' && t.state === 'verified';
  const confirm = invited ? '接收' : '另存';
  const cancel = invited ? '拒绝' : verified ? '丢弃' : '取消';
  const progress = Math.floor(100*t.done/Math.max(1,t.size));
  const phase = invited ? '请求发送' : verified ? '校验通过' : t.state === 'reading' ? '读取中'
    : t.state === 'offered' ? '正在准备传输'
    : t.state === 'sent' ? '等待接收确认' : t.state === 'verified' ? '正在保存' + (progress ? ' ' + progress + '%' : '')
    : (t.state === 'receiving' ? '接收中 ' : '发送中 ') + progress + '%';
  return <View style={s.file}>
    <View style={{flex:1}}>
      <Text style={s.keyText} numberOfLines={2}>{t.name}</Text>
      <Text style={ui.detail}>{phase} · {fileSize(t.size)}</Text>
    </View>
    {(invited || verified) && <Tap label={confirm} onPress={() => run(invited ? 'accept' : 'save', t.id)}>
      <Check size={17} color={blue}/><Text style={ui.link}>{confirm}</Text>
    </Tap>}
    <Tap label={cancel} onPress={() => run('cancel',t.id)} style={{paddingHorizontal:5}}>
      <Text style={{fontSize:15, color:red}}>{cancel}</Text>
    </Tap>
  </View>;
}

// Video and input always stay native. In landscape the native host sizes this
// surface to the settings button until it needs to intercept taps on the menu.
export function Remote({state, active:a}: {state:AppState; active:Session}) {
  const [keys, setKeys] = useState(false);
  const [short, setShort] = useState(false);
  const narrow = useWindowDimensions().width < 400;
  const wide = !!a.landscape;
  const menu = wide && !!a.toolsOpen;
  const layout = wide ? 'floating' : short ? 'compact' : 'dock';
  const control = a.online && !a.readOnly && !a.paused && !a.locked;
  const fit = a.fill || (a.zoom ?? 1) > 1;
  const close = () => {
    Keyboard.dismiss();
    setKeys(false);
    send('remote', {id:a.id, tool:'tools', value:'close'});
  };
  const run: Dispatch = (tool, value) => {
    if (menu && tool !== 'key' && tool !== 'text') close();
    send('remote', {id:a.id, tool, value});
  };
  useEffect(() => {
    if (!control || !a.frame || (wide ? !menu : a.focused)) {
      setKeys(false);
      Keyboard.dismiss();
    }
  }, [control, wide, menu, a.focused, a.frame]);
  useEffect(() => {
    const back = BackHandler.addEventListener('hardwareBackPress', () => {
      if (menu) {close(); return true;}
      if (a.rightClick) {send('remote', {id:a.id, tool:'rightClick', value:'off'}); return true;}
      if (keys) {setKeys(false); return true;}
      if (!wide && a.focused) {send('remote', {id:a.id, tool:'focus'}); return true;}
      send('home');
      return true;
    });
    return () => back.remove();
  }, [a.id, a.focused, a.rightClick, keys, wide, menu]);
  if (wide && !menu) {
    return <Tap label="远控设置" style={[s.gear, a.rightClick && {backgroundColor:blue}]}
      onPress={() => run('tools', 'open')}>
      <Settings color="#FFF" size={24}/>
      {(a.paused || !!a.transfer?.state || !!a.message) && <View style={s.badge}/>}
    </Tap>;
  }
  const toolbar = <>
    {control && <Command layout={layout} title={a.rightClick ? '取消右键' : '右键'} icon={Mouse}
      active={a.rightClick} disabled={!a.frame} onPress={() => {
        Keyboard.dismiss();
        setKeys(false);
        run('rightClick', a.rightClick ? 'off' : 'on');
      }}/>}
    {control && <Command layout={layout} title="键盘" icon={Keys} disabled={!a.frame} active={keys}
      onPress={() => {
        Keyboard.dismiss();
        if (a.rightClick) send('remote', {id:a.id, tool:'rightClick', value:'off'});
        setKeys(!keys);
      }}/>}
    {a.online && !a.readOnly && <Command layout={layout} title={a.paused ? '恢复键鼠' : '暂停键鼠'}
      icon={a.paused ? Play : Pause} active={a.paused} onPress={() => run('pause')}/>}
    <Command layout={layout} title="画面" icon={Monitor} onPress={() => run('source')} disabled={!a.online}/>
    {a.quality && <Command layout={layout} title="画质" icon={SlidersHorizontal} onPress={() => run('quality')}/>}
    {a.zoom !== undefined && <Command layout={layout} title="缩放" icon={Scaling} disabled={!a.frame} onPress={() => run('zoom')}/>}
    {(wide || fit) && <Command layout={layout} title={fit ? '适应画面' : '铺满屏幕'}
      icon={fit ? Maximize : Expand} disabled={!a.frame} onPress={() => run('fit', fit ? 'fit' : 'fill')}/>}
    {a.sound && <Command layout={layout} title={a.playing ? '静音' : '声音'} icon={a.playing ? AudioLines : VolumeX}
      active={a.playing} onPress={() => run('sound')}/>}
    {!!a.clipboard && <Command layout={layout} title={a.clipboard} icon={Clipboard} active={a.clipboard !== '剪贴板'}
      onPress={() => run('clipboard')}/>}
    {a.files && <Command layout={layout} title="发送文件" icon={FileUp} onPress={() => run('file')} disabled={!!a.transfer?.state}/>}
  </>;
  const showTabs = !wide && !a.focused && !short;
  const rotate = <Tap label={wide ? '切换到竖屏' : '切换到横屏'} style={s.rotate} onPress={() => {
    if (!wide) {Keyboard.dismiss(); setKeys(false);}
    run('orientation', wide ? 'portrait' : 'landscape');
  }}>
    {(wide || showTabs) && <RotateCw size={17} color={blue}/>}
    <Text style={s.rotateText}>{wide ? '竖屏' : '横屏'}</Text>
  </Tap>;
  const header = <View style={[s.header, (short || wide) && s.shortHeader, wide && s.floatingHeader]}>
    {(wide || short && !a.focused) && <Tap label="切换或添加电脑" style={s.circle} onPress={() => send('home')}
      longPress={() => send('rename', {id:a.id})}>
      <Monitor size={19} color={blue}/>
    </Tap>}
    <View style={{flex:1, paddingRight:4}}>
      <Text numberOfLines={1} style={s.title}>{wide && a.frame ? a.title : a.status}</Text>
      {!!a.metrics && <Tap label="网络详情" disabled={!a.detail} style={{alignItems:'flex-start', minHeight:short ? 23 : 31}}
        onPress={() => run('stats')}>
        <Activity color={a.warning ? red : blue} size={14}/>
        <Text style={[s.caption, {color:a.warning ? red : muted}]} numberOfLines={1}>
          {showTabs && !narrow ? a.metrics : a.metrics.split(' · ', 2).join(' · ')}
        </Text>
        {a.detail && <ChevronRight color={muted} size={14}/>}
      </Tap>}
    </View>
    {!showTabs && rotate}
    {!wide && !a.locked && <Tap label={a.focused ? '还原' : '专注'} disabled={!a.online} style={s.circle} onPress={() => run('focus')}>
      {a.focused ? <Expand color={blue} size={20}/> : <Focus color={blue} size={20}/>}
    </Tap>}
    <Tap label="结束本次" style={s.stop} onPress={() => run('end')}>
      <CircleStop size={17} color={red}/><Text style={s.stopText}>结束</Text>
    </Tap>
  </View>;
  if (wide) {
    const dismiss = <Pressable accessible={false} style={StyleSheet.absoluteFill} onPress={close}/>;
    const hide = <Tap label="收起设置" style={s.gear} onPress={close}><X color="#FFF" size={24}/></Tap>;
    if (keys && control && a.frame) {
      return <KeyboardAvoidingView style={s.overlay} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
        {dismiss}
        <View style={s.keyRow}>
          <ScrollView style={{flex:1}} keyboardShouldPersistTaps="always">
            <KeyBar active={a} run={run}/>
          </ScrollView>
          {hide}
        </View>
      </KeyboardAvoidingView>;
    }
    return <View style={s.overlay}>
      {dismiss}
      <View style={s.topLine} pointerEvents="box-none">{header}{hide}</View>
      <ScrollView style={s.menu} contentContainerStyle={s.menuContent}>
        {state.tabs.length > 1 && <SessionTabs state={state}/>}
        <Notice text={a.message}/>
        {!a.locked && <>
          {a.transfer?.state ? <FileProgress transfer={a.transfer} run={run}/> : null}
          <View style={s.buttons}>{toolbar}</View>
        </>}
      </ScrollView>
    </View>;
  }
  const showFlow = !short && !a.focused && !a.locked && a.online && a.frame && !a.paused &&
    !keys && !a.transfer?.state && !a.message;
  return <View style={s.root} onLayout={e => setShort(e.nativeEvent.layout.height < 242)}>
    {showTabs && <SessionTabs state={state}>{rotate}</SessionTabs>}
    {header}
    <ScrollView style={showFlow && {flexGrow:0}} keyboardShouldPersistTaps="handled" automaticallyAdjustKeyboardInsets={Platform.OS === 'ios'}
      showsVerticalScrollIndicator={false} contentContainerStyle={[s.dock, short && {paddingTop:1}]}>
      <Notice text={a.message}/>
      {!a.focused && !a.locked && <>
        {a.transfer?.state ? <FileProgress transfer={a.transfer} run={run}/> : null}
        {control && keys && a.frame && <KeyBar active={a} run={run}/>}
        {short ? <ScrollView horizontal contentContainerStyle={[s.tools, s.toolbar]} keyboardShouldPersistTaps="handled">
          {toolbar}
        </ScrollView> : <View style={s.grid}>{toolbar}</View>}
      </>}
    </ScrollView>
    {showFlow && <DataFlow/>}
  </View>;
}

const s = StyleSheet.create({
  root:{flex:1},
  gear:{width:48, height:48, borderRadius:24, backgroundColor:'rgba(13,30,58,.84)',
    borderWidth:1, borderColor:'rgba(255,255,255,.34)'},
  badge:{position:'absolute', right:-3, top:-3, width:9, height:9, backgroundColor:'#39D9BB', borderRadius:5},
  overlay:{flex:1, padding:12, gap:10, alignItems:'flex-end'},
  topLine:{flexDirection:'row', gap:10, alignItems:'center', justifyContent:'flex-end', width:'100%', maxWidth:456},
  floatingHeader:{backgroundColor:'#FFF', flex:1, minHeight:48, borderRadius:16, paddingHorizontal:5,
    borderColor:'#D9E4F2', borderWidth:StyleSheet.hairlineWidth},
  menu:{width:'100%', maxWidth:456, flexGrow:0},
  menuContent:{gap:10},
  buttons:{flexDirection:'row', flexWrap:'wrap', justifyContent:'flex-end', gap:8},
  floating:{width:'23.4%', minHeight:64, borderRadius:16, backgroundColor:'#FFF',
    borderColor:'#D9E4F2', borderWidth:StyleSheet.hairlineWidth},
  keyRow:{width:'100%', maxHeight:'100%', flexDirection:'row', alignItems:'flex-start', gap:10,
    marginTop:'auto', alignSelf:'center', maxWidth:840},
  tabLine:{flexDirection:'row', alignItems:'center', paddingRight:12, backgroundColor:'#FFF',
    borderBottomWidth:StyleSheet.hairlineWidth, borderColor:line},
  floatingTabs:{borderRadius:16, paddingRight:4, overflow:'hidden'},
  tabs:{alignItems:'center', gap:6, paddingVertical:4, paddingHorizontal:6},
  plus:{width:44, marginLeft:6},
  tab:{paddingHorizontal:13},
  name:{flexShrink:1, maxWidth:148, color:muted, fontSize:14, fontWeight:'600'},
  dock:{paddingHorizontal:13, paddingTop:8, paddingBottom:16, width:'100%', maxWidth:820, alignSelf:'center', gap:12},
  header:{flexDirection:'row', alignItems:'center', gap:7, paddingHorizontal:13, width:'100%', maxWidth:820,
    alignSelf:'center', paddingTop:5, minHeight:53},
  shortHeader:{paddingTop:0, minHeight:52},
  title:{color:ink, fontSize:14, fontWeight:'600'},
  circle:{backgroundColor:mist, width:44},
  rotate:{backgroundColor:mist, paddingHorizontal:9},
  rotateText:{fontSize:14, color:blue, fontWeight:'600'},
  stop:{backgroundColor:'#FFEBEE', paddingHorizontal:11},
  stopText:{fontSize:14, color:red, fontWeight:'600'},
  tools:{gap:8, flexDirection:'row'},
  toolbar:{backgroundColor:'white', borderRadius:15, flexGrow:1, justifyContent:'space-evenly'},
  grid:{backgroundColor:'white', flexDirection:'row', flexWrap:'wrap', borderRadius:21, padding:8, rowGap:3},
  command:{minWidth:73, flexBasis:'25%', minHeight:66},
  compactCommand:{minWidth:68, minHeight:54, paddingHorizontal:6},
  commandInner:{alignItems:'center', gap:5},
  caption:{fontSize:12, fontWeight:'500', color:muted, flexShrink:1},
  selected:{backgroundColor:mist},
  keyboard:{gap:10},
  input:{flexDirection:'row', alignItems:'center', backgroundColor:'white', borderRadius:15, gap:8,
    paddingLeft:13, paddingRight:5, minHeight:54},
  key:{backgroundColor:'#FFF', minWidth:47, paddingHorizontal:13},
  keyText:{color:ink, fontSize:14, fontWeight:'500'},
  file:{flexDirection:'row', backgroundColor:'#FFF', padding:13, gap:14, alignItems:'center', borderRadius:16},
});
