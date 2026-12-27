import React, {useEffect, useRef} from 'react';
import {ActivityIndicator, Text, View} from 'react-native';
import {Bell, CircleArrowDown, CloudCheck, FolderSync, KeyRound, Layers3, LogOut} from 'lucide-react-native';
import {send, type AppState} from './model';
import {blue, muted, Notice, Option, red, Row, styles as ui, Tap, teal} from './ui';

export function Settings(state: AppState) {
  const {updates, signedIn, fixed, retrying, keep} = state;
  const identity = signedIn ? '钉钉已登录' : '已连接服务';
  const logout = signedIn ? '退出登录' : '切换服务器';
  const label = updates?.checking ? '检查中…' : updates?.available ? '查看更新' : '检查更新';
  const requested = useRef(false);
  useEffect(() => {
    if (!requested.current || updates?.checking) return;
    requested.current = false;
    // Only a manual check on this screen may open the offer.
    if (updates?.available) send('update');
  }, [updates?.available, updates?.checking]);
  return <>
    <Text style={ui.heading}>设置</Text>
    <View style={ui.card}>
      <Row icon={signedIn ? KeyRound : CloudCheck} title={retrying ? '正在重新连接…' : identity}
        detail={state.name || undefined} last={fixed && !signedIn} color={teal} tint="#DDFAF4"/>
      {(!fixed || signedIn) &&
        <Row icon={LogOut} title={logout} color={red} tint="#FDEDF1" last>
          <Tap label={logout} onPress={() => send('logout')} style={{paddingHorizontal:6}}>
            <Text style={{color:red, fontWeight:'600'}}>{signedIn ? '退出' : '切换'}</Text>
          </Tap>
        </Row>}
    </View>
    {keep !== undefined && <>
      <Text style={ui.section}>远程会话</Text>
      <View style={ui.card}>
        <Option title="切到后台保留连接" icon={Layers3} detail="最多 2 分钟，锁屏或划掉应用即断开"
          value={keep} onChange={enabled => send('keep', {enabled})} last={!keep}/>
        {keep && <Row title="通知设置" icon={Bell} color="#8254C7" tint="#F0EBFF" last>
          <Tap label="管理暂停通知" onPress={() => send('notifications')} style={{paddingHorizontal:5}}>
            <Text style={ui.link}>管理</Text>
          </Tap>
        </Row>}
      </View>
    </>}
    <Text style={ui.section}>软件更新</Text>
    <View style={ui.card}>
      <Row title={`当前版本 v${state.version}`} icon={CircleArrowDown} detail={updates?.message}>
        <Tap label={label} disabled={!updates || updates.checking} onPress={() => {
          requested.current = !updates?.available;
          send('update');
        }}
          style={{paddingHorizontal:5}}>
          {updates?.checking ? <ActivityIndicator color={muted}/> : <Text style={ui.link}>{label}</Text>}
        </Tap>
      </Row>
      {updates && <Option title="启动时检查更新" icon={FolderSync} last color={blue}
        value={updates.auto} onChange={enabled => send('autoUpdate', {enabled})}/>}
    </View>
    <Notice text={state.error}/>
  </>;
}
