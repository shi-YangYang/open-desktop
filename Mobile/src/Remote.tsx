import React, {useEffect, useState} from 'react';
import {BackHandler, Keyboard, Platform, ScrollView, StyleSheet, Text, TextInput, View} from 'react-native';
import {
  Activity, ArrowUp, AudioLines, Check, ChevronRight, CircleStop, Clipboard, Expand,
  FileUp, Focus, Keyboard as Keys, Maximize, Monitor, Mouse, Pause, Play, Plus,
  Scaling, SlidersHorizontal, VolumeX, type LucideIcon,
} from 'lucide-react-native';
import {blue, ink, line, mist, muted, Notice, red, styles as ui, Tap} from './ui';
import {send, type Session, type AppState, type Tool, type Transfer} from './model';

const shortcuts = [
  'Esc', 'Tab', '←', '↑', '↓', '→', '⌫', '↩', 'space', '⌘|c', '⌘|v', '⌘|z', '⌘|a', '⌘|x', '⌘|s', '⌘|f',
  '⌘|⇧|z', 'Home', 'End', 'PageUp', 'PageDown', 'Del', 'Insert', '⌥|Tab', '⌃|⇧|Esc', 'inputSource',
  '⌥|F4', 'Win|d', ...Array.from({length:24}, (_, i) => 'F' + (i+1)),
];
type Dispatch = (tool: Tool, value?: string) => void;

export function SessionTabs({state}: {state: AppState}) {
  return <View style={s.tabLine}>
    <ScrollView horizontal contentContainerStyle={s.tabs} showsHorizontalScrollIndicator={false}>
      {state.session && <Tap label="连接另一台电脑" onPress={() => send('home')} style={s.plus}>
        <Plus size={19} color={blue}/>
      </Tap>}
      {state.tabs.map(({id, title}) => {
        const selected = id === state.session?.id;
        return <Tap key={id} label={title} selected={selected} onPress={() => send(selected ? 'rename' : 'tab', {id})}
          longPress={() => send('rename', {id})} style={[s.tab, selected && {backgroundColor:mist}]}>
          <Monitor size={16} color={selected ? blue : muted}/>
          <Text numberOfLines={1} style={[s.name, selected && {color:blue}]}>{title}</Text>
        </Tap>;
      })}
    </ScrollView>
  </View>;
}

function Command({title, icon: Icon, active, disabled, onPress, compact}: {
  title: string; icon: LucideIcon; active?: boolean; disabled?: boolean; onPress: () => void; compact: boolean;
}) {
  const color = active ? blue : ink;
  return <Tap label={title} disabled={disabled} selected={active} onPress={onPress}
    style={[compact ? s.compactCommand : s.command, active && s.selected, disabled && {opacity:.42}]}>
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
    : t.state === 'sent' ? '等待校验' : (t.state === 'receiving' ? '接收中 ' : '发送中 ') + progress + '%';
  return <View style={s.file}>
    <View style={{flex:1}}>
      <Text style={s.keyText} numberOfLines={2}>{t.name}</Text>
      <Text style={ui.detail}>{phase} · {(t.size/1048576).toFixed(2)} MB</Text>
    </View>
    {(invited || verified) && <Tap label={confirm} onPress={() => run(invited ? 'accept' : 'save', t.id)}>
      <Check size={17} color={blue}/><Text style={ui.link}>{confirm}</Text>
    </Tap>}
    <Tap label={cancel} onPress={() => run('cancel',t.id)} style={{paddingHorizontal:5}}>
      <Text style={{fontSize:15, color:red}}>{cancel}</Text>
    </Tap>
  </View>;
}

// Only commands and infrequent metadata updates are sent to RN. The native
// video surface above this dock and the gesture recognizers never use JS.
export function Remote({state, active:a}: {state:AppState; active:Session}) {
  const [keys, setKeys] = useState(false);
  const [short, setShort] = useState(false);
  const run: Dispatch = (tool, value) => send('remote', {id:a.id, tool, value});
  const control = a.online && !a.readOnly && !a.paused;
  useEffect(() => {
    if (!control || a.focused || !a.frame) {setKeys(false); Keyboard.dismiss();}
  }, [control, a.focused, a.frame]);
  useEffect(() => {
    const back = BackHandler.addEventListener('hardwareBackPress', () => {
      if (a.rightClick) {send('remote', {id:a.id, tool:'rightClick', value:'off'}); return true;}
      if (keys) {setKeys(false); return true;}
      if (a.focused) {send('remote', {id:a.id, tool:'focus'}); return true;}
      send('home');
      return true;
    });
    return () => back.remove();
  }, [a.id, a.focused, a.rightClick, keys]);
  const toolbar = <>
    {control && <Command compact={short} title={a.rightClick ? '取消右键' : '右键'} icon={Mouse}
      active={a.rightClick} disabled={!a.frame} onPress={() => {
        Keyboard.dismiss();
        setKeys(false);
        run('rightClick', a.rightClick ? 'off' : 'on');
      }}/>}
    {control && <Command compact={short} title="键盘" icon={Keys} disabled={!a.frame} active={keys}
      onPress={() => {
        Keyboard.dismiss();
        if (a.rightClick) run('rightClick', 'off');
        setKeys(!keys);
      }}/>}
    {a.online && !a.readOnly && <Command compact={short} title={a.paused ? '恢复键鼠' : '暂停键鼠'}
      icon={a.paused ? Play : Pause} active={a.paused} onPress={() => run('pause')}/>}
    <Command compact={short} title="画面" icon={Monitor} onPress={() => run('source')} disabled={!a.online}/>
    {a.quality && <Command compact={short} title="画质" icon={SlidersHorizontal} onPress={() => run('quality')}/>}
    {a.zoom !== undefined && <Command compact={short} title="缩放" icon={Scaling} disabled={!a.frame} onPress={() => run('zoom')}/>}
    {(a.zoom ?? 1) > 1 && <Command compact={short} title="适应画面" icon={Maximize} onPress={() => run('fit')}/>}
    {a.sound && <Command compact={short} title={a.playing ? '静音' : '声音'} icon={a.playing ? AudioLines : VolumeX}
      active={a.playing} onPress={() => run('sound')}/>}
    {!!a.clipboard && <Command compact={short} title={a.clipboard} icon={Clipboard} active={a.clipboard !== '剪贴板'}
      onPress={() => run('clipboard')}/>}
    {a.files && <Command compact={short} title="发送文件" icon={FileUp} onPress={() => run('file')} disabled={!!a.transfer?.state}/>}
  </>;
  const header = <View style={[s.header, short && s.shortHeader]}>
    {short && !a.focused && <Tap label="切换或添加电脑" style={s.circle} onPress={() => send('home')}
      longPress={() => send('rename', {id:a.id})}>
      <Monitor size={19} color={blue}/>
    </Tap>}
    <View style={{flex:1, paddingRight:4}}>
      <Text numberOfLines={1} style={s.title}>{a.status}</Text>
      {!!a.metrics && <Tap label="网络详情" disabled={!a.detail} style={{alignItems:'flex-start', minHeight:short ? 23 : 31}}
        onPress={() => run('stats')}>
        <Activity color={a.warning ? red : blue} size={14}/>
        <Text style={[s.caption, {color:a.warning ? red : muted}]} numberOfLines={1}>{a.metrics}</Text>
        {a.detail && <ChevronRight color={muted} size={14}/>}
      </Tap>}
    </View>
    {!a.locked && <Tap label={a.focused ? '还原' : '专注'} disabled={!a.online} style={s.circle} onPress={() => run('focus')}>
      {a.focused ? <Expand color={blue} size={20}/> : <Focus color={blue} size={20}/>}
    </Tap>}
    <Tap label="结束本次" style={s.stop} onPress={() => run('end')}>
      <CircleStop size={17} color={red}/><Text style={s.stopText}>结束</Text>
    </Tap>
  </View>;
  return <View style={s.root} onLayout={e => setShort(e.nativeEvent.layout.height < 242)}>
    {!a.focused && !short && <SessionTabs state={state}/>}
    {header}
    <ScrollView keyboardShouldPersistTaps="handled" automaticallyAdjustKeyboardInsets={Platform.OS === 'ios'}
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
  </View>;
}

const s = StyleSheet.create({
  root:{flex:1},
  tabLine:{backgroundColor:'#FFF', borderBottomWidth:StyleSheet.hairlineWidth, borderColor:line},
  tabs:{alignItems:'center', gap:6, paddingVertical:4, paddingHorizontal:12},
  plus:{width:44},
  tab:{paddingHorizontal:13},
  name:{maxWidth:148, color:muted, fontSize:14, fontWeight:'600'},
  dock:{paddingHorizontal:13, paddingTop:8, paddingBottom:16, width:'100%', maxWidth:820, alignSelf:'center', gap:12},
  header:{flexDirection:'row', alignItems:'center', gap:7, paddingHorizontal:13, width:'100%', maxWidth:820,
    alignSelf:'center', paddingTop:5, minHeight:53},
  shortHeader:{paddingTop:0, minHeight:52},
  title:{color:ink, fontSize:14, fontWeight:'600'},
  circle:{backgroundColor:mist, width:44},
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
