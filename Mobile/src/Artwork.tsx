import React from 'react';
import {StyleSheet, View} from 'react-native';
import Svg, {Circle, ClipPath, Defs, Ellipse, G, LinearGradient, Path, Rect, Stop} from 'react-native-svg';

export function Mark({size = 34, part}: {size?: number; part?: 'screen' | 'pointer'}) {
  return <Svg width={size} height={size} viewBox="0 0 128 128" accessible={false}>
    {part !== 'pointer' && <Path fill="#2858D9" d="M24 18H102C111 18 118 25 118 34V60C118 66.7 108 66.7 108 60V34C108 30.7 105.3 28 102 28H24C20.7 28 18 30.7 18 34V78C18 81.3 20.7 84 24 84H66C72.7 84 72.7 94 66 94H61V102H72C78.7 102 78.7 112 72 112H34C27.3 112 27.3 102 34 102H45V94H24C15.2 94 8 86.8 8 78V34C8 25.2 15.2 18 24 18Z"/>}
    {part !== 'screen' && <Path fill="#00AD9F" d="M73.2 54.1L118.2 73.6C121.3 74.9 120.9 79 117.7 79.7L103 82.7L117.3 98.6C119.1 100.5 118.9 103 117 104.7L111.7 109.3C109.8 111 107.4 110.8 105.7 108.9L91.5 92.9L86.8 105.9C85.6 109.1 81.8 108.8 80.8 105.7L68.5 58C67.6 54.8 70.1 52.8 73.2 54.1Z"/>}
  </Svg>;
}

export function Tide() {
  return <View style={StyleSheet.absoluteFill} pointerEvents="none" accessible={false}>
    <Svg width="100%" height="100%" viewBox="0 0 390 252" preserveAspectRatio="none">
      <Defs>
        <LinearGradient id="blue" x1="0%" x2="100%" y1="100%" y2="0%">
          <Stop stopColor="#123DC0"/><Stop offset=".49" stopColor="#1068EB"/><Stop offset="1" stopColor="#38C6E9"/>
        </LinearGradient>
        <LinearGradient id="foam" x1="0%" y1="100%" x2="90%" y2="5%">
          <Stop stopColor="#92F4FF" stopOpacity=".12"/><Stop offset="1" stopColor="#B1F9FF" stopOpacity=".56"/>
        </LinearGradient>
      </Defs>
      <Rect width="390" height="252" fill="url(#blue)"/>
      <Path d="M-24 228C165 294 233 57 423 54V281H-18Z" fill="url(#foam)" opacity=".43"/>
      <Path d="M-20 236C158 309 250 108 418 112V268H-20Z" fill="url(#foam)"/>
      <Path d="M66 277Q173 227 252 214T420 155V280Z" fill="#42DDDC" opacity=".38"/>
      <Path d="M165 18C338 -54 468 54 348 164Q238 263 38 240" fill="none" stroke="#CCFFFF" strokeWidth=".9" opacity=".37"/>
      <Path d="M193 38Q332 190 439 119" fill="none" stroke="#CCFFFF" strokeWidth=".8" opacity=".25"/>
    </Svg>
  </View>;
}

// The two displays share the same horizon. Keeping the artwork vector makes it
// fit the compact split layout without shipping separate image resolutions.
export function Displays({empty = false}: {empty?: boolean}) {
  return <Svg width="100%" height="100%" viewBox="0 0 254 236" accessible={false}>
    <Defs>
      <LinearGradient id="case" x1="0%" x2="86%" y1="0%" y2="100%">
        <Stop stopColor="#FFFFFF"/><Stop offset=".58" stopColor="#D6F2FF"/><Stop offset="1" stopColor="#90B9FC"/>
      </LinearGradient>
      <LinearGradient id="sky" x1="20%" x2="25%" y1="0%" y2="95%">
        <Stop stopColor="#47C7FF"/><Stop offset=".54" stopColor="#C3F1FF"/><Stop offset="1" stopColor="#F9FDFF"/>
      </LinearGradient>
      <LinearGradient id="sea" x1="0%" y1="0%" x2="35%" y2="100%">
        <Stop stopColor="#4CF0DC"/><Stop offset="1" stopColor="#317CFE"/>
      </LinearGradient>
      <LinearGradient id="phone" x1="0%" y1="0%" x2="83%" y2="97%">
        <Stop stopColor="#97F1FF"/><Stop offset="1" stopColor="#2461ED"/>
      </LinearGradient>
      <ClipPath id="display"><Rect x="14" y="12" width="175" height="103" rx="7"/></ClipPath>
    </Defs>
    <Ellipse cx="137" cy="202" rx="104" ry="14" fill="#0731AB" opacity=".12"/>
    <G transform="translate(35 32) rotate(7 94 90)">
      <Path d="M89 117L124 117L120 148Q119 153 134 157L77 160Q95 147 89 117" fill="#73A8EE"/>
      <Path d="M82 120L118 121L113 147Q112 154 119 157L70 160Q84 146 82 120" fill="url(#case)"/>
      <Rect x="51" y="155" width="99" height="9" rx="4" fill="#75A1ED"/>
      <Rect x="50" y="153" width="100" height="7" rx="3.5" fill="#E6F8FF"/>
      <Rect x="10" y="5" width="193" height="130" rx="15" fill="#638EF0"/>
      <Rect x="5" y="3" width="193" height="129" rx="14" fill="url(#case)" stroke="white" strokeWidth="1.5"/>
      <G clipPath="url(#display)">
        <Rect width="200" height="124" fill="url(#sky)"/>
        <Circle cx="131" cy="47" r="19" fill="#FFFCEF"/>
        <Path d="M22 75L66 43L103 72L122 59L137 64L161 44L208 77V111H6Z" fill="#82CDFA"/>
        <Path d="M66 43L57 58L66 54L75 61L72 55L84 57Z" fill="#E5FAFF"/>
        <Path d="M0 83L44 65Q55 61 76 72L112 87L185 60L203 88V128H0Z" fill="#488DF4"/>
        <Path d="M0 83H201V124H0Z" fill="url(#sea)"/>
        <Path d="M0 61Q45 70 48 78L91 88L10 95Z" fill="#1B54D5"/>
        <Path d="M0 72L30 77L41 81L59 85L67 88L0 91Z" fill="#168C9C"/>
        <Path d="M47 94H91M110 88H159M102 91H128M120 95H140M112 99H128M115 104H122" stroke="#B3FFFF" opacity=".8" strokeWidth="2" strokeLinecap="round"/>
        <Path d="M174 111Q142 98 158 88L198 78L216 132H123Z" fill="#266ACB"/>
        <G transform="translate(42,38)">
          <Path d="M0 41L4 6H12L17 42Z" fill="#FBFDFD"/>
          <Path d="M9 7L11 42H17L12 7Z" fill="#C0D6F9"/>
          <Path d="M1 19H14M2 9H14" stroke="#1A53CA" strokeWidth="4"/>
          <Rect x="4" width="8" height="7" fill="#FFE78C" stroke="#2157BD" strokeWidth="2"/>
          <Path d="M0 0L8 -6L16 0Z" fill="#1F43B4"/>
        </G>
        <Path d="M166 50L138 64L102 61L142 40Z" fill="#FFFFFF" opacity=".25"/>
      </G>
      <Circle cx="102" cy="123" r="2.7" fill="#679AE5"/>
      <Path d="M111 66L126 107L133 95L149 94Z" fill="#154AAD" opacity=".5"/>
      <Path d="M110 62L125 103L132 91L148 90Z" fill="white" stroke="#2759C8" strokeWidth="2.7" strokeLinejoin="round"/>
    </G>
    <G transform="translate(15 106) rotate(-9 33 51)">
      <Rect x="3" y="3" width="61" height="107" rx="14" fill="#416DD2"/>
      <Rect width="61" height="106" rx="14" stroke="#E9FBFF" strokeWidth="2" fill="url(#case)"/>
      <Rect x="4" y="4" width="53" height="98" rx="10" fill="url(#phone)"/>
      <Rect x="22" y="8" width="17" height="4" rx="2" fill="#2955AD"/>
      <Circle cx="30.5" cy="54" r="16" fill="white" opacity=".96"/>
      <Path d={empty ? 'M23 54H38M30.5 46.5V61.5' : 'M23 54L28 59L38 49'} fill="none" stroke="#00A697" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round"/>
      <Rect x="21" y="96" width="19" height="2.8" rx="1.4" fill="#E1FAFF"/>
    </G>
    <G fill={empty ? '#539DF6' : '#FFF'}>
      <Path d="M41 16Q43 27 52 28Q42 29 41 40Q39 29 29 28Q39 26 41 16Z"/>
      <Path d="M206 193Q208 201 214 202Q207 203 206 212Q204 203 198 202Q205 200 206 193Z"/>
      <Circle cx="180" cy="22" r="3.5" opacity=".65"/>
      <Circle cx="26" cy="77" r="3" opacity=".78"/>
    </G>
  </Svg>;
}
