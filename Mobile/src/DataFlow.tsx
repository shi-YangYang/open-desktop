import React, {memo, useEffect, useState} from 'react';
import {Animated, Easing, StyleSheet, useAnimatedValue} from 'react-native';
import Svg, {Defs, G, Path, Use} from 'react-native-svg';
import {SignalGrid, useMotion} from './Opening';

type Size = {width:number; height:number};

// Build one seamless strip per direction. Group dots by intensity rather
// than animating hundreds of SVG elements alongside the remote video.
function particles(width:number, height:number, reverse:boolean) {
  const columns = Math.round(width / 6);
  const paths = ['', '', '', ''];
  for (let i = 0; i < columns; i++) {
    const phase = 2 * Math.PI * i / columns + (reverse ? 2.4 : 0);
    for (let row = -4; row <= 4; row++) {
      const x = (i + (row % 2 ? .75 : .25)) * width / columns;
      const wave = .2 * Math.sin(phase + row * .14) + .05 * Math.sin(phase * 2 - row * .18);
      const y = height * ((reverse ? .58 : .42) + wave + row * .032);
      const light = (1 - Math.abs(row) / 5) * (2.8 + Math.cos(phase * 3 + row * .7));
      paths[Math.floor(light)] += 'M' + x.toFixed(1) + ' ' + y.toFixed(1) + 'h.01';
    }
  }
  return paths;
}

function Stream({width, height, reverse = false}: Size & {reverse?: boolean}) {
  const progress = useAnimatedValue(0);
  const id = reverse ? 'incoming' : 'outgoing';
  const dots = particles(width, height, reverse);
  useEffect(() => {
    const loop = Animated.loop(Animated.timing(progress, {
      toValue:1, duration:reverse ? 13500 : 11000, easing:Easing.linear,
      useNativeDriver:true, isInteraction:false,
    }));
    loop.start();
    return () => loop.stop();
  }, [progress, reverse]);
  const translateX = progress.interpolate({inputRange:[0,1], outputRange:reverse ? [0,-width] : [-width,0]});
  return <Animated.View style={{position:'absolute', left:0, width:width*2, height, transform:[{translateX}]}}>
    <Svg width="100%" height="100%" accessible={false}>
      <Defs>
        <G id={id} stroke={reverse ? '#00AD9F' : '#2858D9'} strokeLinecap="round" fill="none">
          {dots.map((d,i) => <Path key={i} d={d} strokeWidth={1.2+i*.66} strokeOpacity={.22+i*.21}/>)}
        </G>
      </Defs>
      <Use href={'#'+id}/>
      <Use href={'#'+id} x={width}/>
    </Svg>
  </Animated.View>;
}

export const DataFlow = memo(function DataFlow() {
  const motion = useMotion();
  const [{width,height}, setSize] = useState({width:0,height:0});
  const visible = motion && height >= 76 && width >= 190;
  const band = Math.min(height*.84, width*.4, 188);
  const opacity = useAnimatedValue(0);
  useEffect(() => {
    if (!visible) {opacity.setValue(0); return;}
    const fade = Animated.timing(opacity, {toValue:1, duration:420, useNativeDriver:true, isInteraction:false});
    fade.start();
    return () => fade.stop();
  }, [visible, opacity]);
  return <Animated.View pointerEvents="none" accessibilityElementsHidden importantForAccessibility="no-hide-descendants"
    style={[styles.field, {opacity}]}
    onLayout={({nativeEvent:{layout}}) => setSize({width:layout.width,height:layout.height})}>
    {visible && <>
      <Stream width={width} height={band}/>
      <Stream width={width} height={band} reverse/>
      <SignalGrid/>
    </>}
  </Animated.View>;
});

const styles = StyleSheet.create({
  field:{flex:1, width:'100%', maxWidth:820, alignSelf:'center', justifyContent:'center', overflow:'hidden'},
});
