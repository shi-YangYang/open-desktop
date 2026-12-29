import React, {useState} from 'react';
import {KeyboardAvoidingView, Modal, Platform, ScrollView, StyleSheet, Text, TextInput, View} from 'react-native';
import {Star, X} from 'lucide-react-native';
import {aliasLimit, groupLimit} from '../../Shared/Directory';
import {send, type Device} from './model';
import {blue, ink, line, mist, muted, Option, Primary, red, styles as ui, Tap} from './ui';

export function DeviceEditor({row, groups, close, canDisconnect}: {row:Device; groups:string[]; close:()=>void; canDisconnect:boolean}) {
  const [alias, setAlias] = useState(row.alias ?? '');
  const [group, setGroup] = useState(row.group ?? '');
  const [favorite, setFavorite] = useState(!!row.favorite);
  const changed = alias.trim() !== (row.alias ?? '') || group.trim() !== (row.group ?? '') || favorite !== !!row.favorite;
  function save() {
    if (!changed) return;
    send('edit', {id:row.id, alias:alias.trim(), group:group.trim(), favorite});
    close();
  }
  return <Modal transparent animationType="fade" onRequestClose={close}>
    <KeyboardAvoidingView style={s.backdrop} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
      <View style={s.sheet} accessibilityViewIsModal>
        <View style={s.heading}>
          <Text style={s.title} numberOfLines={1}>{row.name}</Text>
          <Tap label="关闭设备设置" onPress={close} style={{width:44}}><X color={muted} size={21}/></Tap>
        </View>
        <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={s.body}>
          <Text style={s.label}>备注名</Text>
          <TextInput style={[ui.textInput, s.input]} value={alias} onChangeText={setAlias} autoCorrect={false}
            accessibilityLabel="备注名" maxLength={aliasLimit} placeholder={row.name} placeholderTextColor={muted}/>
          <Text style={s.label}>分组</Text>
          <TextInput style={[ui.textInput, s.input]} value={group} onChangeText={setGroup} autoCorrect={false}
            accessibilityLabel="分组" maxLength={groupLimit} placeholder="未分组" placeholderTextColor={muted} />
          {!!groups.length && <View style={s.groups}>
            {groups.map(label => <Tap key={label} label={label} selected={group === label} style={s.group}
              onPress={() => setGroup(group === label ? '' : label)}>
              <Text style={{color:group === label ? blue : muted}}>{label}</Text>
            </Tap>)}
          </View>}
          <View style={s.favorite}>
            <Option icon={Star} title="收藏设备" value={favorite} onChange={setFavorite} last/>
          </View>
          {canDisconnect && <Tap label="断开连接" style={s.disconnect} onPress={() => {close(); send('disconnect', {id:row.id});}}>
            <Text style={{color:blue, fontSize:15}}>断开连接</Text>
          </Tap>}
        </ScrollView>
        <View style={s.actions}>
          <Tap label="解除绑定" style={s.unbind} onPress={() => {close(); send('forget', {id:row.id});}}>
            <Text style={{color:red, fontSize:15}}>解除绑定</Text>
          </Tap>
          <Primary title="保存" small disabled={!changed} onPress={save}/>
        </View>
      </View>
    </KeyboardAvoidingView>
  </Modal>;
}

const s = StyleSheet.create({
  backdrop: {flex:1, padding:16, backgroundColor:'#0A203F55', alignItems:'center', justifyContent:'center'},
  sheet: {width:'100%', maxWidth:430, maxHeight:'100%', backgroundColor:'#FFF', borderRadius:24, overflow:'hidden'},
  heading: {flexDirection:'row', alignItems:'center', paddingTop:10, paddingLeft:22, paddingRight:8},
  title: {fontSize:20, fontWeight:'700', color:ink, flex:1},
  body: {paddingHorizontal:22},
  label: {color:muted, fontSize:14, marginTop:14, marginBottom:7, fontWeight:'500'},
  input: {borderWidth:1, borderColor:line, borderRadius:12, paddingHorizontal:13},
  groups: {flexDirection:'row', flexWrap:'wrap', gap:8, marginTop:10},
  group: {backgroundColor:mist, minHeight:38, paddingHorizontal:12},
  favorite: {marginHorizontal:-15, marginVertical:5},
  disconnect: {backgroundColor:mist, marginBottom:8},
  actions: {flexDirection:'row', alignItems:'center', paddingHorizontal:22, paddingBottom:18, paddingTop:6},
  unbind: {marginRight:'auto'},
});
