import React, {type ReactNode} from 'react';
import {ActivityIndicator, StyleSheet, Text, View, type StyleProp, type ViewStyle} from 'react-native';
import {TouchableRipple, Switch} from 'react-native-paper';
import {AlertCircle, X, type LucideIcon} from 'lucide-react-native';

export const ink = '#12223F';
export const muted = '#62728C';
export const blue = '#1468F6';
export const teal = '#028475';
export const red = '#BB3B4F';
export const line = '#E5ECF6';
export const surface = '#F4F7FC';
export const mist = '#E7F0FF';

type TapProps = {
  label: string;
  onPress: () => void;
  longPress?: () => void;
  selected?: boolean;
  disabled?: boolean;
  style?: StyleProp<ViewStyle>;
  children: ReactNode;
  role?: 'button' | 'tab';
};

export function Tap({label, onPress, longPress, selected, disabled, style, children, role}: TapProps) {
  return <TouchableRipple
    accessibilityLabel={label}
    accessibilityRole={role ?? 'button'}
    accessibilityState={{disabled: !!disabled, selected}}
    disabled={!!disabled}
    onPress={onPress}
    onLongPress={longPress}
    rippleColor="#7394C52A"
    style={[styles.hit, style]}>
    <View style={styles.center}>{children}</View>
  </TouchableRipple>;
}

export function Primary({title, onPress, icon: Icon, disabled, busy, inverted, small}: {
  title: string; onPress: () => void; icon?: LucideIcon;
  disabled?: boolean; busy?: boolean; inverted?: boolean; small?: boolean;
}) {
  const color = inverted ? '#115AD8' : '#FFFFFF';
  return <Tap label={title} disabled={busy || disabled} onPress={onPress}
    style={[styles.primary, inverted && styles.inverse, small && styles.small, disabled && styles.dim]}>
    {busy ? <ActivityIndicator color={color} /> : Icon && <Icon color={color} size={small ? 18 : 21} strokeWidth={2.25} />}
    <Text style={{color, fontSize: small ? 15 : 17, fontWeight: '700'}}>{title}</Text>
  </Tap>;
}

export function Notice({text, dismiss}: {text?: string; dismiss?: () => void}) {
  if (!text) return null;
  return <View style={styles.notice} accessibilityLiveRegion="polite">
    <AlertCircle color={red} size={17}/>
    <Text style={styles.feedback}>{text}</Text>
    {dismiss && <Tap label="关闭提示" onPress={dismiss} style={{width:40}}><X size={18} color={red}/></Tap>}
  </View>;
}

export function Tile({icon: Icon, color = blue, tint = mist, big}: {
  icon: LucideIcon; color?: string; tint?: string; big?: boolean;
}) {
  return <View style={[styles.tile, {backgroundColor: tint}, big && styles.big]}>
    <Icon size={big ? 24 : 19} color={color} strokeWidth={2} />
  </View>;
}

type RowProps = {
  icon: LucideIcon;
  title: string;
  detail?: string;
  children?: ReactNode;
  last?: boolean;
  fixedTitle?: boolean;
  color?: string;
  tint?: string;
};
export function Row({icon, title, detail, children, last, fixedTitle, color, tint}: RowProps) {
  return <View style={styles.row}>
    <Tile icon={icon} color={color} tint={tint}/>
    <View style={[styles.rowBody, !last && styles.divider]}>
      <View style={[styles.rowText, fixedTitle && {flexGrow:0, flexShrink:0}]}>
        <Text style={styles.title}>{title}</Text>
        {!!detail && <Text style={styles.detail}>{detail}</Text>}
      </View>
      {children}
    </View>
  </View>;
}
export function Option({value, onChange, ...row}: RowProps & {value: boolean; onChange: (next: boolean) => void}) {
  return <Row {...row}>
    <Switch accessibilityLabel={row.title} value={value} onValueChange={onChange} color={blue}
      style={{height: 44, minWidth: 46}}/>
  </Row>;
}

export const styles = StyleSheet.create({
  hit: {overflow:'hidden', alignItems:'center', justifyContent:'center', minHeight:44, borderRadius:13},
  center: {flexDirection:'row', alignItems:'center', justifyContent:'center', gap:9},
  primary: {paddingHorizontal:21, minHeight:54, borderRadius:16, backgroundColor:blue},
  inverse: {backgroundColor:'#FFF'},
  small: {minHeight:44, paddingHorizontal:17, borderRadius:13},
  dim: {backgroundColor:'#94B8FB'},
  notice: {flexDirection:'row', alignItems:'center', gap:8, paddingLeft:13, paddingRight:5,
    backgroundColor:'#FFF0F0', borderRadius:13, minHeight:44, marginVertical:8},
  feedback: {flex:1, color:'#A63445', fontSize:14, lineHeight:20, paddingVertical:10},
  row: {flexDirection:'row', gap:13, alignItems:'center', paddingLeft:16},
  rowBody: {flex:1, minHeight:68, flexDirection:'row', alignItems:'center', paddingRight:15, paddingVertical:6, gap:6},
  divider: {borderBottomColor:line, borderBottomWidth:StyleSheet.hairlineWidth},
  rowText: {flexShrink:1, flexGrow:1, paddingVertical:7},
  tile: {width:36, height:36, alignItems:'center', justifyContent:'center', borderRadius:12},
  big: {width:48, height:48, borderRadius:16},
  title: {fontSize:16, fontWeight:'600', color:ink},
  detail: {marginTop:4, fontSize:13, lineHeight:19, color:muted},
  card: {backgroundColor:'#FFF', borderRadius:22, overflow:'hidden', borderColor:'#E7EEF8', borderWidth:1},
  heading: {color:ink, fontWeight:'800', fontSize:29, letterSpacing:-.8, marginTop:20, marginBottom:22},
  section: {color:muted, fontSize:14, fontWeight:'600', marginLeft:4, marginTop:24, marginBottom:10},
  link: {color:blue, fontSize:15, fontWeight:'600'},
  dot: {width:7, height:7, borderRadius:4, backgroundColor:'#08AB8C'},
  textInput: {color:ink, fontSize:16, paddingVertical:10, minHeight:46, paddingHorizontal:0},
});
