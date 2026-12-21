import React, {useState} from 'react';
import {ActivityIndicator, ScrollView, StyleSheet, Text, TextInput, View} from 'react-native';
import {ScanLine} from 'lucide-react-native';
import {Mark} from './Artwork';
import {send, type AppState} from './model';
import {blue, ink, line, muted, Notice, Primary, styles as ui, Tap} from './ui';

export function Loading() {
  return <View style={s.loading}>
    <Mark size={66}/>
    <ActivityIndicator color={blue} style={{marginTop:21}}/>
  </View>;
}

export function Access({state}: {state: AppState}) {
  const [value, set] = useState('');
  const server = state.phase === 'server';
  const waiting = state.phase === 'authorizing';
  const interrupted = waiting && state.missingReturn;
  const editable = server && !state.fixed;
  const valid = !editable || !!value.trim();
  const label = server ? state.fixed ? '重新连接' : '继续' : '使用钉钉登录';
  const hint = '中转地址或配对链接';
  const submit = () => {
    if (waiting || state.busy || !valid) return;
    send('login', {value:value.trim()});
    if (value.startsWith('spark-sharkode://')) set('');
  };
  if (server && state.fixed && state.busy) return <Loading/>;
  return <ScrollView contentContainerStyle={s.scroll} keyboardShouldPersistTaps="handled" keyboardDismissMode="on-drag">
    <View style={s.box}>
      <Mark size={55}/>
      <Text style={[ui.heading, {marginBottom:10}]}>
        {state.offline ? '网络未连接' : interrupted ? '未收到登录结果' :
          waiting ? '等待钉钉授权' : server ? '连接服务' : '钉钉登录'}
      </Text>
      {state.offline && <Text style={s.hint}>网络恢复后自动重试</Text>}
      {waiting && !interrupted && <ActivityIndicator accessibilityLabel="等待授权" color={blue}/>}
      {editable && <TextInput
        style={[ui.textInput, s.entry]} autoCapitalize="none" autoCorrect={false} secureTextEntry
        placeholderTextColor={muted} placeholder={hint} accessibilityLabel={hint} maxLength={2048}
        value={value} onChangeText={set} editable={!state.busy} onSubmitEditing={submit}
        importantForAutofill="no" autoComplete="off"/>}
      <Notice text={state.error}/>
      <View style={s.actions}>
        {interrupted && <Primary title={state.viaDingTalk ? '改用浏览器登录' : '重新用浏览器登录'}
          busy={state.busy} onPress={() => send('browserLogin')}/>}
        {waiting && !interrupted && state.viaDingTalk &&
          <Tap label="改用浏览器登录" disabled={state.busy} onPress={() => send('browserLogin')}>
            <Text style={ui.link}>改用浏览器登录</Text>
          </Tap>}
        {waiting ? <Tap label="取消登录" disabled={state.busy} onPress={() => send('cancelLogin')}>
          <Text style={state.viaDingTalk || interrupted ? {color:muted} : ui.link}>取消登录</Text>
        </Tap> : <Primary title={label} busy={state.busy} onPress={submit} disabled={!valid}/>}
        {editable && state.canScan && <Tap label="扫码连接" onPress={() => send('scan')}>
          <ScanLine size={20} color={blue}/><Text style={ui.link}>扫码连接</Text>
        </Tap>}
        {!server && !state.fixed && <Tap label="切换服务器" onPress={() => send('logout')}>
          <Text style={{color:ink}}>切换服务器</Text>
        </Tap>}
      </View>
    </View>
  </ScrollView>;
}

const s = StyleSheet.create({
  loading:{flex:1, justifyContent:'center', alignItems:'center'},
  scroll:{flexGrow:1, justifyContent:'center', alignItems:'center', padding:24},
  box:{width:'100%', maxWidth:455},
  hint:{fontSize:15, lineHeight:23, color:muted, marginBottom:10},
  entry:{borderWidth:1, borderColor:line, backgroundColor:'white', borderRadius:16, paddingHorizontal:16,
    minHeight:56, marginTop:12},
  actions:{gap:10, marginTop:19},
});
