import React, {useEffect, useState} from 'react';
import {
  AccessibilityInfo, Animated, AppState, Easing, StyleSheet, Text, useAnimatedValue, View,
} from 'react-native';
import Svg, {Defs, Path, Pattern, RadialGradient, Rect, Stop} from 'react-native-svg';
import {Mark} from './Artwork';
import {ink, surface} from './ui';

export function useMotion() {
  const [active, setActive] = useState(AppState.currentState !== 'background');
  const [reduced, setReduced] = useState<boolean>();
  useEffect(() => {
    const focus = AppState.addEventListener('change', state => setActive(state === 'active'));
    const motion = AccessibilityInfo.addEventListener('reduceMotionChanged', setReduced);
    AccessibilityInfo.isReduceMotionEnabled().then(setReduced, () => setReduced(true));
    return () => {focus.remove(); motion.remove();};
  }, []);
  if (!active) return false;
  return reduced === undefined ? undefined : !reduced;
}

export function SignalGrid() {
  return <Svg width="100%" height="100%" style={StyleSheet.absoluteFill} accessible={false}>
    <Defs>
      <Pattern id="lines" width="12" height="12" patternUnits="userSpaceOnUse">
        <Path d="M0 12V0H12" fill="none" stroke="#4271BC" strokeOpacity={.12} strokeWidth="1"/>
      </Pattern>
      <RadialGradient id="mist" r="52%">
        <Stop offset="0%" stopColor={surface} stopOpacity={0}/>
        <Stop offset="62%" stopColor={surface} stopOpacity={.14}/>
        <Stop offset="100%" stopColor={surface}/>
      </RadialGradient>
    </Defs>
    <Rect width="100%" height="100%" fill="url(#lines)"/>
    <Rect width="100%" height="100%" fill="url(#mist)"/>
  </Svg>;
}

// The app is already interactive under the outgoing light. Neither login nor
// the native video surface waits for an animation callback.
export function Opening({ready, finish}: {ready:boolean; finish:(entered:boolean)=>void}) {
  const motion = useMotion();
  const arrival = useAnimatedValue(0);
  const pulse = useAnimatedValue(0);
  const exit = useAnimatedValue(0);
  useEffect(() => {
    if (motion === undefined) return;
    if (!motion) {arrival.setValue(1); return;}
    const enter = Animated.timing(arrival, {toValue:1, duration:260,
      easing:Easing.linear, useNativeDriver:true, isInteraction:false});
    enter.start();
    return () => enter.stop();
  }, [arrival, motion]);
  useEffect(() => {
    if (!motion || ready) return;
    const loop = Animated.loop(Animated.timing(pulse, {toValue:1, duration:1550,
      easing:Easing.out(Easing.quad), useNativeDriver:true, isInteraction:false}));
    loop.start();
    return () => loop.stop();
  }, [motion, ready, pulse]);
  useEffect(() => {
    // A cached login can arrive before the OS motion preference.
    if (!ready || motion === undefined) return;
    if (!motion) {finish(true); return;}
    const opening = Animated.timing(exit, {toValue:1, duration:760,
      easing:Easing.linear, useNativeDriver:true, isInteraction:false});
    opening.start(({finished}) => {if (finished) finish(true);});
    return () => opening.stop();
  }, [ready, motion, exit, finish]);

  return <View style={s.overlay} pointerEvents="none" accessible={!ready} accessibilityRole="progressbar"
    accessibilityLabel="正在连接" accessibilityElementsHidden={ready} importantForAccessibility={ready ? 'no-hide-descendants' : 'yes'}>
    <Animated.View style={[s.surface, {opacity:exit.interpolate({inputRange:[0,.5,.78,1], outputRange:[1,1,0,0]})}]}>
      <SignalGrid/>
      <Animated.View style={{alignItems:'center', opacity:exit.interpolate({
        inputRange:[0,.34,.5,1], outputRange:[1,1,0,0],
      })}}>
        <View style={s.mark}>
          <Animated.View style={{
            opacity:arrival.interpolate({inputRange:[0,.56,1], outputRange:[.12,1,1]}),
            transform:[{scale:arrival.interpolate({inputRange:[0,.7,1], outputRange:[.86,1,1]})}],
          }}>
            <Mark size={86} part="screen"/>
          </Animated.View>
          {motion && !ready && <Animated.View style={[s.pulse, {
            opacity:pulse.interpolate({inputRange:[0,.26,.32,1], outputRange:[0,0,.52,0]}),
            transform:[{scale:pulse.interpolate({inputRange:[0,.26,1], outputRange:[.1,.1,2.15]})}],
          }]}/>}
          <Animated.View style={[StyleSheet.absoluteFill, {
            opacity:arrival.interpolate({inputRange:[0,.27,.6,1], outputRange:[0,0,1,1]}),
            transform:[
              {translateX:arrival.interpolate({inputRange:[0,.27,.8,1], outputRange:[18,18,0,0]})},
              {translateY:arrival.interpolate({inputRange:[0,.27,.8,1], outputRange:[-20,-20,0,0]})},
              {scale:arrival.interpolate({inputRange:[0,.27,.8,1], outputRange:[1.14,1.14,.91,1]})},
            ],
          }]}>
            <Mark size={86} part="pointer"/>
          </Animated.View>
        </View>
        <Text maxFontSizeMultiplier={1.5} style={s.name}>Open Desktop</Text>
      </Animated.View>
    </Animated.View>
    {ready && motion && <Animated.View style={[StyleSheet.absoluteFill, {
      opacity:exit.interpolate({inputRange:[0,.26,.48,.7,1], outputRange:[0,0,1,.68,0]}),
      transform:[{scale:exit.interpolate({inputRange:[0,.26,.48,.7,1], outputRange:[.32,.32,1.04,1.4,1.75]})}],
    }]}>
      <Svg width="100%" height="100%" accessible={false}>
        <Defs>
          <RadialGradient id="prism">
            <Stop offset="59%" stopColor="#69E5DE" stopOpacity={0}/>
            <Stop offset="74%" stopColor="#69E5DE" stopOpacity={.29}/>
            <Stop offset="81%" stopColor="#7ABBFF" stopOpacity={.5}/>
            <Stop offset="86%" stopColor="#9F8AFF" stopOpacity={.39}/>
            <Stop offset="90%" stopColor="#FFADCF" stopOpacity={.19}/>
            <Stop offset="100%" stopColor="#FFADCF" stopOpacity={0}/>
          </RadialGradient>
        </Defs>
        <Rect width="100%" height="100%" fill="url(#prism)"/>
      </Svg>
    </Animated.View>}
  </View>;
}

const s = StyleSheet.create({
  overlay:{...StyleSheet.absoluteFill, overflow:'hidden'},
  surface:{flex:1, alignItems:'center', justifyContent:'center', backgroundColor:surface},
  mark:{alignItems:'center', justifyContent:'center'},
  pulse:{position:'absolute', left:2, top:-8, width:90, height:90, borderRadius:45, borderWidth:1, borderColor:'#29A6D0'},
  name:{fontSize:28, fontWeight:'700', letterSpacing:-1, color:ink, marginTop:6},
});
