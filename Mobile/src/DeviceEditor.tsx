import React, {useEffect, useState} from 'react';
import {Keyboard, KeyboardAvoidingView, Modal, Platform, ScrollView, StyleSheet, Text, TextInput, View} from 'react-native';
import {Star, X} from 'lucide-react-native';
import {aliasLimit, groupLimit, type DeviceEdit} from '../../Shared/Directory';
import {groupForm, noteForm, type DeviceGroup, type NoteDraft} from '../../Shared/Directory/editor';
import {send, type AppState, type Device} from './model';
import {blue, ink, line, mist, muted, Notice, Option, Primary, red, styles as ui, Tap} from './ui';

type EditorProps = {groups:string[]; stale:boolean; result:AppState['deviceSave']; close:()=>void};

// The native edit and the next presence snapshot are independent. Only the
// matching acknowledgement may dismiss this particular form.
function useSave(result: AppState['deviceSave']) {
  const [request, setRequest] = useState<{id:string; complete:()=>void}>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (!request) return;
    if (request.id === result?.id) {
      setRequest(undefined);
      if (result.ok) request.complete();
      else setFailed(true);
      return;
    }
    // An Android activity may pause between a tap and the native dispatch.
    const timer = setTimeout(() => {setRequest(undefined); setFailed(true);}, 20000);
    return () => clearTimeout(timer);
  }, [request, result?.id, result?.ok]);
  useEffect(() => {
    if (!failed) return;
    const timer = setTimeout(() => setFailed(false), 5000);
    return () => clearTimeout(timer);
  }, [failed]);
  function submit(write:(id:string)=>void, complete:()=>void) {
    if (request) return;
    Keyboard.dismiss();
    const id = Date.now().toString(36);
    setFailed(false);
    setRequest({id, complete});
    write(id);
  }
  return {busy:!!request, failed, submit};
}

function Sheet({title, stale, busy, failed, close, children, actions}: {
  title:string; stale:boolean; busy:boolean; failed:boolean; close:()=>void; children:React.ReactNode; actions:React.ReactNode;
}) {
  return <Modal transparent animationType="fade" onRequestClose={() => {if (!busy) close();}}>
    <KeyboardAvoidingView style={s.backdrop} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
      <View style={s.sheet} accessibilityViewIsModal>
        <View style={s.heading}>
          <Text style={s.title} numberOfLines={1}>{title}</Text>
          <Tap label="关闭" disabled={busy} onPress={close} style={{width:44}}><X color={muted} size={21}/></Tap>
        </View>
        <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={s.body}>
          <View pointerEvents={busy ? 'none' : 'auto'}>{children}</View>
        </ScrollView>
        {stale ? <Text style={s.feedback}>正在重新连接，恢复后可继续保存。</Text> :
          failed && <Notice text="未能保存，已保留输入，请重试。"/>}
        <View style={s.actions}>{actions}</View>
      </View>
    </KeyboardAvoidingView>
  </Modal>;
}

function Choices({groups, value, select}: {groups:string[]; value:string; select:(name:string)=>void}) {
  if (!groups.length) return null;
  return <ScrollView horizontal keyboardShouldPersistTaps="handled" contentContainerStyle={s.groups}>
    {groups.map(label => <Tap key={label} label={label} selected={value === label} style={s.group}
      onPress={() => select(value === label ? '' : label)}>
      <Text style={{color:value === label ? blue : muted}}>{label}</Text>
    </Tap>)}
  </ScrollView>;
}

export function GroupEditor({initial, live, groups, stale, result, close, saved}: EditorProps & {
  initial:DeviceGroup; live?:DeviceGroup; saved:(name:string)=>void;
}) {
  const [group, setGroup] = useState(initial);
  const [name, setName] = useState(group.from);
  const [dissolve, setDissolve] = useState(false);
  const {edit, summary, changed, action, review} = groupForm(group, live, groups, name, dissolve);
  const {busy, failed, submit} = useSave(result);
  return <Sheet title={dissolve ? '解散「' + group.from + '」？' : '管理分组'} close={close} stale={stale}
    busy={busy} failed={failed && !review && !!live} actions={<>
      <Tap label={dissolve ? '取消' : '解散分组'} disabled={busy} style={s.unbind}
        onPress={() => {Keyboard.dismiss(); setDissolve(!dissolve);}}>
        <Text style={{color:dissolve ? muted : red, fontSize:15}}>{dissolve ? '取消' : '解散分组'}</Text>
      </Tap>
      <Primary title={action} small disabled={!changed || stale} busy={busy}
        onPress={() => review ? setGroup(review) : submit(saveId => send('group', {...edit, saveId}), () => saved(edit.to))}/>
    </>}>
    {!dissolve && <>
      <Text style={s.label}>分组名称</Text>
      <TextInput style={[ui.textInput, s.input]} value={name} onChangeText={setName} autoCorrect={false}
        editable={!busy} selectTextOnFocus accessibilityLabel="分组名称" maxLength={groupLimit}/>
      <Choices groups={groups.filter(item => item !== group.from)} value={name} select={setName}/>
    </>}
    <Text style={s.summary} accessibilityLiveRegion="polite">{summary}</Text>
  </Sheet>;
}

export function DeviceEditor({row, groups, stale, result, close, canDisconnect}: EditorProps & {
  row:Device; canDisconnect:boolean;
}) {
  const [draft, setDraft] = useState<NoteDraft>({});
  const {alias, group, favorite, text, star, edit, changed, latest, warning} = noteForm(row, draft);
  const {busy, failed, submit} = useSave(result);
  const blocked = !!row.bookKey && stale;
  function save(value:DeviceEdit) {
    if (!blocked) submit(saveId => send('edit', {id:row.id, ...value, saveId}), close);
  }
  return <Sheet title={row.name} close={close} stale={blocked} busy={busy} failed={failed && !warning} actions={<>
    {!row.unbound && <Tap label="解除绑定" disabled={busy} style={s.unbind} onPress={() => {
      close(); send('forget', {id:row.id});
    }}><Text style={{color:red, fontSize:15}}>解除绑定</Text></Tap>}
    {row.saved && <Tap label="移除记录" disabled={busy || blocked} style={s.unbind}
      onPress={() => save({...edit, remove:true})}><Text style={{color:red, fontSize:15}}>移除记录</Text></Tap>}
    <Primary title={warning ? '保存我的修改' : '保存'} small busy={busy} disabled={!changed || blocked} onPress={() => save(edit)}/>
  </>}>
    <Text style={s.label}>备注名</Text>
    <TextInput style={[ui.textInput, s.input]} value={alias} onChangeText={value => setDraft(text('alias', value))}
      editable={!busy} autoCorrect={false} accessibilityLabel="备注名" maxLength={aliasLimit} placeholder={row.name} placeholderTextColor={muted}/>
    <Text style={s.label}>分组</Text>
    <TextInput style={[ui.textInput, s.input]} value={group} onChangeText={value => setDraft(text('group', value))}
      editable={!busy} autoCorrect={false} accessibilityLabel="分组" maxLength={groupLimit} placeholder="未分组" placeholderTextColor={muted}/>
    <Choices groups={groups} value={group} select={value => setDraft(text('group', value))}/>
    <View style={s.favorite}>
      <Option icon={Star} title="收藏设备" value={favorite} onChange={value => setDraft(star(value))} last/>
    </View>
    {!!warning && <>
      <Text style={s.summary} accessibilityLiveRegion="polite">{warning}</Text>
      <Tap label="使用最新值" style={s.disconnect} onPress={() => setDraft(latest)}>
        <Text style={{color:blue}}>使用最新值</Text>
      </Tap>
    </>}
    {row.canImport && !changed && <Tap label="将本机旧记录导入当前钉钉账号" disabled={blocked}
      style={s.disconnect} onPress={() => save({...edit, importLocal:true})}>
      <Text style={{color:blue, fontSize:14}}>将本机旧记录导入当前钉钉账号</Text>
    </Tap>}
    {canDisconnect && <Tap label="断开连接" style={s.disconnect} onPress={() => {close(); send('disconnect', {id:row.id});}}>
      <Text style={{color:blue, fontSize:15}}>断开连接</Text>
    </Tap>}
  </Sheet>;
}

const s = StyleSheet.create({
  backdrop: {flex:1, padding:16, backgroundColor:'#0A203F55', alignItems:'center', justifyContent:'center'},
  sheet: {width:'100%', maxWidth:430, maxHeight:'100%', backgroundColor:'#FFF', borderRadius:24, overflow:'hidden'},
  heading: {flexDirection:'row', alignItems:'center', paddingTop:10, paddingLeft:22, paddingRight:8},
  title: {fontSize:20, fontWeight:'700', color:ink, flex:1},
  body: {paddingHorizontal:22},
  feedback: {paddingHorizontal:22, color:muted, fontSize:14},
  summary: {color:muted, fontSize:14, lineHeight:21, paddingVertical:12},
  label: {color:muted, fontSize:14, marginTop:14, marginBottom:7, fontWeight:'500'},
  input: {borderWidth:1, borderColor:line, borderRadius:12, paddingHorizontal:13},
  groups: {gap:8, paddingTop:10, paddingBottom:4},
  group: {backgroundColor:mist, minHeight:38, paddingHorizontal:12},
  favorite: {marginHorizontal:-15, marginVertical:5},
  disconnect: {backgroundColor:mist, marginBottom:8},
  actions: {flexDirection:'row', alignItems:'center', justifyContent:'flex-end', paddingHorizontal:22, paddingBottom:18, paddingTop:6},
  unbind: {marginRight:'auto'},
});
